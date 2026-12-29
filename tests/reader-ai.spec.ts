import { expect, test, type Page } from "@playwright/test"
import type { Services } from "../src/services.gen"

type Request = Services["mail.writing"]["input"]
const original = "明天下午方便讨论新版首页吗？\n\n备注里的 **原样文字** 请保留。"
const reply = "明天下午两点可以。请发会议邀请，谢谢！"
const summary = "Siyuan wants to discuss the homepage tomorrow afternoon."
const actions = "• Confirm a time.\n• Review the homepage."

// Keep the real demo inbox and reader. Inject a model only in this browser
// context and intercept every completion, send, and clipboard write.
async function read(
  page: Page,
  options: {
    offline?: boolean
    body?: string
    respond?: (input: Request) => Promise<{ body: string; error: string }>
  } = {},
) {
  const requests: Request[] = []
  const writes: string[] = []
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText: async (text: string) => sessionStorage.setItem("readerCopy", text) },
    })
  })
  await page.route("**/omniweb/v1/call", async (route) => {
    const { method, id, params } = route.request().postDataJSON()
    if (method === "app.state" || method === "mail.read") {
      const response = await route.fetch()
      const json = await response.json()
      if (method === "app.state") {
        expect(json.result.accounts.every((a: { local: boolean }) => a.local)).toBe(true)
        json.result.prefs.email = "lin@example.com"
        json.result.prefs.language = "system"
        json.result.model = options.offline
          ? { url: "", name: "", key: false }
          : { url: "https://example.invalid/v1", name: "Preview model", key: false }
      } else if (!options.offline && params.id === "in-0") {
        Object.assign(json.result.messages[0], {
          body: options.body ?? original,
          subject: "Re: 设计评审",
          cc: "private@example.invalid",
          html: "<b>hidden metadata</b>",
          markdown: "_private_",
          preview: "Preview only",
          attachments: [{ name: "private.txt", data: "cHJpdmF0ZQ==" }],
        })
      }
      return route.fulfill({ response, json })
    }
    if (/^mail\.(compose|send|upload|save|chat)$/.test(method)) {
      writes.push(method)
      return route.abort()
    }
    if (method !== "mail.writing") return route.continue()
    requests.push(params)
    const body = { reply, summarize: summary, actions, translateText: "Translated by the configured model." }[
      params.mode as string
    ]
    const result = options.respond ? await options.respond(params) : { body, error: "" }
    return route.fulfill({ json: { v: 1, id, result } })
  })
  await page.goto("/")
  await page
    .getByRole("navigation")
    .getByRole("button", { name: /^(收件箱|Inbox)/ })
    .click()
  await page.locator(".mail-row").filter({ hasText: "新版首页设计反馈" }).click()
  const tools = page.getByRole("toolbar", { name: /^(邮件操作|Message actions)$/ })
  const open = tools.getByRole("button", { name: /^(AI 助手|AI assistant)$/ })
  await expect(open).toBeVisible()
  const dialog = page.getByRole("dialog", { name: /^(AI 助手|AI assistant)$/ })
  return { tools, open, dialog, requests, writes }
}

test("AI reply sends only original text and instructions, then waits for the editor handoff", async ({
  page,
}, info) => {
  const { dialog, requests, writes } = await read(page)
  await page.getByRole("button", { name: "起草回复", exact: true }).click()
  const instruction = "约明天下午两点，请对方发会议邀请。"
  await dialog.getByRole("textbox", { name: "回复要求" }).fill(instruction)
  expect(requests).toEqual([])
  await dialog.getByRole("button", { name: "生成回复" }).click()
  await expect(dialog.getByRole("region", { name: "回复预览" })).toContainText(reply)
  expect(requests).toEqual([{ body: original, mode: "reply", instruction, english: false }])
  await expect(page.locator(".letter-editor")).toHaveCount(0)
  await page.screenshot({ path: info.outputPath("ai-reply.png"), animations: "disabled" })
  await dialog.getByRole("button", { name: "继续编辑" }).click()
  await expect(page.locator("#to")).toHaveValue("siyuan@example.com")
  await expect(page.locator("#subject")).toHaveValue("Re: 设计评审")
  const editor = page.locator(".letter-editor")
  await expect(editor.locator("p").first()).toHaveText(reply)
  await expect(editor.locator("blockquote")).toContainText("**原样文字**")
  await expect(editor.locator("strong")).toHaveCount(0)
  await expect(page.locator(".attachments")).toHaveCount(0)
  await expect(page.getByRole("dialog")).toHaveCount(0)
  expect(writes).toEqual([])
})

test("empty manual replies offer AI reply, preview and insert above the untouched quote", async ({
  page,
}, info) => {
  const { tools, requests, writes } = await read(page)
  await tools.getByRole("button", { name: "回复", exact: true }).click()
  const editor = page.locator(".letter-editor")
  const quote = editor.locator("blockquote")
  await expect(quote).toContainText("siyuan@example.com")
  const before = await quote.innerHTML()
  const open = page.getByRole("button", { name: "AI 回复" })
  await open.click()
  const dialog = page.getByRole("dialog", { name: "AI 回复" })
  await expect(dialog.getByRole("radio", { name: "回复", exact: true })).toHaveAttribute(
    "aria-checked",
    "true",
  )
  await expect(dialog.locator(".writing-notice")).toContainText("原信正文和回复要求")
  await expect(dialog.locator("summary")).not.toContainText("siyuan@example.com")
  const instruction = "请约明天下午两点。"
  await dialog.getByRole("textbox", { name: "回复要求" }).fill(instruction)
  expect(requests).toEqual([])
  await dialog.getByRole("button", { name: "生成回复" }).click()
  const preview = dialog.getByRole("textbox", { name: "生成结果" })
  await expect(preview).toHaveValue(reply)
  expect(requests).toEqual([{ mode: "reply", body: original, instruction, english: false }])
  await expect(editor).not.toContainText(reply)
  await page.screenshot({ path: info.outputPath("composer-reply.png"), animations: "disabled" })
  await preview.fill("**明天见**")
  await dialog.getByRole("button", { name: "插入回复" }).click()
  await expect(editor.locator("p").first()).toHaveText("**明天见**")
  await expect(page.locator("#to")).toHaveValue("siyuan@example.com")
  await expect(page.locator("#subject")).toHaveValue("Re: 设计评审")
  expect(await quote.innerHTML()).toBe(before)
  await expect(page.getByRole("button", { name: "AI 写作" })).toBeVisible()
  await page.getByRole("button", { name: "撤销", exact: true }).click()
  await expect(open).toBeVisible()
  expect(await quote.innerHTML()).toBe(before)
  expect(writes).toEqual([])
})

test("forwarding a reply keeps original content out of custom writing", async ({ page }) => {
  const { tools, requests, writes } = await read(page, {
    respond: async () => ({ body: "请参阅下文。", error: "" }),
  })
  await tools.getByRole("button", { name: "转发", exact: true }).click()
  await expect(page.locator("#subject")).toHaveValue("Fwd: Re: 设计评审")
  await page.getByRole("button", { name: "AI 写作" }).click()
  const dialog = page.getByRole("dialog", { name: "AI 写作" })
  await expect(dialog.getByRole("radio", { name: "回复" })).toHaveCount(0)
  await dialog.getByRole("textbox", { name: "写作要求" }).fill("写一句转发说明")
  await dialog.getByRole("button", { name: "生成", exact: true }).click()
  await expect(dialog.getByRole("textbox", { name: "生成结果" })).toHaveValue("请参阅下文。")
  expect(requests).toEqual([{ body: "", mode: "custom", instruction: "写一句转发说明", english: false }])
  expect(writes).toEqual([])
})

test("summarizing a scrolled message puts its summary after the headers and before the body", async ({
  page,
}, info) => {
  const text = "陈思远建议明天下午评审新版首页，重点讨论导航交互和移动端布局。请确认方便的时间。"
  const body = [
    "你好，",
    "新版首页的设计我看过了，整体方向很好。明天下午方便一起过一遍导航交互和移动端布局吗？",
    "导航里最常用的入口建议保留在第一层。移动端可以优先展示最近访问的项目，再列出全部分类。",
    "请告诉我你方便的时间，我会发会议邀请。下面附上各页的详细评审记录。",
    ...Array.from({ length: 24 }, (_, i) => `第 ${i + 1} 页 · 请核对窄屏下的标题换行和按钮间距。`),
  ].join("\n\n")
  const { open, dialog, requests, writes } = await read(page, {
    body,
    respond: async () => ({ body: text, error: "" }),
  })
  const scroll = page.locator(".reader-scroll")
  const card = scroll.getByRole("region", { name: "AI 摘要" })
  const heading = scroll.locator(".reading-head")
  await expect(heading).toContainText("设计评审")
  await scroll.evaluate((el) => el.scrollTo(0, el.scrollHeight))
  await expect(heading).not.toBeInViewport()
  await open.click()
  await dialog.getByRole("radio", { name: "摘要" }).click()
  await dialog.getByRole("button", { name: "生成摘要" }).click()
  await expect(dialog).toBeHidden()
  await expect(card).toContainText(text)
  await expect(card).toBeInViewport({ ratio: 1 })
  await expect(scroll.locator(".reading > hr + .reader-summary + article")).toHaveCount(1)
  const divider = (await scroll.locator(".reading > hr").boundingBox())!
  const box = (await card.boundingBox())!
  expect(box.y).toBeGreaterThan(divider.y + divider.height)
  expect(box.y + box.height).toBeLessThanOrEqual((await scroll.getByRole("article").boundingBox())!.y)
  await expect(scroll.getByRole("article")).not.toContainText(text)
  await page.screenshot({ path: info.outputPath("ai-summary.png"), animations: "disabled" })

  await card.getByRole("button", { name: "收起摘要" }).click()
  await expect(card.getByText(text)).toBeHidden()
  await card.getByRole("button", { name: "展开摘要" }).click()
  await expect(card.getByText(text)).toBeVisible()
  const popup = page.waitForEvent("popup")
  await page.getByRole("button", { name: "独立窗口" }).click()
  const separate = await popup
  await expect(separate.locator("h2")).toContainText("设计评审")
  await expect(separate.locator("h2 + p + details[open] p")).toHaveText(text)
  await expect(separate.locator("details + div")).toContainText("你好")
  await separate.close()
  await page.getByRole("button", { name: "下一封" }).click()
  await expect(heading).toContainText("周五的产品评审会")
  await expect(card).toHaveCount(0)
  await page.getByRole("button", { name: "上一封" }).click()
  await expect(heading).toContainText("设计评审")
  await expect(card).toContainText(text)
  expect(requests).toEqual([{ mode: "summarize", body, english: false, instruction: "" }])
  expect(writes).toEqual([])
})

test("cancelled summaries cannot replace a newer result or dismiss a reopened assistant", async ({
  page,
}) => {
  let release!: () => void
  const pending = new Promise<void>((resolve) => {
    release = resolve
  })
  let attempt = 0
  const { open, dialog, requests } = await read(page, {
    respond: async () => {
      if (++attempt === 1) {
        await pending
        return { body: "已取消的旧摘要", error: "" }
      }
      return { body: "最新摘要", error: "" }
    },
  })
  for (let i = 0; i < 2; i++) {
    await open.click()
    await dialog.getByRole("radio", { name: "摘要" }).click()
    await dialog.getByRole("button", { name: "生成摘要" }).click()
    await expect.poll(() => requests.length).toBe(i + 1)
    if (i === 0) await dialog.getByRole("button", { name: "取消" }).click()
    await expect(dialog).toBeHidden()
  }
  const card = page.getByRole("region", { name: "AI 摘要" })
  await expect(card).toContainText("最新摘要")
  await open.click()
  const completed = page.waitForResponse(
    (response) =>
      response.url().endsWith("/omniweb/v1/call") &&
      response.request().postDataJSON()?.method === "mail.writing",
  )
  release()
  await (await completed).finished()
  await dialog.getByRole("radio", { name: "摘要" }).click()
  await expect(dialog.getByRole("region", { name: "摘要" })).toContainText("最新摘要")
  await dialog.getByRole("button", { name: "关闭" }).click()
  await expect(card).toContainText("最新摘要")
})

test("a failed regeneration preserves the last summary and a retry replaces it", async ({ page }) => {
  const first = "明天下午评审新版首页。"
  const revised = "请确认明天下午的评审时间。"
  const results = [
    { body: first, error: "" },
    { body: "", error: "模型暂时不可用" },
    { body: revised, error: "" },
  ]
  const { open, dialog, requests, writes } = await read(page, { respond: async () => results.shift()! })
  const card = page.locator(".reader-scroll").getByRole("region", { name: "AI 摘要" })
  for (const [index, button] of ["生成摘要", "重新生成", "重新生成"].entries()) {
    await open.click()
    await dialog.getByRole("radio", { name: "摘要" }).click()
    await dialog.getByRole("button", { name: button }).click()
    if (index === 1) {
      await expect(dialog.getByRole("alert")).toContainText("模型暂时不可用")
      await dialog.getByRole("button", { name: "关闭" }).click()
    }
    await expect(dialog).toBeHidden()
    await expect(card).toHaveCount(1)
    await expect(card).toContainText(index === 2 ? revised : first)
  }
  await expect(card).not.toContainText(first)
  expect(requests).toEqual(
    Array(3).fill({ mode: "summarize", body: original, english: false, instruction: "" }),
  )
  expect(writes).toEqual([])
})

test.describe("English reader tools", () => {
  test.use({ locale: "en-US" })
  test("AI reply needs no instructions and cancel keeps the empty reply", async ({ page }) => {
    const { tools, requests, writes } = await read(page)
    await tools.getByRole("button", { name: "Reply", exact: true }).click()
    await page.getByRole("button", { name: "AI reply" }).click()
    const dialog = page.getByRole("dialog", { name: "AI reply" })
    await expect(dialog.locator(".writing-notice")).toContainText("original message text")
    await dialog.getByRole("button", { name: "Draft reply", exact: true }).click()
    await expect(dialog.getByRole("textbox", { name: "Suggested text" })).toHaveValue(reply)
    expect(requests).toEqual([{ mode: "reply", body: original, instruction: "", english: true }])
    await dialog.getByRole("button", { name: "Cancel" }).click()
    await expect(page.locator(".letter-editor")).not.toContainText(reply)
    expect(writes).toEqual([])
  })
  test("summaries and actions are copyable and never reuse private reply notes", async ({ page }, info) => {
    const { open, dialog, requests, writes } = await read(page)
    await page.setViewportSize({ width: 360, height: 740 })
    await expect(open).toBeInViewport()
    await open.click()
    await dialog.getByRole("textbox", { name: "Reply instructions" }).fill("Private notes")
    await dialog.getByRole("radio", { name: "Action items" }).click()
    await dialog.getByRole("button", { name: "Find action items" }).click()
    await expect(dialog.getByRole("region", { name: "Action items" })).toContainText(actions)
    await dialog.getByRole("button", { name: "Copy", exact: true }).click()
    await expect(dialog.getByRole("button", { name: "Copied" })).toBeVisible()
    expect(await page.evaluate(() => sessionStorage.getItem("readerCopy"))).toBe(actions)
    await expect(dialog.getByRole("button", { name: "Regenerate" })).toBeInViewport()
    expect(await dialog.locator(".ce-modal-body").evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(
      true,
    )
    await page.screenshot({ path: info.outputPath("ai-actions-mobile.png"), animations: "disabled" })
    await dialog.getByRole("radio", { name: "Summary" }).click()
    await dialog.getByRole("button", { name: "Summarize" }).click()
    await expect(dialog).toBeHidden()
    const card = page.locator(".reader-scroll").getByRole("region", { name: "AI summary" })
    await expect(page.locator(".reading > hr + .reader-summary + article")).toHaveCount(1)
    await expect(card).toContainText(summary)
    await expect(card).toBeInViewport({ ratio: 1 })
    expect(await card.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
    await page.screenshot({ path: info.outputPath("ai-summary-mobile.png"), animations: "disabled" })
    await card.getByRole("button", { name: "Copy", exact: true }).click()
    await expect(card.getByRole("button", { name: "Copied" })).toBeVisible()
    expect(await page.evaluate(() => sessionStorage.getItem("readerCopy"))).toBe(summary)
    expect(requests).toEqual([
      { mode: "actions", body: original, english: true, instruction: "" },
      { mode: "summarize", body: original, english: true, instruction: "" },
    ])
    expect(writes).toEqual([])
  })
})

test("polishing an AI reply leaves the original and address line on device", async ({ page }) => {
  const polished = "明天两点可以，麻烦发一份会议邀请。"
  const { open, dialog, requests } = await read(page, {
    respond: async (req) => ({ body: req.mode === "reply" ? reply : polished, error: "" }),
  })
  await open.click()
  await dialog.getByRole("button", { name: "生成回复" }).click()
  await dialog.getByRole("button", { name: "继续编辑" }).click()
  const editor = page.locator(".letter-editor")
  const quote = editor.locator("blockquote")
  await expect(quote).toContainText("siyuan@example.com")
  const before = await quote.innerHTML()
  await page.getByRole("button", { name: "AI 写作" }).click()
  const writing = page.getByRole("dialog", { name: "AI 写作" })
  await expect(writing.locator("summary")).toContainText("不含原信")
  await writing.getByRole("button", { name: "生成", exact: true }).click()
  await writing.getByRole("button", { name: "替换正文" }).click()
  expect(requests[1]).toEqual({ mode: "polish", body: reply, instruction: "", english: false })
  await expect(editor.locator("p").first()).toHaveText(polished)
  expect(await quote.innerHTML()).toEqual(before)
  await page.getByRole("button", { name: "撤销", exact: true }).click()
  await expect(editor.locator("p").first()).toHaveText(reply)
  expect(await quote.innerHTML()).toEqual(before)
})

test("configured translation takes priority over a built-in example", async ({ page }) => {
  const { tools, requests } = await read(page)
  await tools.getByRole("button", { name: "翻译邮件" }).click()
  expect(requests).toHaveLength(0)
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("radio", { name: "English" }).click()
  await dialog.getByRole("button", { name: "翻译", exact: true }).click()
  await expect(page.locator(".translated")).toContainText("Translated by the configured model.")
  expect(requests).toEqual([{ body: original, mode: "translateText", english: false, instruction: "en" }])
})

test("offline reading keeps example translation and links to the model settings", async ({ page }) => {
  const { tools, open, requests, dialog } = await read(page, { offline: true })
  await tools.getByRole("button", { name: "翻译邮件" }).click()
  await page.getByRole("dialog").getByRole("button", { name: "翻译", exact: true }).click()
  await expect(page.locator(".translated")).toContainText("homepage")
  await open.click()
  await dialog.getByRole("button", { name: "设置写作模型" }).click()
  await expect(
    page.getByRole("dialog", { name: "设置", exact: true }).getByRole("radio", { name: "写作模型" }),
  ).toHaveAttribute("aria-checked", "true")
  expect(requests).toEqual([])
})

test("busy state prevents duplicate requests and model errors allow retry", async ({ page }) => {
  let finish!: () => void
  const gate = new Promise<void>((resolve) => {
    finish = resolve
  })
  let first = true
  const { open, dialog, requests } = await read(page, {
    respond: async () => {
      if (!first) return { body: reply, error: "" }
      first = false
      await gate
      return { body: "", error: "模型暂时不可用" }
    },
  })
  await open.click()
  await dialog.getByRole("button", { name: "生成回复" }).click()
  await expect(dialog.getByRole("radio", { name: "摘要" })).toBeDisabled()
  await expect(dialog.getByRole("textbox", { name: "回复要求" })).toBeDisabled()
  finish()
  await expect(dialog.getByRole("alert")).toContainText("模型暂时不可用")
  await dialog.getByRole("button", { name: "生成回复" }).click()
  await expect(dialog.getByRole("region", { name: "回复预览" })).toContainText(reply)
  expect(requests).toHaveLength(2)
})

test("oversized body is blocked before any RPC to the model", async ({ page }) => {
  const { open, dialog, requests } = await read(page, { body: "长".repeat(18000) })
  await open.click()
  await dialog.getByRole("button", { name: "生成回复" }).click()
  await expect(dialog.getByRole("alert")).toContainText("内容过长")
  expect(requests).toEqual([])
})
