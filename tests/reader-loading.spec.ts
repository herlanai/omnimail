import { readFileSync } from "node:fs"
import { expect, test, type Page, type Route } from "@playwright/test"

const email = "lin@demo.invalid"
const date = "2026-12-28T08:30:00Z"

async function openInbox(page: Page, protocol = "imap") {
  const messages = [
    ["下周排期", "周二上午一起确认项目排期。"],
    [
      "新版首页设计反馈",
      "新版首页的视觉方向很好。关于导航和移动端布局，我整理了几条建议，明天下午方便一起过一遍吗？",
    ],
    ["样册寄送确认", "本周完成打样，请确认收件地址。"],
  ].map(([subject, preview], index) => ({
    id: protocol === "pop3" ? "pop-" + String(index).padStart(64, "0") : String(index),
    subject,
    preview,
    date,
    folder: "inbox",
    to: email,
    from: "siyuan@demo.invalid",
    fromName: "陈思远",
    unread: index > 0,
    starred: false,
  }))
  const pending = new Map<string, Route>()
  const marked: string[] = []
  await page.route("**/omniweb/v1/events", (route) => route.abort())
  await page.route("**/omniweb/v1/call", (route) => {
    const { id, method, params } = route.request().postDataJSON()
    const respond = (result: unknown) => route.fulfill({ json: { v: 1, id, result } })
    if (method === "app.state")
      return respond({
        accounts: [
          {
            email,
            name: "林沐",
            local: false,
            unread: messages.filter((m) => m.unread).length,
            drafts: 0,
            server: { email, protocol, host: "mail.demo.invalid", port: protocol === "pop3" ? 995 : 993 },
          },
        ],
        prefs: { email, language: "zh", glaze: "ivory", dark: false },
        contacts: [],
        chats: [],
        model: { name: "", url: "", key: false },
        desktop: false,
      })
    if (method === "mail.list") return respond({ messages, error: "" })
    if (method === "mail.image") {
      expect(params).toEqual({
        email,
        folder: "inbox",
        id: messages[0].id,
        url: "https://stats.example.invalid/graph",
      })
      return respond({
        data: "data:image/png;base64," + readFileSync("assets/mark.png").toString("base64"),
        error: "",
      })
    }
    if (method === "mail.read") {
      pending.set(params.id, route)
      return
    }
    if (method === "mail.action" && params.action === "read") {
      messages[Number(params.id)].unread = false
      marked.push(params.id)
      return respond({ error: "" })
    }
    return route.abort()
  })
  // Release the held responses in any order, independently of the UI.
  async function finish(index: number, error = "", phase: "body" | "deferred" | "files" | "reload" = "body") {
    const message = messages[index]
    await expect.poll(() => pending.has(message.id)).toBe(true)
    const route = pending.get(message.id)!
    pending.delete(message.id)
    const { id, params } = route.request().postDataJSON()
    const query =
      phase === "reload"
        ? { reload: true, bodyFirst: true, peek: true }
        : phase === "files"
          ? { cached: true, peek: true }
          : { bodyFirst: true }
    expect(params).toMatchObject({ email, folder: "inbox", id: message.id, ...query })
    const detail = {
      ...message,
      body: message.subject + "完整正文",
      richBody:
        phase === "reload"
          ? '<div style="background-color:#002255;color:white">原信排版</div><a href="https://stats.example.invalid/">查看统计</a><img data-reader-image="https://stats.example.invalid/graph" alt="统计图">'
          : undefined,
      attachmentsDeferred: phase === "deferred",
      attachments: phase === "files" ? [{ name: message.subject + ".txt", data: "dGVzdA==" }] : undefined,
    }
    const result = { messages: error ? [] : [detail], error }
    await route.fulfill({ json: { v: 1, id, result } })
    await (await route.request().response())!.finished()
  }
  await page.goto("/")
  const inbox = page.getByRole("navigation").getByRole("button", { name: /^收件箱/ })
  await inbox.click()
  const rows = page.locator(".mail-row")
  await expect(rows).toHaveCount(messages.length)
  return { messages, rows, marked, pending, finish, badge: inbox.locator(".count") }
}

test("deferred attachments never block reading, follow selection and must load before forwarding", async ({
  page,
}) => {
  const { rows, marked, pending, finish } = await openInbox(page)
  const body = page.locator(".reader-body")
  const forward = page.getByRole("button", { name: "转发", exact: true })
  await rows.first().click()
  await finish(0, "", "deferred")
  await expect.poll(() => pending.has("0")).toBe(true)
  await expect(body).toHaveText("下周排期完整正文")
  await expect(forward).toBeDisabled()
  await expect(page.getByRole("button", { name: "回复", exact: true })).toBeEnabled()

  await rows.nth(1).click()
  await finish(1, "", "deferred")
  await expect(body).toHaveText("新版首页设计反馈完整正文")
  await finish(0, "", "files")
  await expect(page.locator(".reader-files")).toContainText("正在加载附件")
  await expect(forward).toBeDisabled()
  await finish(1, "读取邮件失败，请刷新后重试", "files")
  await expect(page.locator(".reader-files [role=alert]")).toContainText("读取邮件失败")
  await expect(body).toHaveText("新版首页设计反馈完整正文")
  await expect(forward).toBeDisabled()
  await page.getByRole("button", { name: "重新加载附件" }).click()
  await finish(1, "", "files")
  await expect(page.getByRole("link", { name: "新版首页设计反馈.txt" })).toBeVisible()
  await forward.click()
  await expect(page.locator(".attachments")).toHaveText("新版首页设计反馈.txt")
  expect(marked).toEqual(["1"])
})

test("a slow reader immediately shows the selected summary and ignores a late body", async ({
  page,
}, info) => {
  const { messages, rows, marked, finish, badge } = await openInbox(page)
  const panel = page.locator(".reader-panel")
  const body = panel.locator(".reader-body")
  await rows.first().click()
  await finish(0)
  await expect(body).toHaveText("下周排期完整正文")
  await rows.nth(1).click()
  await expect(rows.nth(1)).toHaveAttribute("aria-current", "true")
  await expect(rows.nth(1)).toHaveClass(/unread/)
  await expect(panel.getByRole("heading")).toHaveText(messages[1].subject)
  await expect(panel.locator(".reader-sender")).toContainText("陈思远")
  await expect(panel.locator("time")).toHaveAttribute("datetime", date)
  await expect(panel.locator('.reader-preview[aria-busy="true"] .reader-preview-text')).toHaveText(
    messages[1].preview,
  )
  await expect(body).toHaveCount(0)
  await expect(panel.getByRole("button", { name: "回复", exact: true })).toBeDisabled()
  await expect(badge).toHaveText("2")
  expect(marked).toEqual([])
  await page.screenshot({ path: info.outputPath("reader-loading.png"), animations: "disabled" })
  await panel.getByRole("button", { name: "下一封" }).click()
  await expect(panel.locator(".reader-preview-text")).toHaveText(messages[2].preview)
  await finish(2)
  await expect(body).toHaveText("样册寄送确认完整正文")
  await finish(1)
  await expect(badge).toHaveText("1")
  await expect(body).toHaveText("样册寄送确认完整正文")
  await expect(rows.nth(1)).toHaveClass(/unread/)
  expect(marked).toEqual(["2"])
})

test("narrow readers can go back while loading and retry a failed body without marking it early", async ({
  page,
}, info) => {
  const { rows, marked, finish } = await openInbox(page)
  await page.setViewportSize({ width: 390, height: 760 })
  await rows.nth(1).click()
  const preview = page.locator(".reader-preview")
  await expect(preview).toBeInViewport()
  await page.screenshot({ path: info.outputPath("reader-loading-mobile.png"), animations: "disabled" })
  await page.getByRole("button", { name: "返回列表" }).click()
  await finish(1)
  await expect(rows.nth(1)).toBeInViewport()
  await expect(rows.nth(1)).toHaveClass(/unread/)
  await rows.nth(2).click()
  await finish(2, "读取邮件失败，请刷新后重试")
  await expect(preview.getByRole("alert")).toContainText("读取邮件失败")
  await expect(preview).toHaveAttribute("aria-busy", "false")
  expect(marked).toEqual([])
  await preview.getByRole("button", { name: "重试" }).click()
  await expect(preview).toHaveAttribute("aria-busy", "true")
  await finish(2)
  await expect(page.locator(".reader-body")).toHaveText("样册寄送确认完整正文")
  await expect.poll(() => marked).toEqual(["2"])
})

test("reload only the selected IMAP layout without losing cached text, files or read state", async ({
  page,
}) => {
  const { rows, finish, marked } = await openInbox(page)
  await rows.first().click()
  await finish(0, "", "deferred")
  await finish(0, "", "files")
  const body = page.locator(".reader-body")
  const reload = async () => {
    await page.getByRole("button", { name: "更多操作", exact: true }).click()
    await page.getByRole("menuitem", { name: "重新加载原信排版" }).click()
  }
  await reload()
  await finish(0, "读取邮件失败，请刷新后重试", "reload")
  await expect(page.getByRole("alert")).toContainText("读取邮件失败")
  await expect(body).toHaveText("下周排期完整正文")
  await reload()
  await finish(0, "", "reload")
  await expect(body.getByText("原信排版")).toHaveCSS("background-color", "rgb(0, 34, 85)")
  await expect(body.getByAltText("统计图")).toBeVisible()
  await expect(body.locator("img[src]")).toHaveCount(1)
  await expect(page.getByRole("link", { name: "下周排期.txt" })).toBeVisible()
  await page.getByRole("button", { name: "查看纯文本" }).click()
  await expect(body).toHaveText("下周排期完整正文")
  expect(marked).toEqual([])
})

test("reload links in a cached POP3 delivery on demand", async ({ page }) => {
  const { rows, finish, marked } = await openInbox(page, "pop3")
  await rows.first().click()
  await finish(0)
  const stats = page.getByRole("link", { name: "查看统计" })
  await expect(page.locator(".reader-body")).toHaveText("下周排期完整正文")
  await expect(stats).toHaveCount(0)
  await page.getByRole("button", { name: "更多操作", exact: true }).click()
  await page.getByRole("menuitem", { name: "重新加载原信排版、链接和图片" }).click()
  await finish(0, "", "reload")
  await expect(stats).toHaveAttribute("href", "https://stats.example.invalid/")
  await expect(page.locator(".reader-body img[src]")).toHaveCount(1)
  expect(marked).toEqual([])
})
