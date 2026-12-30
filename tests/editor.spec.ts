import { expect, test, type Page } from "@playwright/test"
import type { Letter } from "../src/api"

async function openEditor(page: Page) {
  const startup = page.waitForResponse(
    (response) =>
      response.url().endsWith("/omniweb/v1/call") && response.request().postDataJSON().method === "app.state",
  )
  await page.goto("/")
  const { result } = await (await startup).json()
  const sender = result.accounts.find((a: { email: string }) => a.email === result.prefs.email)
  expect(sender.local).toBe(true)
  await page.getByRole("radio", { name: "新邮件" }).click()
  const manual = page.getByRole("region", { name: "新邮件", exact: true })
  const body = manual.getByRole("textbox", { name: "正文", exact: true })
  const tools = manual.getByRole("toolbar", { name: "正文格式" })
  const style = tools.getByRole("button", { name: "段落样式" })
  const subject = manual.getByLabel("主题", { exact: true })
  await expect(manual.getByRole("button", { name: "发件邮箱 " + sender.email })).toBeVisible()
  await expect(body).toHaveAttribute("contenteditable", "true")
  await expect(tools).toBeVisible()
  await expect(tools.getByRole("button", { name: /Markdown/i })).toHaveCount(0)
  await manual.getByLabel("收件人", { exact: true }).fill("siyuan@example.com")

  // Inspect the actual saved representations, then fetch this same draft from
  // the demo mailbox. Reopening must render it without the original editor.
  async function saveAndReopen(label: string) {
    const title = label + " " + Date.now()
    await subject.fill(title)
    const saved = page.waitForResponse(
      (response) =>
        response.url().endsWith("/omniweb/v1/call") &&
        response.request().postDataJSON().method === "mail.compose",
    )
    await manual.getByRole("button", { name: "保存并关闭" }).click()
    const response = await saved
    const letter: Letter = response.request().postDataJSON().params.letter
    expect(letter.subject).toBe(title)
    expect((await response.json()).result.error).toBeFalsy()
    const row = page.locator(".mail-row").filter({ hasText: title })
    await expect(row).toHaveCount(1)
    await page.reload()
    await page
      .getByRole("navigation", { name: "邮箱文件夹" })
      .getByRole("button", { name: /^草稿箱/ })
      .click()
    await row.click()
    await page.locator(".reading").getByRole("button", { name: "编辑草稿" }).click()
    await expect(subject).toHaveValue(title)
    return letter
  }
  return { subject, body, tools, style, saveAndReopen }
}

test.afterEach(async ({ page }) => {
  expect((await page.pageErrors()).map((error) => error.message)).toEqual([])
})

test("typing # and ## changes block style immediately and survives reopening the saved draft", async ({
  page,
}, info) => {
  const { subject, body, style, saveAndReopen } = await openEditor(page)
  await subject.fill("春季新品发布会 · 会前准备")
  await body.click()

  // Exercise input rules with real key events, including the triggering space.
  await page.keyboard.type("# ")
  await expect(style).toHaveText("H1")
  await page.keyboard.insertText("春季新品发布会")
  await page.keyboard.press("Enter")
  await expect(style).toHaveText("正文")
  await page.keyboard.insertText("思远你好，周五下午三点我们一起过一遍发布流程。")
  await page.keyboard.press("Enter")
  await page.keyboard.type("## ")
  await expect(style).toHaveText("H2")
  await page.keyboard.insertText("会前准备")
  await page.keyboard.press("Enter")
  await page.keyboard.insertText("请带上最新的产品样册和现场布置图，方便大家核对细节。")
  await expect(body.locator("h1")).toHaveText("春季新品发布会")
  await expect(body.locator("h2")).toHaveText("会前准备")
  await expect(body.locator("p")).toContainText([/思远你好/, /产品样册/])
  await expect(body).not.toContainText("#")
  await page.screenshot({ path: info.outputPath("tiptap-headings.png") })

  const letter = await saveAndReopen("春季发布会手稿")
  expect(letter.markdown).toMatch(/^# 春季新品发布会\n/)
  expect(letter.markdown).toMatch(/\n## 会前准备\n/)
  expect(letter.html).toMatch(/<h1[^>]*>春季新品发布会<\/h1>/)
  expect(letter.body).toContain("会前准备")
  expect(letter.body).not.toContain("#")
  await expect(body.locator("h1")).toHaveText("春季新品发布会")
  await expect(body.locator("h2")).toHaveText("会前准备")
  await expect(body.locator("p")).toContainText([/思远你好/, /产品样册/])
})

test("keyboard slash menu, paragraph picker and table editing work in the same letter", async ({ page }) => {
  const { body, tools, style, saveAndReopen } = await openEditor(page)
  await body.click()
  await page.keyboard.type("/h3")
  const menu = page.getByRole("listbox", { name: "快速插入" })
  await expect(menu.getByRole("option", { name: "3 级标题" })).toHaveAttribute("aria-selected", "true")
  await page.keyboard.press("Enter")
  await expect(menu).toHaveCount(0)
  await expect(style).toHaveText("H3")
  await page.keyboard.insertText("分工安排")
  await expect(body.locator("h3")).toHaveText("分工安排")
  await expect(body).not.toContainText("/h3")
  await page.keyboard.press("Enter")
  await page.keyboard.insertText("请于本周内核对")
  await style.click()
  await page.getByRole("button", { name: "2 级标题", exact: true }).click()
  await expect(body.locator("h2")).toHaveText("请于本周内核对")
  await style.click()
  await page.getByRole("button", { name: "正文段落", exact: true }).click()
  await expect(body.locator("p").first()).toHaveText("请于本周内核对")
  await expect(body).toBeFocused()
  await page.keyboard.press("Enter")
  await tools.getByRole("button", { name: "插入", exact: true }).click()
  await page.getByRole("button", { name: "表格", exact: true }).click()
  const table = body.locator("table")
  await expect(table.locator("tr")).toHaveCount(3)
  await expect(table.locator("th")).toHaveCount(3)
  await table.locator("th").first().click()
  await page.keyboard.insertText("负责人")
  await tools.getByRole("button", { name: "编辑表格" }).click()
  await page.getByRole("button", { name: "下方插行" }).click()
  await expect(table.locator("tr")).toHaveCount(4)
  // Tiptap restores focus on the next animation frame after inserting the row.
  await expect(body).toBeFocused()
  const letter = await saveAndReopen("分工表手稿")
  expect(letter.markdown).toContain("### 分工安排")
  expect(letter.markdown).toMatch(/\|\s*负责人\s*\|/)
  expect(letter.html).toContain("<table")
  await expect(body.locator("h3")).toHaveText("分工安排")
  await expect(table.locator("tr")).toHaveCount(4)
  await expect(table.locator("th").first()).toHaveText("负责人")
})

test("plain Markdown paste renders rich blocks without requesting remote images", async ({ page }) => {
  const tracker = "https://tracker.example.invalid/pixel.png"
  const requests: string[] = []
  await page.route("https://tracker.example.invalid/**", async (route) => {
    requests.push(route.request().url())
    await route.abort()
  })
  const { body, tools, saveAndReopen } = await openEditor(page)
  await body.click()
  const markdown = [
    "## 设计评审",
    "请查看 **新版** 样册。",
    "- 核对页码\n- 确认尺寸",
    "![远程图片](" + tracker + ")",
  ].join("\n\n")
  await body.evaluate((element, text) => {
    const clipboardData = new DataTransfer()
    clipboardData.setData("text/plain", text)
    element.dispatchEvent(new ClipboardEvent("paste", { clipboardData, bubbles: true, cancelable: true }))
  }, markdown)
  await expect(body.locator("h2")).toHaveText("设计评审")
  await expect(body.locator("strong")).toHaveText("新版")
  await expect(body.locator("li")).toHaveText(["核对页码", "确认尺寸"])
  await expect(body.locator("img")).toHaveCount(0)
  await expect(tools.getByRole("button", { name: "加粗", exact: true })).toBeVisible()
  const letter = await saveAndReopen("评审会粘贴稿")
  expect(letter.markdown).toContain("**新版**")
  expect(letter.html).toContain("<strong>新版</strong>")
  expect(JSON.stringify(letter)).not.toContain("tracker.example.invalid")
  await expect(body.locator("h2")).toHaveText("设计评审")
  await expect(body.locator("strong")).toHaveText("新版")
  await expect(body.locator("li")).toHaveText(["核对页码", "确认尺寸"])
  await expect(body.locator("img")).toHaveCount(0)
  expect(requests).toEqual([])
})
