import { expect, test } from "@playwright/test"
import { fulfillStream, rpcPattern } from "./omni-stream"
import type { Services } from "../src/services.gen"

test("switching to chat continues one reply, preserves the quote and asks before sending", async ({
  page,
}, info) => {
  const tasks: Services["mail.writing"]["input"][] = []
  const saved: Services["mail.compose"]["input"][] = []
  const sends: string[] = []
  const output = ["明天下午两点方便，我们一起看看新版首页吧。", "明天下午两点见！"]
  await page.route(rpcPattern, async (route) => {
    const { method, id, params } = route.request().postDataJSON()
    const respond = (result: unknown) => route.fulfill({ json: { v: 1, id, result } })
    if (method === "app.state") {
      const response = await route.fetch()
      const { result } = await response.json()
      result.prefs.email = "lin@example.com"
      result.prefs.language = "zh"
      result.model = { name: "ReplyTest", url: "https://mock.invalid", key: false }
      return respond(result)
    }
    if (method === "mail.writing") {
      tasks.push(params)
      return fulfillStream(route, { body: output[tasks.length - 1], error: "" })
    }
    if (method === "mail.compose") {
      saved.push(params)
      return respond({ id: "reply-draft", warning: "", error: "" })
    }
    if (method === "mail.send" || method === "mail.chat") {
      sends.push(method)
      return route.abort()
    }
    return route.continue()
  })
  await page.goto("/")
  await page
    .getByRole("navigation")
    .getByRole("button", { name: /^收件箱/ })
    .click()
  await page.locator(".mail-row").filter({ hasText: "新版首页设计反馈" }).click()
  await page
    .getByRole("toolbar", { name: "邮件操作" })
    .getByRole("button", { name: "回复", exact: true })
    .click()
  await expect(page.locator(".letter-editor blockquote")).toContainText("移动端布局")
  const chat = page.getByRole("radio", { name: "对话", exact: true })
  await chat.click()
  const panel = page.locator(".reply-letter")
  await expect(panel).toContainText("siyuan@example.com")
  await expect(panel).toContainText("Re: 新版首页设计反馈")
  expect(tasks).toHaveLength(0)
  const prompt = page.getByRole("textbox", { name: "写信要求" })
  const request = "约明天下午两点一起看"
  await prompt.fill(request)
  await prompt.press("Enter")
  await expect(panel).toContainText("回复已写好，要发送吗？")
  expect(tasks[0]).toMatchObject({ mode: "reply", instruction: request })
  expect(tasks[0].body).toContain("移动端布局")
  expect(tasks[0].body).not.toContain("@example.com")
  expect(saved[0].letter).toMatchObject({
    to: "siyuan@example.com",
    from: "lin@example.com",
    subject: "Re: 新版首页设计反馈",
  })
  expect(saved[0].letter?.body).toContain(output[0])
  expect(saved[0].letter?.body).toContain("移动端布局")
  await page.screenshot({ path: info.outputPath("reply-chat.png"), animations: "disabled" })
  await panel.getByRole("button", { name: "继续编辑" }).click()
  await expect(page.locator(".letter-editor blockquote")).toHaveCount(1)
  await expect(page.locator(".letter-editor p").first()).toHaveText(output[0])
  await chat.click()
  await prompt.fill("再短一点")
  await prompt.press("Enter")
  await expect(panel).toContainText(output[1])
  expect(tasks[1].instruction).toContain(output[0])
  expect(tasks[1].body).toContain("移动端布局")
  expect(saved[1].letter?.id).toBe("reply-draft")
  await page.getByRole("button", { name: "暂不发送" }).click()
  await expect(panel).toContainText("已保留草稿")
  await prompt.fill("确认发送")
  await prompt.press("Enter")
  await expect(page.getByRole("heading", { name: "发送前核对" })).toBeVisible()
  await expect(page.locator("#to")).toHaveValue("siyuan@example.com")
  await expect(page.locator(".letter-editor blockquote")).toHaveCount(1)
  expect(sends).toEqual([])
  expect(tasks).toHaveLength(2)
  expect(saved).toHaveLength(2)
})

test("configured addresses hide demos in every account picker", async ({ page }) => {
  const email = "writer@demo.invalid"
  await page.route("**/omniweb/v1/call", async (route) => {
    if (route.request().postDataJSON().method !== "app.state") return route.continue()
    const response = await route.fetch()
    const json = await response.json()
    json.result.accounts.push({
      email,
      name: "Writer",
      local: false,
      server: { email, protocol: "imap", host: "imap.demo.invalid", port: 993 },
      unread: 0,
      drafts: 0,
    })
    json.result.prefs.email = "lin@example.com"
    json.result.prefs.language = "zh"
    return route.fulfill({ response, json })
  })
  await page.goto("/")
  for (const prefix of ["切换邮箱 ", "发件邮箱 "]) {
    await page.getByRole("button", { name: prefix + email }).click()
    const menu = page.locator(".account-menu")
    await expect(menu).toContainText(email)
    await expect(menu).not.toContainText("@example.com")
    await page.keyboard.press("Escape")
  }
  await page.getByRole("button", { name: "设置", exact: true }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toContainText(email)
  await expect(dialog).not.toContainText("@example.com")
})
