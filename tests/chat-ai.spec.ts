import { expect, test, type Page } from "@playwright/test"
import type { State } from "../src/api"
import type { Services } from "../src/services.gen"

async function openDemo(page: Page) {
  const response = page.waitForResponse(
    (r) => r.url().endsWith("/omniweb/v1/call") && r.request().postDataJSON().method === "app.state",
  )
  await page.goto("/")
  const { result }: { result: State } = await (await response).json()
  const sender = result.prefs.email
  expect(result.accounts?.find((a) => a.email === sender)?.local).toBe(true)
  expect(result.model.url).toBe("")
  return sender
}

test("a chat send request opens the saved draft and requires two explicit clicks", async ({ page }) => {
  const sender = await openDemo(page)
  const submissions: Services["mail.send"]["input"][] = []
  page.on("request", (r) => {
    if (!r.url().endsWith("/omniweb/v1/call")) return
    const { method, params } = r.postDataJSON()
    if (method === "mail.send") submissions.push(params)
  })
  const subject = "春季展览安排" + Date.now()
  const prompt = page.getByRole("textbox", { name: "写信要求" })
  await prompt.fill("给林夏写封邮件，主题是" + subject + "，告诉她周五见")
  await prompt.press("Enter")
  await expect(page.getByRole("button", { name: "检查并发送" })).toBeVisible()
  await expect(page.getByRole("button", { name: "翻译成英文" })).toHaveCount(0)
  await prompt.fill("发送这封邮件")
  await prompt.press("Enter")

  const editor = page.getByRole("region", { name: "新邮件", exact: true })
  await expect(editor.getByRole("heading", { name: "发送前核对" })).toBeVisible()
  await expect(editor.getByLabel("收件人", { exact: true })).toHaveValue("xia@example.com")
  await expect(editor.getByLabel("主题", { exact: true })).toHaveValue(subject)
  await expect(editor.getByRole("textbox", { name: "正文", exact: true })).toContainText("周五见")
  const confirm = page.getByRole("dialog", { name: "模拟发送这封邮件？" })
  await expect(confirm).toHaveCount(0)
  expect(submissions).toHaveLength(0)
  const send = editor.getByRole("button", { name: "发送", exact: true })
  await send.click()
  await expect(confirm.locator("dd")).toHaveText([sender, "xia@example.com", subject])
  await confirm.getByRole("button", { name: "取消" }).click()
  await expect(confirm).toHaveCount(0)
  expect(submissions).toHaveLength(0)
  await send.click()
  await confirm.getByRole("button", { name: "确认发送" }).click()
  await expect(page.locator(".mail-row").filter({ hasText: subject })).toHaveCount(1)
  expect(submissions).toHaveLength(1)
  expect(submissions[0]).toMatchObject({
    confirm: true,
    letter: { from: sender, subject, id: expect.any(String) },
  })
})

test("reviewing a chat draft protects unsaved editor changes", async ({ page }) => {
  await openDemo(page)
  const editor = page.getByRole("region", { name: "新邮件", exact: true })
  await page.getByRole("radio", { name: "新邮件" }).click()
  const original = "保留正在编辑的邮件"
  await editor.getByLabel("主题", { exact: true }).fill(original)
  await page.getByRole("radio", { name: "对话", exact: true }).click()
  const prompt = page.getByRole("textbox", { name: "写信要求" })
  await prompt.fill("给林夏写封邮件，主题是周五安排，问她下午是否有空")
  await prompt.press("Enter")
  await expect(page.getByRole("button", { name: "检查并发送" })).toBeVisible()
  await prompt.fill("发送这封邮件")
  await prompt.press("Enter")
  const replace = page.getByRole("dialog", { name: "替换正在编辑的邮件？" })
  await replace.getByRole("button", { name: "取消" }).click()
  await page.getByRole("radio", { name: "新邮件" }).click()
  await expect(editor.getByLabel("主题", { exact: true })).toHaveValue(original)
})
