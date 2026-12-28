import { expect, test, type Page } from "@playwright/test"
import { readFileSync } from "node:fs"
import { readFile } from "node:fs/promises"
import type { Message } from "../src/api"

const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+cCisAAAAASUVORK5CYII="
const icon = readFileSync(new URL("../assets/mark.png", import.meta.url), "base64")
const tracker = "https://tracker.example.invalid/"
const plain = "请在周四前确认。\n\n参考 https://example.invalid/plan。\n\n> 收到，我会及时回复。"
const notes = '明天的议程\n<img src="' + tracker + 'notes">'
const formatted = `
  <p>小林，你好！</p>
  <p style="color:#42685f; font-weight:600">新版首页已准备好，请在周四前确认以下两项。</p>
  <table>
    <thead><tr><th>事项</th><th>负责人</th></tr></thead>
    <tbody><tr><td>导航交互</td><td>林夏</td></tr><tr><td>移动端布局</td><td>陈思远</td></tr></tbody>
  </table>
  <blockquote>评审时请带上最新原型。<img src="data:image/png;base64,${png}" alt="mark"></blockquote>
`

// Exercise the view independently of the server-side sanitizer, including a
// malformed response that should never be produced by an actual account.
async function openMessage(page: Page, overrides: Partial<Message> = {}, en = false) {
  const remote: string[] = []
  const message: Message = {
    id: "reader-test",
    folder: "inbox",
    from: "siyuan@example.com",
    fromName: "陈思远",
    to: "lin@example.com",
    cc: "xia@example.com",
    bcc: "secret@example.com",
    subject: "新版首页 · 设计评审",
    body: plain,
    richBody: formatted,
    html: "<h1>Private editor content</h1>",
    date: "2026-12-08T08:30:00.000Z",
    preview: "Review",
    unread: false,
    starred: true,
    attachments: [
      { name: "议程.txt", data: Buffer.from(notes).toString("base64") },
      { name: "mark.png", data: icon },
    ],
    ...overrides,
  }
  await page.context().route(tracker + "**", (route) => {
    remote.push(route.request().url())
    return route.abort()
  })
  await page.route("**/omniweb/v1/call", async (route) => {
    const { method, id, params } = route.request().postDataJSON()
    if (method === "app.state") {
      const response = await route.fetch()
      const json = await response.json()
      expect(json.result.accounts.every((a: { local: boolean }) => a.local)).toBe(true)
      Object.assign(json.result.prefs, { email: "lin@example.com", language: en ? "en" : "zh", dark: en })
      return route.fulfill({ response, json })
    }
    if (method === "mail.list" || method === "mail.read") {
      const rows = [message, { ...message, id: "reader-second", subject: "Agenda" }]
      const messages = method === "mail.read" ? rows.filter((m) => m.id === params.id) : rows
      return route.fulfill({ json: { v: 1, id, result: { messages, error: "" } } })
    }
    return route.continue()
  })
  await page.goto("/")
  await page
    .getByRole("navigation")
    .getByRole("button", { name: /^(收件箱|Inbox)/ })
    .click()
  await page.locator(".mail-row").filter({ hasText: message.subject }).click()
  const article = page.getByRole("article", { name: en ? "Message body" : "邮件正文" })
  await expect(article).toBeVisible()
  return { article, remote }
}

test("inspect headers, switch between formatted and plain mail and isolate sender markup", async ({
  page,
}, info) => {
  const untrusted = `
    <style>@import url('${tracker}sheet');body {display:none}</style>
    <link rel="preload" as="image" href="${tracker}preload">
    <script>document.body.dataset.sender = 'executed'</script>
    <form action="${tracker}submit"><button>Submit</button></form>
    <iframe src="${tracker}frame"></iframe>
    <img src="${tracker}pixel" srcset="${tracker}set" onerror="document.body.dataset.sender='executed'">
    <svg onload="document.body.dataset.sender='executed'"><image href="${tracker}svg"></image></svg>
    <a href="javascript:alert(1)"><span id="spoof" style="position:fixed;background:url('${tracker}css')"> </span></a>
  `
  const { article, remote } = await openMessage(page, { richBody: formatted + untrusted })
  const details = page.getByRole("button", { name: "发给 lin@example.com" })
  await expect(details).toHaveAttribute("aria-expanded", "false")
  await details.click()
  await expect(details).toHaveAttribute("aria-expanded", "true")
  await expect(page.locator(".reader-details")).toContainText("siyuan@example.com")
  await expect(page.locator(".reading")).toContainText("xia@example.com")
  await expect(page.locator(".reading")).not.toContainText("secret@example.com")
  await details.click()
  await expect(page.locator(".reader-details")).toBeHidden()
  await expect(article.locator("tbody tr")).toHaveCount(2)
  await expect(article.locator("p").nth(1)).toHaveCSS("color", "rgb(66, 104, 95)")
  await expect(article.locator("blockquote")).toContainText("最新原型")
  await expect(article.locator("img")).toHaveAttribute("src", "data:image/png;base64," + png)
  await expect(
    article.locator("iframe,script,link,svg,style,form,a,[id],[onerror],[style*=url]"),
  ).toHaveCount(0)
  await expect(article).not.toContainText("Private editor content")
  await page.screenshot({ path: info.outputPath("reader-detail.png"), animations: "disabled" })
  const popup = page.waitForEvent("popup")
  await page.getByRole("button", { name: "独立窗口" }).click()
  const separate = await popup
  await expect(separate.locator("tbody tr")).toHaveCount(2)
  await expect(separate.locator("body script, iframe, [onerror]")).toHaveCount(0)
  await separate.close()
  await page.getByRole("button", { name: "查看纯文本" }).click()
  await expect(article.getByRole("table")).toHaveCount(0)
  await expect(article.locator("blockquote")).toHaveText("收到，我会及时回复。")
  const link = article.getByRole("link", { name: "https://example.invalid/plan", exact: true })
  await expect(link).toHaveAttribute("rel", /noopener noreferrer/)
  await page.getByRole("button", { name: "查看排版" }).click()
  await expect(article.getByRole("table")).toBeVisible()
  const prev = page.getByRole("button", { name: "上一封" })
  const next = page.getByRole("button", { name: "下一封" })
  await expect(prev).toBeDisabled()
  await next.click()
  await expect(page.getByRole("heading", { name: "Agenda" })).toBeVisible()
  await expect(next).toBeDisabled()
  await prev.click()
  await expect(page.getByRole("heading", { name: "新版首页 · 设计评审" })).toBeVisible()
  expect(await page.locator("body").getAttribute("data-sender")).toBeNull()
  expect(remote).toEqual([])
})

for (const width of [1280, 360]) {
  test(`message controls stay in place while a long email scrolls at ${width}px`, async ({ page }, info) => {
    const sections = ["导航交互", "移动端布局", "深色模式", "多语言适配", "无障碍", "上线检查"]
    const checklist = sections.map(
      (title) => `<h3>${title}</h3><p>请在评审前核对最新原型，并在对应的设计稿上标注修改意见。</p>
        <ul><li>确认本周的修改范围</li><li>记录需要跟进的问题和负责人</li></ul>`,
    )
    const { article } = await openMessage(page, { richBody: formatted + checklist.join("") })
    await page.setViewportSize({ width, height: 800 })
    const toolbar = page.locator(".reader-top")
    const subject = page.getByRole("heading", { name: "新版首页 · 设计评审" })
    await expect(subject).toBeInViewport()
    await article.locator("p").first().hover()
    const before = await toolbar.boundingBox()
    await page.mouse.wheel(0, 500)
    await expect(subject).not.toBeInViewport()
    await expect(toolbar).toBeInViewport({ ratio: 1 })
    expect(await toolbar.boundingBox()).toEqual(before)
    await page.screenshot({ path: info.outputPath(`reader-scrolled-${width}.png`), animations: "disabled" })
    await page.getByRole("button", { name: "下一封" }).click()
    await expect(page.getByRole("heading", { name: "Agenda" })).toBeInViewport()
  })
}

test("preview local text and raster attachments and download the original bytes", async ({ page }) => {
  const { article, remote } = await openMessage(page, { richBody: "<script>ignored</script>" })
  await expect(article).toContainText("请在周四前确认。")
  await expect(page.getByRole("button", { name: "查看纯文本" })).toHaveCount(0)
  const files = page.getByRole("region", { name: "邮件附件" })
  await files.getByRole("button", { name: "预览附件 议程.txt" }).click()
  const preview = page.getByRole("dialog", { name: "附件预览" })
  await expect(preview.locator("pre")).toHaveText(notes)
  await expect(preview.locator("img")).toHaveCount(0)
  await page.keyboard.press("Escape")
  await expect(preview).toHaveCount(0)
  await files.getByRole("button", { name: "预览附件 mark.png" }).click()
  await expect(preview.getByRole("img", { name: "mark.png" })).toHaveAttribute(
    "src",
    "data:image/png;base64," + icon,
  )
  await preview.getByRole("button", { name: "关闭" }).click()
  const pending = page.waitForEvent("download")
  await files.getByRole("link", { name: "议程.txt" }).click()
  const download = await pending
  expect(download.suggestedFilename()).toBe("议程.txt")
  expect(await readFile(await download.path(), "utf8")).toBe(notes)
  expect(remote).toEqual([])
})

test("English dark reading layout wraps long headers and wide tables on a narrow screen", async ({
  page,
}, info) => {
  const name = "launch-".repeat(10) + "plan.pdf"
  const { article } = await openMessage(
    page,
    {
      subject: "Release notes and rollout checklist",
      fromName: "Design Studio",
      to: "lin@example.com, delivery@example.com",
      cc: undefined,
      richBody:
        '<p style="color:black;background-color:white">Please check the release plan.</p><table><tr>' +
        ["Milestone", "Target date", "Owner", "Details", "Tickets", "Status"]
          .map((label) => "<th>" + label + "</th>")
          .join("") +
        "</tr></table>",
      attachments: [{ name, data: "cGRm" }],
    },
    true,
  )
  await page.setViewportSize({ width: 360, height: 800 })
  await page.getByRole("button", { name: /^To lin@example.com/ }).click()
  await expect(article.locator("p")).not.toHaveAttribute("style", /color/)
  await expect(page.getByRole("button", { name: "Show plain text" })).toBeInViewport()
  await expect(page.getByRole("link", { name })).toBeVisible()
  const table = article.locator(".reader-table")
  expect(await table.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true)
  expect(
    await table
      .locator("th")
      .first()
      .evaluate((el) => {
        // The adjacent two-word heading may wrap. "Milestone" itself must not.
        const range = document.createRange()
        range.selectNodeContents(el)
        return range.getClientRects().length
      }),
  ).toBe(1)
  for (const selector of [".mail-pane", ".reader-top", ".reading"]) {
    expect(await page.locator(selector).evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  }
  await page.screenshot({ path: info.outputPath("reader-detail-mobile.png"), animations: "disabled" })
})
