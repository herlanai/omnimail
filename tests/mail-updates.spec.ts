import { expect, test, type Page, type Route } from "@playwright/test"
import type { State } from "../src/api"
import type { Events } from "../src/services.gen"

const personal = "lin@demo.invalid"
const studio = "studio@demo.invalid"
function message(subject: string, to = personal) {
  return {
    id: subject,
    folder: "inbox",
    from: "editor@demo.invalid",
    fromName: "陈思远",
    to,
    date: "2026-12-28T08:30:00Z",
    subject,
    preview: "请查看最新版本。",
    body: "请在评审前核对最新原型，并在对应的设计稿上标注修改意见。\n\n".repeat(60),
    unread: true,
    starred: false,
  }
}

async function mailbox(page: Page, language = "zh", local = false) {
  const messages = [message("设计评审"), message("周报")]
  const owner = (m: (typeof messages)[number]) => (m.folder === "inbox" ? m.to : m.from)
  const state: State = {
    accounts: [personal, studio].map((email) => ({
      email,
      name: email === personal ? "林沐" : "设计工作室",
      local,
      unread: 0,
      drafts: 0,
      server: local ? undefined : { email, protocol: "imap", host: "imap.demo.invalid", port: 993 },
    })),
    prefs: { email: personal, language, glaze: "ivory", dark: false },
    model: { name: "", url: "", key: false },
    contacts: [],
    chats: [],
    desktop: true,
  }
  const syncs: string[] = []
  await page.route("**/omniweb/v1/call", (route) => {
    const { id, method, params } = route.request().postDataJSON()
    const respond = (result: unknown) => route.fulfill({ json: { v: 1, id, result } })
    if (method === "app.state") {
      for (const account of state.accounts ?? []) {
        account.unread = messages.filter(
          (m) => m.to === account.email && m.folder === "inbox" && m.unread,
        ).length
        account.drafts = messages.filter((m) => m.from === account.email && m.folder === "drafts").length
      }
      return respond(state)
    }
    if (method === "app.preferences") {
      state.prefs = params
      return respond({ error: "" })
    }
    if (method === "mail.list") {
      if (!params.cached) syncs.push(params.email)
      return respond({
        messages: messages.filter((m) => owner(m) === params.email && m.folder === params.folder),
        error: "",
      })
    }
    if (method === "mail.read")
      return respond({ messages: messages.filter((m) => m.id === params.id), error: "" })
    if (method === "mail.action" && params.action === "read") {
      const item = messages.find((m) => m.to === params.email && m.id === params.id)!
      item.unread = false
      return respond({ error: "" })
    }
    return route.abort()
  })
  const subscriptions = new Map<string, Route>()
  await page.route("**/omniweb/v1/events", (route) => {
    subscriptions.set(route.request().postDataJSON().topics[0], route)
  })
  // Each finite NDJSON response forces the real SDK to reconnect. A ready
  // frame without any events simulates a change missed while disconnected.
  async function emit<K extends keyof Events>(topic: K, ...updates: Events[K][]) {
    await expect.poll(() => subscriptions.has(topic)).toBe(true)
    const stream = subscriptions.get(topic)!
    subscriptions.delete(topic)
    expect(stream.request().postDataJSON()).toEqual({ v: 1, topics: [topic] })
    const frames = [{ v: 1, kind: "ready" }, ...updates.map((data) => ({ v: 1, kind: "event", topic, data }))]
    await stream.fulfill({
      contentType: "application/x-ndjson",
      body: frames.map((frame) => JSON.stringify(frame) + "\n").join(""),
    })
  }
  await page.goto("/")
  const deliver = (...updates: Events["mail.updated"][]) => emit("mail.updated", ...updates)
  return { deliver, emit, messages, state, syncs }
}

test("CLI drafts and simulated sends refresh demo mail without changing the active editor", async ({
  page,
}) => {
  const { emit, messages, state, syncs } = await mailbox(page, "zh", true)
  const drafts = page.getByRole("navigation").getByRole("button", { name: /^草稿箱/ })
  const compose = page.getByRole("radio", { name: "新邮件" })
  const subject = page.locator("#subject")
  await compose.click()
  await subject.fill("正在编辑的邮件")
  await drafts.click()
  await expect(page.getByText("这里还没有邮件")).toBeVisible()
  const draft = { ...message("命令行草稿", studio), from: personal, folder: "drafts", unread: false }
  messages.push(draft)
  state.prefs.email = studio
  await emit("mail.outgoing", { email: personal, folder: "drafts" })
  await expect(drafts.locator(".count")).toHaveText("1")
  await expect(page.locator(".mail-row")).toContainText(draft.subject)
  expect(syncs).toEqual([personal])
  await compose.click()
  await subject.focus()
  draft.folder = "sent"
  await emit("mail.outgoing", { email: personal, folder: "sent" })
  await expect(drafts.locator(".count")).toHaveCount(0)
  await expect(subject).toBeFocused()
  await expect(subject).toHaveValue("正在编辑的邮件")
  await expect(page.getByRole("button", { name: "切换邮箱 " + personal })).toBeVisible()
  await expect(page.locator(".mail-alert")).toHaveCount(0)
})

test("a mail update refreshes the cached inbox and preserves search and reading position", async ({
  page,
}) => {
  const { deliver, messages, syncs } = await mailbox(page)
  const inbox = page.getByRole("navigation").getByRole("button", { name: /^收件箱/ })
  await inbox.click()
  await expect(page.locator(".mail-row")).toHaveCount(2)
  const filter = page.getByRole("searchbox")
  await filter.fill("设计")
  messages.unshift(message("设计稿归档"))
  await deliver({ email: personal, newCount: 0 })
  await expect(inbox).toContainText("3")
  await expect(filter).toHaveValue("设计")
  await expect(filter).toBeFocused()
  await expect(page.locator(".mail-row").first()).toContainText("设计稿归档")
  await expect(page.locator(".mail-alert")).toHaveCount(0)

  await page.locator(".mail-row").filter({ hasText: "设计评审" }).click()
  await expect(inbox).toContainText("2")
  const article = page.getByRole("article", { name: "邮件正文" })
  await article.hover()
  await page.mouse.wheel(0, 500)
  await expect(page.getByRole("heading", { name: "设计评审" })).not.toBeInViewport()
  const position = await article.boundingBox()
  messages.unshift(message("设计系统"))
  await deliver()
  await expect(inbox).toContainText("3")
  expect(await article.boundingBox()).toEqual(position)
  await page.getByRole("button", { name: "返回列表" }).click()
  await expect(filter).toHaveValue("设计")
  await expect(page.locator(".mail-row")).toHaveCount(3)
  expect(syncs).toEqual([personal])
})

test("new mail alerts open the right cached inbox without changing a draft or its sender", async ({
  page,
}, info) => {
  const { deliver, messages, state, syncs } = await mailbox(page, "en")
  const compose = page.getByRole("radio", { name: "New mail" })
  await compose.click()
  const subject = page.locator("#subject")
  await subject.fill("Unfinished draft")
  messages.unshift(message("Studio review", studio))
  await deliver({ email: studio, newCount: 1 }, { email: "removed@demo.invalid", newCount: 1 })
  const alert = page.locator(".mail-alert")
  await expect(alert).toContainText("1 new email")
  await expect(alert).toContainText(studio)
  await expect(subject).toBeFocused()
  await page.screenshot({ path: info.outputPath("new-mail.png"), animations: "disabled" })
  await alert.getByRole("button", { name: /1 new email/ }).click()
  await expect(page.locator(".mail-row")).toContainText("Studio review")
  await expect(alert).toHaveCount(0)
  expect(syncs).toEqual([])
  await compose.click()
  await expect(subject).toHaveValue("Unfinished draft")
  await expect(page.getByRole("button", { name: "From " + personal })).toBeVisible()
  expect(state.prefs.email).toBe(personal)
})

test("desktop mail notifications default on and can be turned off independently of sync", async ({
  page,
}) => {
  const { deliver, messages, state } = await mailbox(page)
  await page.getByRole("button", { name: "设置", exact: true }).click()
  const toggle = page.getByRole("switch", { name: "新邮件桌面通知" })
  await expect(toggle).toBeChecked()
  await toggle.uncheck()
  await expect.poll(() => state.prefs.muteNotifications).toBe(true)
  await page.keyboard.press("Escape")
  messages.unshift(message("新邮件"))
  await deliver({ email: personal, newCount: 1 })
  await expect(page.getByRole("navigation").getByRole("button", { name: /^收件箱/ })).toContainText("3")
  await page.getByRole("button", { name: "关闭新邮件提醒" }).click()
  await expect(page.locator(".mail-alert")).toHaveCount(0)
})
