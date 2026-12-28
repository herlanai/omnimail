import { expect, test, type Page } from "@playwright/test"

async function openDemo(page: Page) {
  const state = page.waitForResponse(
    (response) =>
      response.url().endsWith("/omniweb/v1/call") && response.request().postDataJSON().method === "app.state",
  )
  await page.goto("/")
  const { result } = await (await state).json()
  const sender = result.accounts.find((a: { email: string }) => a.email === result.prefs.email)
  // Even a misconfigured test host must never submit mail to a real account.
  expect(sender.local).toBe(true)
  return sender.email as string
}

test.afterEach(async ({ page }) => {
  expect((await page.pageErrors()).map((e) => e.message)).toEqual([])
})

test("manual draft survives switching, chunked attachment round trip and demo-only sending", async ({
  page,
}, info) => {
  const sender = await openDemo(page)
  const log: string[] = []
  page.on("request", (r) => {
    if (r.url().endsWith("/omniweb/v1/call")) log.push(r.postDataJSON().method)
  })
  const title = "手写信 · 冬日样册 " + Date.now()
  const recipient = "reader@example.invalid"
  const cc = "copy@example.invalid"
  const bcc = "private@example.invalid"
  const filename = "冬日样册.bin"
  const data = Buffer.alloc(80 * 1024, 0x37)

  const prompt = page.getByRole("textbox", { name: "写信要求" })
  const manual = page.getByRole("region", { name: "新邮件", exact: true })
  const body = manual.getByRole("textbox", { name: "正文", exact: true })
  const message = "这是还没有提交的聊天输入。"
  await prompt.fill(message)
  await page.getByRole("radio", { name: "新邮件" }).click()
  await expect(manual.getByRole("button", { name: "发件邮箱 " + sender })).toBeVisible()
  await expect(body).toHaveAttribute("contenteditable", "true")
  await expect(manual.getByRole("button", { name: /Markdown/i })).toHaveCount(0)
  await manual.getByLabel("收件人", { exact: true }).fill(recipient)
  await manual.getByLabel("主题", { exact: true }).fill(title)
  await body.click()
  await page.keyboard.insertText("请核对样册。")
  await expect(body).toContainText("请核对样册。")
  await page.getByRole("radio", { name: "对话", exact: true }).click()
  await expect(prompt).toHaveValue(message)
  await page.getByRole("radio", { name: "新邮件" }).click()
  await expect(manual.getByLabel("主题", { exact: true })).toHaveValue(title)
  await expect(body).toContainText("请核对样册。")
  await manual.getByRole("button", { name: "抄送 / 密送" }).click()
  await manual.getByLabel("抄送", { exact: true }).fill(cc)
  await manual.getByLabel("密送", { exact: true }).fill(bcc)
  await body.click()
  await page.keyboard.press("ControlOrMeta+a")
  await page.keyboard.press("Backspace")
  await expect(body).toHaveText("")
  await body.evaluate((element) => {
    const clipboardData = new DataTransfer()
    clipboardData.setData("text/plain", "## 样册校对\n\n请核对**冬日版**样册。\n\n- 封面\n- 目录")
    element.dispatchEvent(new ClipboardEvent("paste", { clipboardData, bubbles: true, cancelable: true }))
  })
  await expect(body.locator("h2")).toHaveText("样册校对")
  await expect(body.locator("strong")).toHaveText("冬日版")
  await expect(body.locator("li")).toHaveText(["封面", "目录"])
  await manual
    .locator('input[type="file"][multiple]')
    .setInputFiles({ name: filename, mimeType: "application/octet-stream", buffer: data })
  await expect(manual.getByRole("button", { name: "移除附件 " + filename })).toBeVisible()
  await page.screenshot({ path: info.outputPath("manual.png") })

  await manual.getByRole("button", { name: "保存草稿" }).click()
  await expect(manual.getByRole("status")).toHaveText("已保存")
  expect(log.filter((m) => m === "mail.upload").length).toBeGreaterThan(1)
  await manual.getByRole("button", { name: "保存并关闭" }).click()
  const row = page.locator(".mail-row").filter({ hasText: title })
  await expect(row).toHaveCount(1)
  await row.click()
  const letter = page.locator(".reading")
  await expect(letter).toContainText(cc)
  await expect(letter).toContainText(bcc)
  const href = await letter.getByRole("link", { name: filename }).getAttribute("href")
  expect(Buffer.from(href!.split(",")[1], "base64").equals(data)).toBeTruthy()

  await letter.getByRole("button", { name: "编辑草稿" }).click()
  await expect(manual.getByLabel("抄送", { exact: true })).toHaveValue(cc)
  await expect(manual.getByLabel("密送", { exact: true })).toHaveValue(bcc)
  await expect(body.locator("h2")).toHaveText("样册校对")
  await expect(body.locator("strong")).toHaveText("冬日版")
  await expect(body.locator("li")).toHaveText(["封面", "目录"])
  await manual.getByLabel("主题", { exact: true }).fill(title + " 修订")
  await manual.getByRole("button", { name: "保存草稿" }).click()
  await expect(manual.getByRole("status")).toHaveText("已保存")
  const send = manual.getByRole("button", { name: "发送", exact: true })
  await send.click()
  const review = page.getByRole("dialog", { name: "模拟发送这封邮件？" })
  await expect(review.locator("dd")).toHaveText([sender, recipient, cc, bcc, title + " 修订", filename])
  await page.screenshot({ path: info.outputPath("confirm-demo.png") })
  await review.getByRole("button", { name: "取消" }).click()
  await expect(review).toHaveCount(0)
  expect(log).not.toContain("mail.send")
  await send.click()
  await review.getByRole("button", { name: "确认发送" }).click()
  await expect(page.getByRole("navigation").getByRole("button", { name: "已发送" })).toHaveAttribute(
    "aria-current",
    "page",
  )
  // Navigation is immediate. The attachment uploads and receipt are asynchronous.
  await expect(page.locator(".send-status")).toContainText("未对外发送")
  expect(log.filter((m) => m === "mail.send")).toHaveLength(1)
  expect(log).toContain("mail.receipt")
  await expect(row).toHaveCount(1)
  await row.click()
  await expect(letter).toContainText(title + " 修订")
  await expect(letter.getByRole("link", { name: filename })).toBeVisible()
  await page
    .getByRole("navigation")
    .getByRole("button", { name: /^草稿箱/ })
    .click()
  await page.getByRole("searchbox", { name: "搜索当前文件夹" }).fill(title)
  await expect(page.getByText("没有匹配的邮件")).toBeVisible()
})

test.describe("English writing surfaces", () => {
  test.use({ locale: "en-US" })
  for (const size of [
    { width: 360, height: 800 },
    { width: 780, height: 560 },
  ]) {
    test("review a chat draft at " + size.width + "px without sending", async ({ page }, info) => {
      await page.setViewportSize(size)
      await openDemo(page)
      await expect(page.getByRole("heading", { name: "Who would you like to email?" })).toBeVisible()
      await page.screenshot({ path: info.outputPath("english-home.png") })
      await page.getByRole("button", { name: "Meeting invite", exact: true }).click()
      const prompt = page.getByRole("textbox", { name: "Writing instructions" })
      await expect(prompt).toHaveValue(/Write to siyuan@example.com/)
      await prompt.press("Enter")
      const review = page.getByRole("button", { name: "Review & send", exact: true })
      await expect(review).toBeVisible()
      await review.scrollIntoViewIfNeeded()
      await page.screenshot({ path: info.outputPath("english-chat.png") })
      await review.click()
      const manual = page.getByRole("region", { name: "New mail", exact: true })
      await expect(manual.getByLabel("To", { exact: true })).toHaveValue("siyuan@example.com")
      await expect(manual.getByLabel("Subject", { exact: true })).toHaveValue("Meeting invitation")
      await expect(manual.getByRole("textbox", { name: "Message body" })).toContainText("Friday")
      await expect(manual.getByRole("toolbar", { name: "Formatting" })).toBeVisible()
      await expect(manual.getByRole("button", { name: /Markdown/i })).toHaveCount(0)
      await expect(manual.getByRole("button", { name: "Send", exact: true })).toBeVisible()
      await page.screenshot({ path: info.outputPath("english-editor.png") })
      await manual.getByLabel("Subject", { exact: true }).fill("Unsaved edits")
      await manual.getByRole("button", { name: "Close", exact: true }).click()
      const discard = page.getByRole("dialog", { name: "Discard unsaved changes?" })
      await discard.getByRole("button", { name: "Cancel" }).click()
      await expect(manual.getByLabel("Subject", { exact: true })).toHaveValue("Unsaved edits")
      await manual.getByRole("button", { name: "Close", exact: true }).click()
      await discard.getByRole("button", { name: "Discard changes" }).click()
      await expect(review).toBeVisible()
    })
  }
})
