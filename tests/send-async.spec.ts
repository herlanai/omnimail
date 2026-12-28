import { expect, test, type Page, type Route } from "@playwright/test"

const envelope = {
  to: "reader@example.invalid",
  cc: "copy@example.invalid",
  bcc: "private@example.invalid",
  subject: "本周评审安排",
}
const filename = "会议议程.txt"
const prose = "请在周五前确认参会时间。"

async function confirmSend(page: Page) {
  // Intercept all submissions, acknowledge one pending poll, then hold the
  // final receipt until the test releases it.
  const requests: Route[] = []
  const polls: Route[] = []
  await page.route("**/omniweb/v1/call", async (route) => {
    const { method, id, params } = route.request().postDataJSON()
    if (method === "mail.send") {
      requests.push(route)
      expect(params).toMatchObject({ confirm: true, letter: envelope })
      return route.fulfill({ json: { v: 1, id, result: { job: "send-1", id: "", error: "", warning: "" } } })
    }
    if (method === "mail.receipt") {
      expect(params).toEqual({ job: "send-1" })
      polls.push(route)
      if (polls.length === 1)
        return route.fulfill({
          json: { v: 1, id, result: { job: "send-1", id: "", error: "", warning: "" } },
        })
      return
    }
    if (method !== "app.state") return route.continue()
    const response = await route.fetch()
    const json = await response.json()
    Object.assign(json.result.prefs, { language: "zh", email: "lin@example.com" })
    await route.fulfill({ response, json })
  })
  await page.goto("/")
  const compose = page.getByRole("radio", { name: "新邮件" })
  await compose.click()
  await page.getByRole("button", { name: "抄送 / 密送" }).click()
  for (const [id, value] of Object.entries(envelope)) await page.locator("#" + id).fill(value)
  const body = page.locator(".letter-editor")
  await body.click()
  await page.keyboard.insertText(prose)
  await page.locator('.manual input[type="file"][multiple]').setInputFiles({
    name: filename,
    mimeType: "text/plain",
    buffer: Buffer.from("评审材料"),
  })
  await expect(page.locator(".attachments")).toContainText(filename)
  await page.getByRole("button", { name: "发送", exact: true }).click()
  const dialog = page.getByRole("dialog", { name: "模拟发送这封邮件？" })
  await expect(dialog).toBeVisible()
  expect(requests).toHaveLength(0)
  await dialog.getByRole("button", { name: "确认发送" }).click()
  const status = page.locator(".send-status")
  async function complete(error = "", warning = "") {
    await expect.poll(() => polls.length).toBe(2)
    const route = polls[1]
    const { id } = route.request().postDataJSON()
    await route.fulfill({ json: { v: 1, id, result: { id: error ? "" : "sent-demo", warning, error } } })
  }
  return { requests, polls, complete, status, dialog, compose, body }
}

test("confirmation starts the flight immediately and a slow send leaves the next draft intact", async ({
  page,
}, info) => {
  const { requests, complete, status, dialog, compose } = await confirmSend(page)
  await expect(page.locator(".send-flight")).toBeVisible()
  await expect(dialog).toBeHidden()
  await expect(status).toContainText(/正在发送|发送中/)
  await page.locator(".send-flight").evaluate((node) => {
    for (const animation of node.getAnimations({ subtree: true })) {
      animation.pause()
      animation.currentTime = 480
    }
  })
  await page.screenshot({ path: info.outputPath("sending.png") })
  await page.locator(".send-flight").evaluate((node) => {
    for (const animation of node.getAnimations({ subtree: true })) animation.play()
  })
  await expect.poll(() => requests.length).toBe(1)
  await page.setViewportSize({ width: 780, height: 560 })
  await compose.click()
  const subject = page.locator("#subject")
  await expect(subject).toHaveValue("")
  await subject.fill("第二封仍在编辑")
  const heading = await page.locator(".manual-heading").boundingBox()
  const sending = await status.boundingBox()
  expect(sending!.y + sending!.height).toBeLessThanOrEqual(heading!.y)
  await complete()
  await expect(page.getByText(/未对外发送/)).toBeVisible()
  await expect(subject).toBeFocused()
  await expect(subject).toHaveValue("第二封仍在编辑")
  await expect(page.locator(".send-flight")).toHaveCount(0)
  expect(requests).toHaveLength(1)
})

test("a rejected send restores the original recipients, body and attachment for editing", async ({
  page,
}) => {
  const { requests, complete, status, body } = await confirmSend(page)
  await expect.poll(() => requests.length).toBe(1)
  const reason = "SMTP 服务器拒绝提交，请检查收件地址和邮箱发送限制"
  await complete(reason)
  await expect(status).toContainText(reason)
  await page.getByRole("button", { name: "重新编辑" }).click()
  for (const [id, value] of Object.entries(envelope)) await expect(page.locator("#" + id)).toHaveValue(value)
  await expect(body).toContainText(prose)
  await expect(page.getByRole("button", { name: "移除附件 " + filename })).toBeVisible()
  expect(requests).toHaveLength(1)
})

test("an ambiguous send result warns the user and never retries automatically", async ({ page }) => {
  await page.clock.install()
  const { requests, polls, status } = await confirmSend(page)
  await expect.poll(() => polls.length).toBe(2)
  await polls[1].abort("connectionreset")
  await expect(status).toContainText(/先在原邮箱核实|避免重复发送/)
  await page.clock.fastForward(60_000)
  expect(requests).toHaveLength(1)
})

test("an accepted message with a Sent copy warning never offers to send again", async ({ page }) => {
  const { requests, complete, status } = await confirmSend(page)
  const warning = "SMTP 服务器已接受邮件，未能确认已发送副本。请勿重复发送"
  await complete("", warning)
  await expect(status).toHaveAttribute("data-phase", "sent")
  await expect(status).toContainText(warning)
  await expect(status.getByRole("button", { name: "重新编辑" })).toHaveCount(0)
  await status.getByRole("button", { name: "关闭发送提示" }).click()
  await expect(status).toHaveCount(0)
  expect(requests).toHaveLength(1)
})

test("recovery protects a newer draft and reduced motion skips the flight", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" })
  const { compose, complete, requests, status } = await confirmSend(page)
  await expect(page.locator(".send-flight")).toBeHidden()
  await compose.click()
  await page.locator("#subject").fill("新草稿")
  await complete("SMTP 验证失败，请检查发件账号、授权码及 SMTP 服务是否开启")
  const edit = status.getByRole("button", { name: "重新编辑" })
  await edit.click()
  const replace = page.getByRole("dialog", { name: "替换正在编辑的邮件？" })
  await replace.getByRole("button", { name: "取消" }).click()
  await expect(page.locator("#subject")).toHaveValue("新草稿")
  await edit.click()
  await replace.getByRole("button", { name: "替换" }).click()
  await expect(page.locator("#subject")).toHaveValue(envelope.subject)
  await expect(status).toHaveCount(0)
  expect(requests).toHaveLength(1)
})
