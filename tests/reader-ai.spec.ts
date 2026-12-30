import { expect, test, type Page } from "@playwright/test"
import type { Services } from "../src/services.gen"
import { fulfillStream, pauseWriting, rpcPattern } from "./omni-stream"

type Request = Services["mail.writing"]["input"]
type Source = NonNullable<Services["mail.summarySources"]["output"]["messages"]>[number]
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
    dark?: boolean
    richBody?: string
    earlier?: Source[]
    failFirstSave?: boolean
    respond?: (input: Request) => Promise<Services["mail.writing"]["output"]>
  } = {},
) {
  const requests: Request[] = []
  const peeks: Services["mail.read"]["input"][] = []
  const saves: Services["mail.saveSummary"]["input"][] = []
  let saved: Services["mail.saveSummary"]["input"]["summary"]
  const writes: string[] = []
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText: async (text: string) => sessionStorage.setItem("readerCopy", text) },
    })
  })
  await page.route(rpcPattern, async (route) => {
    const { method, id, params } = route.request().postDataJSON()
    // The demo inbox is shared by tests. Keep the simulated message and its
    // summary together so synthetic citations don't leak into other readers.
    if (method === "mail.saveSummary") {
      saves.push(params)
      const error = options.failFirstSave && saves.length === 1 ? "磁盘空间不足" : ""
      if (!error) saved = params.summary
      return route.fulfill({ json: { v: 1, id, result: { error } } })
    }
    if (method === "mail.summarySources") {
      expect(params).toEqual({ email: "lin@example.com", folder: "inbox", id: "in-0" })
      return route.fulfill({ json: { v: 1, id, result: { messages: options.earlier, error: "" } } })
    }
    if (method === "mail.read" && params.peek && options.earlier) {
      peeks.push(params)
      const message = options.earlier.find((m) => m.id === params.id)
      return route.fulfill({
        json: {
          v: 1,
          id,
          result: { messages: message ? [{ ...message, to: params.email, unread: true }] : [], error: "" },
        },
      })
    }
    if (method === "app.state" || method === "mail.read") {
      const response = await route.fetch()
      const json = await response.json()
      if (method === "app.state") {
        expect(json.result.accounts.every((a: { local: boolean }) => a.local)).toBe(true)
        json.result.prefs.email = "lin@example.com"
        json.result.prefs.language = "system"
        if (options.dark) json.result.prefs.dark = true
        json.result.model = options.offline
          ? { url: "", name: "", key: false }
          : { url: "https://example.invalid/v1", name: "Preview model", key: false }
      } else if (!options.offline && params.id === "in-0") {
        Object.assign(json.result.messages[0], {
          body: options.body ?? original,
          aiSummary: saved,
          richBody: options.richBody,
          parentIds: options.earlier?.map((m) => m.headerId),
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
    return fulfillStream(route, result)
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
  return { tools, open, dialog, requests, writes, peeks, saves }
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

test("streaming summaries stay unlinked and unsaved until the final response", async ({ page }, info) => {
  const { open, dialog, saves, writes } = await read(page)
  const release = await pauseWriting(
    page,
    "summarize",
    ['{"summ', 'ary":"明天下午讨论首页。","citations":[{"quote":"private'],
    {
      body: "明天下午讨论新版首页。",
      citations: [{ phrase: "明天下午", quote: "明天下午", source: 0 }],
      error: "",
    },
  )
  await open.click()
  await dialog.getByRole("radio", { name: "摘要" }).click()
  await dialog.getByRole("button", { name: "生成摘要" }).click()
  const preview = dialog.getByRole("region", { name: "摘要" })
  await expect(preview).toContainText("明天下午讨论首页。")
  await expect(preview).not.toContainText(/summary|citations|private/)
  await expect(preview.getByRole("button")).toHaveCount(0)
  expect(saves).toHaveLength(0)
  await page.screenshot({ path: info.outputPath("stream-summary.png"), animations: "disabled" })
  await release()
  const card = page.getByRole("region", { name: "AI 摘要" })
  await expect(card.getByRole("button", { name: "明天下午" })).toBeVisible()
  expect(saves.map((s) => s.summary?.text)).toEqual(["明天下午讨论新版首页。"])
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
  const { open, dialog, requests, saves } = await read(page, {
    respond: async () => {
      if (++attempt === 1) {
        await pending
        return { body: "已取消的旧摘要", error: "" }
      }
      return { body: "最新摘要", error: "" }
    },
  })
  const canceled = page.waitForEvent(
    "requestfailed",
    (request) =>
      request.url().endsWith("/omniweb/v1/stream") && request.postDataJSON()?.method === "mail.writing",
  )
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
  release()
  await canceled
  await dialog.getByRole("radio", { name: "摘要" }).click()
  await expect(dialog.getByRole("region", { name: "摘要" })).toContainText("最新摘要")
  await dialog.getByRole("button", { name: "关闭" }).click()
  await expect(card).toContainText("最新摘要")
  expect(saves.map((s) => s.summary?.text)).toEqual(["最新摘要"])
})

test("摘要保存失败后可直接重试，重开阅读器无需再次生成", async ({ page }) => {
  const { open, dialog, requests, saves } = await read(page, { failFirstSave: true })
  await open.click()
  await dialog.getByRole("radio", { name: "摘要" }).click()
  await dialog.getByRole("button", { name: "生成摘要" }).click()
  await expect(dialog.getByRole("alert")).toContainText("磁盘空间不足")
  await expect(dialog.getByRole("region", { name: "摘要" })).toContainText(summary)
  await expect(page.locator(".reader-summary")).toHaveCount(0)
  await dialog.getByRole("button", { name: "重试保存" }).click()
  await expect(dialog).toBeHidden()
  await expect(page.locator(".reader-summary")).toContainText(summary)
  expect(saves).toHaveLength(2)
  expect(saves[0]).toEqual({
    email: "lin@example.com",
    folder: "inbox",
    id: "in-0",
    date: expect.any(String),
    summary: { text: summary, count: 1, links: [] },
  })
  expect(saves[1]).toEqual(saves[0])
  await page.reload()
  await page
    .getByRole("navigation")
    .getByRole("button", { name: /^收件箱/ })
    .click()
  await page.locator(".mail-row").filter({ hasText: "新版首页设计反馈" }).click()
  await expect(page.locator(".reader-summary")).toContainText(summary)
  expect(requests).toHaveLength(1)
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

test("canceling a translation discards the streamed text and leaves the next message alone", async ({
  page,
}) => {
  const { tools } = await read(page)
  const release = await pauseWriting(page, "translateText", ["Let's ", "review"], {
    body: "Translation of the previous message",
    error: "",
  })
  await tools.getByRole("button", { name: "翻译邮件" }).click()
  const dialog = page.getByRole("dialog", { name: "翻译邮件" })
  await dialog.getByRole("button", { name: "翻译", exact: true }).click()
  await expect(dialog.getByRole("region", { name: "译文预览" })).toContainText("Let's review")
  await expect(page.locator(".translated")).toHaveCount(0)
  await dialog.getByRole("button", { name: "取消" }).click()
  await page.getByRole("button", { name: "下一封" }).click()
  await expect(page.getByRole("heading", { name: "周五的产品评审会" })).toBeVisible()
  await release()
  await tools.getByRole("button", { name: "翻译邮件" }).click()
  await expect(dialog).toBeVisible()
  await expect(dialog.getByRole("region", { name: "译文预览" })).toHaveCount(0)
  await expect(page.locator(".translated")).toHaveCount(0)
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

const change = {
  id: "reschedule",
  folder: "inbox",
  date: "2026-12-14T16:45:00Z",
  headerId: "change",
  from: "alex@example.com",
  subject: "Re: Design review",
  body: "Hi team,\n\nI moved the meeting from Tuesday to Thursday at 4.\n\nThe room is unchanged.\n\nAlex",
}
const moved = "I moved the meeting from Tuesday to Thursday at 4."

test.describe("Source-linked summary", () => {
  test.use({ locale: "en-US" })
  test("Thursday at 4 opens the message that changed the meeting", async ({ page }, info) => {
    const body = "Thanks, Thursday at 4 works for me!"
    const earlier = [
      change,
      {
        ...change,
        id: "invite",
        headerId: "first",
        subject: "Design review",
        date: "2026-12-13T12:30:00Z",
        body: "Please join our design review on Tuesday.",
      },
    ]
    const text = "The review moved from Tuesday to Thursday at 4. The new time works for the recipient."
    const { open, dialog, requests, peeks, writes } = await read(page, {
      earlier,
      body,
      respond: async () => ({
        body: text,
        error: "",
        citations: [
          { source: 1, phrase: "Thursday at 4", quote: moved },
          { source: 2, phrase: "Tuesday", quote: earlier[1].body },
          { source: 0, phrase: "works", quote: body },
        ],
      }),
    })
    await open.click()
    await dialog.getByRole("radio", { name: "Summary" }).click()
    const boxes = dialog.getByRole("checkbox")
    await expect(boxes).toHaveCount(2)
    await expect(boxes.first()).not.toBeChecked()
    await boxes.last().click()
    await boxes.first().click()
    await expect(dialog.locator(".reader-ai-note")).toContainText("3 messages")
    await page.screenshot({ path: info.outputPath("sources.png"), animations: "disabled" })
    await dialog.getByRole("button", { name: "Summarize" }).click()
    const card = page.getByRole("region", { name: "AI summary" })
    const link = card.getByRole("button", { name: "Thursday at 4" })
    await expect(link).toBeVisible()
    await expect(card.locator("p")).toHaveText(text)
    expect(requests).toEqual([
      { body, mode: "summarize", instruction: "", english: true, earlier: earlier.map((m) => m.body) },
    ])
    await card.getByRole("button", { name: "Copy" }).click()
    await expect.poll(() => page.evaluate(() => sessionStorage.getItem("readerCopy"))).toBe(text)
    await page.screenshot({ path: info.outputPath("summary.png"), animations: "disabled" })
    await link.press("Enter")
    const source = page.getByRole("dialog", { name: "Source email" })
    await expect(source.getByRole("heading", { name: change.subject })).toBeVisible()
    await expect(source.getByRole("article")).toContainText("The room is unchanged.")
    await expect(source.locator("mark.reader-highlight")).toHaveText(moved)
    await expect(source.locator("mark.reader-highlight")).toBeInViewport()
    expect(peeks).toEqual([
      {
        email: "lin@example.com",
        folder: change.folder,
        id: change.id,
        cached: true,
        peek: true,
        bodyFirst: true,
      },
    ])
    await page.screenshot({ path: info.outputPath("source.png"), animations: "disabled" })
    await source.getByRole("button", { name: "Back to summary" }).click()
    await expect(link).toBeFocused()
    await expect(page.getByRole("article")).toHaveText(body)
    await card.getByRole("button", { name: "Tuesday" }).click()
    await expect(source.locator("mark.reader-highlight")).toHaveText(earlier[1].body)
    await page.keyboard.press("Escape")
    await expect(source).toBeHidden()
    await page.getByRole("button", { name: "Next message" }).click()
    await expect(card).toHaveCount(0)
    await page.getByRole("button", { name: "Previous message" }).click()
    await expect(link).toBeVisible()
    // A moved or replaced source must not silently fall back to another message.
    earlier[0] = { ...change, headerId: "replacement" }
    await link.click()
    await expect(source.getByRole("alert")).toContainText("no longer available")
    await expect(source.getByRole("article")).toHaveCount(0)
    expect(writes).toEqual([])
  })
})

test("引用跨越排版与链接，定位后可返回摘要，复制与回复不含引用信息", async ({ page }, info) => {
  const quote = "I moved the meeting from Tuesday to Thursday at 4."
  const paragraphs = Array.from({ length: 36 }, (_, i) => "Review notes for item " + i + ".")
  const body = [...paragraphs, quote, "Please bring a laptop."].join("\n\n")
  const richBody =
    paragraphs.map((p) => `<p>${p}</p>`).join("") +
    '<p>I moved the meeting from <b>Tuesday</b> to <a href="https://example.com/review">Thursday</a> at 4.</p><p>Please bring a laptop.</p>'
  const text = "会议从周二改到周四下午四点。请带电脑。"
  const { open, dialog, requests, tools } = await read(page, {
    body,
    richBody,
    respond: async () => ({
      body: text,
      error: "",
      citations: [
        { source: 0, phrase: "周四下午四点", quote },
        { source: 0, phrase: "请带电脑", quote: "Please bring a laptop." },
        { source: 0, phrase: "周二", quote: "This is missing." },
        { source: 5, phrase: "会议", quote },
      ],
    }),
  })
  await open.click()
  await dialog.getByRole("radio", { name: "摘要" }).click()
  await dialog.getByRole("button", { name: "生成摘要" }).click()
  const card = page.locator(".reader-summary")
  await expect(card.locator(".summary-link")).toHaveCount(2)
  const article = page.getByRole("article")
  const marks = article.locator("mark.reader-highlight")
  await card.getByRole("button", { name: "周四下午四点" }).click()
  await expect(marks.first()).toBeInViewport()
  await expect(marks.first()).toBeFocused()
  await expect(card).not.toBeInViewport()
  expect((await marks.allTextContents()).join("")).toBe(quote)
  await expect(article.getByRole("link", { name: "Thursday" })).toHaveAttribute(
    "href",
    "https://example.com/review",
  )
  await page.screenshot({ path: info.outputPath("rich-source.png"), animations: "disabled" })
  await page.getByRole("button", { name: "返回摘要" }).click()
  await expect(marks).toHaveCount(0)
  await expect(card).toBeInViewport()
  await open.click()
  await dialog.getByRole("radio", { name: "摘要" }).click()
  await dialog.getByRole("button", { name: "请带电脑" }).click()
  await expect(dialog).toBeHidden()
  await expect(marks).toHaveText("Please bring a laptop.")
  await expect(marks).toBeInViewport()
  await tools.getByRole("button", { name: "回复", exact: true }).click()
  const editor = page.locator(".letter-editor")
  await expect(editor).toContainText(quote)
  await expect(editor).not.toContainText(text)
  await expect(editor.locator("mark.reader-highlight")).toHaveCount(0)
  expect(requests).toEqual([{ body, mode: "summarize", instruction: "", english: false }])
})

test("只总结当前邮件时，本地引用可打开原信，排版缺失会回退到纯文本", async ({ page }, info) => {
  const quote = "请于周五前提交反馈。"
  const body = quote + "\n\n> " + moved
  const { open, dialog, requests, peeks } = await read(page, {
    body,
    dark: true,
    earlier: [{ ...change, body: "Earlier notes about the design.\n\n".repeat(35) + change.body }],
    richBody: "<p>另一个排版版本</p>",
    respond: async () => ({
      body: "会议改至周四四点，周五前提交反馈。",
      error: "",
      citations: [
        { source: 0, phrase: "周四四点", quote: "> " + moved },
        { source: 0, phrase: "周五前", quote },
      ],
    }),
  })
  await page.setViewportSize({ width: 360, height: 740 })
  await open.click()
  await dialog.getByRole("radio", { name: "摘要" }).click()
  await expect(dialog.getByRole("checkbox")).not.toBeChecked()
  await dialog.getByRole("button", { name: "生成摘要" }).click()
  const card = page.locator(".reader-summary")
  await card.getByRole("button", { name: "周四四点" }).click()
  const source = page.getByRole("dialog", { name: "来源邮件" })
  await expect(source.locator("mark.reader-highlight")).toHaveText(moved)
  await expect(source.locator("mark.reader-highlight")).toBeInViewport()
  await expect(source.getByRole("button", { name: "返回摘要" })).toBeInViewport()
  expect(await source.getByRole("article").evaluate((el) => el.scrollTop)).toBeGreaterThan(0)
  await page.screenshot({ path: info.outputPath("mobile-source.png"), animations: "disabled" })
  await page.keyboard.press("Escape")
  await card.getByRole("button", { name: "周五前" }).click()
  await expect(page.locator("article mark.reader-highlight")).toHaveText(quote)
  await expect(page.getByRole("button", { name: "查看排版" })).toBeVisible()
  await expect(card).toBeInViewport()
  await page.screenshot({ path: info.outputPath("mobile-summary.png"), animations: "disabled" })
  expect(requests).toEqual([{ body, mode: "summarize", instruction: "", english: false }])
  expect(peeks).toHaveLength(1)
})
