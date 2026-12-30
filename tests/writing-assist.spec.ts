import { expect, test, type Page } from "@playwright/test"
import type { Services } from "../src/services.gen"
import { fulfillStream, pauseWriting, rpcPattern } from "./omni-stream"

type Request = Services["mail.writing"]["input"]

// The real editor and application state are used. No model is configured on
// disk and no text leaves the browser for a model or mail provider.
async function compose(page: Page, configured = true) {
  const requests: Request[] = []
  await page.route(rpcPattern, async (route) => {
    const { method, params } = route.request().postDataJSON()
    if (method === "app.state") {
      const response = await route.fetch()
      const data = await response.json()
      data.result.model = configured
        ? { name: "Preview model", url: "https://example.invalid/v1", key: false }
        : { name: "", url: "", key: false }
      data.result.prefs.language = "system"
      return route.fulfill({ response, json: data })
    }
    if (method !== "mail.writing") return route.continue()
    requests.push(params)
    const body = params.body.includes("local-image-") ? params.body : "**Ready**"
    await fulfillStream(route, { body, error: "" })
  })
  await page.goto("/")
  await page.getByRole("radio", { name: /^(新邮件|New mail)$/ }).click()
  const manual = page.getByRole("region", { name: /^(新邮件|New mail)$/ })
  const body = manual.getByRole("textbox", { name: /^(正文|Message body)$/ })
  const open = manual.getByRole("button", { name: /^(AI 写作|AI writing)$/ })
  const dialog = page.getByRole("dialog", { name: /^(AI 写作|AI writing)$/ })
  await expect(body).toBeVisible()
  return { body, dialog, open, manual, requests }
}

test("AI writing opens model settings without changing the unsaved message", async ({ page }) => {
  const { body, dialog, open, requests } = await compose(page, false)
  await body.click()
  await page.keyboard.insertText("还未完成")
  await open.click()
  await dialog.getByRole("button", { name: "设置写作模型" }).click()
  const settings = page.getByRole("dialog", { name: "设置", exact: true })
  await expect(settings.getByRole("radio", { name: "写作模型" })).toHaveAttribute("aria-checked", "true")
  await settings.getByRole("button", { name: "关闭", exact: true }).click()
  await expect(body).toHaveText("还未完成")
  expect(requests).toEqual([])
})

test("streamed text is inert and errors restore the last editable result", async ({ page }, info) => {
  const { body, dialog, open } = await compose(page)
  const external: string[] = []
  await page.route("https://tracker.example.invalid/**", (route) => {
    external.push(route.request().url())
    return route.abort()
  })
  await body.click()
  await page.keyboard.insertText("Original draft")
  await open.click()
  const image = '<img src="https://tracker.example.invalid/pixel">'
  const release = await pauseWriting(page, "polish", ["Draft ", image], { body: "**Final**", error: "" })
  await dialog.getByRole("button", { name: "生成", exact: true }).click()
  const preview = dialog.getByRole("region", { name: "生成预览" })
  const editable = dialog.getByRole("textbox", { name: "生成结果" })
  const apply = dialog.getByRole("button", { name: "替换正文" })
  await expect(preview).toContainText("Draft " + image)
  await expect(preview.locator("img")).toHaveCount(0)
  await expect(editable).toHaveCount(0)
  await expect(apply).toHaveCount(0)
  await expect(body).toHaveText("Original draft")
  await page.screenshot({ path: info.outputPath("stream-writing.png"), animations: "disabled" })
  await release()
  await expect(editable).toHaveValue("**Final**")
  await editable.fill("My edits")
  const fail = await pauseWriting(page, "polish", ["Incomplete"], { body: "", error: "模型暂时不可用" })
  await dialog.getByRole("button", { name: "继续生成" }).click()
  await expect(preview).toContainText("Incomplete")
  await expect(apply).toBeDisabled()
  await fail()
  await expect(dialog.getByRole("alert")).toContainText("模型暂时不可用")
  await expect(editable).toHaveValue("My edits")
  await expect(body).toHaveText("Original draft")
  await apply.click()
  await expect(body).toHaveText("My edits")
  expect(external).toEqual([])
})

test("only the selection goes to the model, with an editable preview and single undo", async ({
  page,
}, info) => {
  const { manual, body, dialog, open, requests } = await compose(page)
  await manual.getByLabel("主题", { exact: true }).fill("Private")
  await body.click()
  await page.keyboard.insertText("Keep this text. Draft")
  for (let i = 0; i < 5; i++) await page.keyboard.press("Shift+ArrowLeft")
  await open.click()
  await expect(dialog.locator("summary")).toContainText("选中内容")
  await dialog.getByRole("radio", { name: "精简" }).click()
  await dialog.getByRole("textbox", { name: "写作要求" }).fill("保留时间")
  expect(requests).toEqual([])
  await dialog.getByRole("button", { name: "生成", exact: true }).click()
  const preview = dialog.getByRole("textbox", { name: "生成结果" })
  await expect(preview).toHaveValue("**Ready**")
  expect(requests).toEqual([{ body: "Draft", instruction: "保留时间", mode: "shorten", english: false }])
  await expect(body).toHaveText("Keep this text. Draft")
  await preview.fill("**Edited**")
  await page.screenshot({ path: info.outputPath("writing-selection.png") })
  await dialog.getByRole("button", { name: "替换选区" }).click()
  await expect(body).toHaveText("Keep this text. Edited")
  await expect(body.locator("strong")).toHaveText("Edited")
  await manual.getByRole("button", { name: "撤销", exact: true }).click()
  await expect(body).toHaveText("Keep this text. Draft")
})

test("whole-body translation keeps local images out of the request and restores them on apply", async ({
  page,
}) => {
  const { body, manual, dialog, open, requests } = await compose(page)
  const pixel =
    "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII="
  await body.click()
  await body.evaluate((element, image) => {
    const clipboardData = new DataTransfer()
    clipboardData.setData("text/plain", "**请确认**\n\n![private.png](" + image + ")")
    element.dispatchEvent(new ClipboardEvent("paste", { clipboardData, bubbles: true, cancelable: true }))
  }, pixel)
  await expect(body.locator("img")).toHaveAttribute("src", pixel)
  await expect(body.locator("img")).toHaveAttribute("alt", "private.png")
  // Place the caret in the text instead of selecting the trailing image node.
  await body.locator("strong").click()
  await open.click()
  await dialog.getByRole("radio", { name: "翻译" }).click()
  await dialog.getByRole("button", { name: "生成", exact: true }).click()
  const preview = dialog.getByRole("textbox", { name: "生成结果" })
  await expect(preview).toHaveValue(/local-image-1/)
  expect(requests[0].mode).toBe("translate")
  expect(requests[0].body).toContain("**请确认**")
  expect(JSON.stringify(requests)).not.toMatch(/data:|base64|private|iVBOR/)
  await preview.fill("Confirmed")
  await dialog.getByRole("button", { name: "替换正文" }).click()
  await expect(dialog.getByRole("alert")).toContainText("图片标记")
  await preview.fill("**Confirmed**\n\n![](local-image-1)")
  await dialog.getByRole("button", { name: "替换正文" }).click()
  await expect(body.locator("strong")).toHaveText("Confirmed")
  await expect(body.locator("img")).toHaveAttribute("src", pixel)
  await expect(body.locator("img")).toHaveAttribute("alt", "private.png")
  await manual.getByRole("button", { name: "撤销", exact: true }).click()
  await expect(body.locator("strong")).toHaveText("请确认")
  await expect(body.locator("img")).toHaveAttribute("src", pixel)
})

test("inline data and oversized instructions cannot reach the model", async ({ page }) => {
  const { body, dialog, open, requests } = await compose(page)
  await body.click()
  await page.keyboard.insertText("原文")
  await open.click()
  const instructions = dialog.getByRole("textbox", { name: "写作要求" })
  const generate = dialog.getByRole("button", { name: "生成", exact: true })
  await instructions.fill("data%3Aimage/png;base64,ZmFrZQ==")
  await generate.click()
  await expect(dialog.getByRole("alert")).toContainText("内嵌数据")
  await instructions.fill("长".repeat(18000))
  await generate.click()
  await expect(dialog.getByRole("alert")).toContainText("内容过长")
  await dialog.getByRole("button", { name: "取消" }).click()
  await expect(body).toHaveText("原文")
  expect(requests).toEqual([])
})

test("reopened reply drafts use the saved quote and prioritize an explicit selection", async ({ page }) => {
  const { body, manual, open, requests } = await compose(page)
  const original = "Could we meet on Thursday?"
  const subject = "回复：设计安排"
  const saved = {
    id: "reopened-draft",
    folder: "drafts",
    from: "lin@example.com",
    to: "guest@example.invalid",
    subject,
    preview: "Draft",
    date: new Date(0).toISOString(),
    body: "> " + original,
    markdown: "\n\n> " + original,
  }
  await page.route("**/omniweb/v1/call", async (route) => {
    const { method, id } = route.request().postDataJSON()
    if (method !== "mail.list" && method !== "mail.read") return route.fallback()
    return route.fulfill({ json: { v: 1, id, result: { messages: [saved], error: "" } } })
  })
  await page
    .getByRole("navigation", { name: "邮箱文件夹" })
    .getByRole("button", { name: /^草稿箱/ })
    .click()
  await page.locator(".mail-row").filter({ hasText: subject }).click()
  await page.getByRole("button", { name: "编辑草稿" }).click()
  await manual.getByRole("button", { name: "AI 回复" }).click()
  const replyDialog = page.getByRole("dialog", { name: "AI 回复" })
  await replyDialog.getByRole("button", { name: "生成回复" }).click()
  await expect(replyDialog.getByRole("textbox", { name: "生成结果" })).toHaveValue("**Ready**")
  expect(requests).toEqual([{ mode: "reply", body: original, instruction: "", english: false }])
  await replyDialog.getByRole("button", { name: "取消" }).click()
  await body.locator("p").first().click()
  await page.keyboard.insertText("Hello draft")
  for (let i = 0; i < 5; i++) await page.keyboard.press("Shift+ArrowLeft")
  await open.click()
  const writing = page.getByRole("dialog", { name: "AI 写作" })
  await writing.getByRole("button", { name: "生成", exact: true }).click()
  await expect(writing.getByRole("textbox", { name: "生成结果" })).toHaveValue("**Ready**")
  expect(requests[1]).toEqual({ mode: "polish", body: "draft", instruction: "", english: false })
})

test.describe("English AI writing", () => {
  test.use({ locale: "en-US", viewport: { width: 360, height: 800 } })
  test("draft from scratch and cancel or insert explicitly", async ({ page }, info) => {
    const { body, dialog, open, requests } = await compose(page)
    for (const action of ["Cancel", "Insert"]) {
      await open.click()
      const generate = dialog.getByRole("button", { name: "Generate" })
      await expect(generate).toBeDisabled()
      await dialog.getByRole("textbox", { name: "Instructions" }).fill("Confirm availability")
      await generate.click()
      await expect(dialog.getByRole("textbox", { name: "Suggested text" })).toHaveValue("**Ready**")
      await expect(body).toHaveText("")
      await expect(dialog.getByRole("button", { name: "Insert" })).toBeInViewport()
      await page.screenshot({ path: info.outputPath("writing-mobile.png") })
      await dialog.getByRole("button", { name: action }).click()
    }
    expect(requests).toHaveLength(2)
    expect(requests[0]).toEqual({
      body: "",
      instruction: "Confirm availability",
      mode: "custom",
      english: true,
    })
    await expect(body.locator("strong")).toHaveText("Ready")
  })
})
