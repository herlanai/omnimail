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
  const owner = (m: (typeof messages)[number]) => (["sent", "drafts"].includes(m.folder) ? m.from : m.to)
  const state: State = {
    accounts: [personal, studio].map((email) => ({
      email,
      name: email === personal ? "林沐" : "设计工作室",
      local,
      gmailCategories: !local && email === studio,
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
        messages: messages
          .filter((m) => owner(m) === params.email && m.folder === params.folder)
          .map((m) => ({ ...m, body: undefined })),
        error: "",
      })
    }
    if (method === "mail.read")
      return respond({
        messages: messages.filter(
          (m) => owner(m) === params.email && m.folder === params.folder && m.id === params.id,
        ),
        error: "",
      })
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

test("an account signal outlasts the toast and its unread shortcut preserves the draft", async ({
  page,
}, info) => {
  const { deliver, messages, state } = await mailbox(page)
  const compose = page.getByRole("radio", { name: "新邮件" })
  const subject = page.locator("#subject")
  const profileSignal = page.locator(".profile .mail-signal")
  const sender = page.getByRole("button", { name: "发件邮箱 " + personal })
  const badges = page.locator("button.account-unread")
  await compose.click()
  await subject.fill("下周的项目安排")
  // Two old unread messages belong only to the currently selected account.
  await expect(profileSignal).toHaveCount(0)
  const arrival = message("工作室新邮件", studio)
  messages.unshift(arrival)
  await deliver({ email: studio, newCount: 1, latestId: arrival.id })
  await expect(subject).toBeFocused()
  await page.getByRole("button", { name: "关闭新邮件提醒" }).click()
  await expect(page.locator(".mail-alert")).toHaveCount(0)
  await expect(profileSignal).toHaveAttribute("data-fresh", "true")
  await expect(sender.locator(".mail-signal")).toHaveAttribute("data-fresh", "true")
  await sender.click()
  await expect(badges).toHaveText(["2", "1"])
  const fresh = page.locator('button.account-unread[data-fresh="true"]')
  await expect(fresh).toHaveText("1")
  await page.screenshot({ path: info.outputPath("account-unread.png"), animations: "disabled" })
  await fresh.click()
  await expect(page.locator(".mail-row.unread")).toContainText(arrival.subject)
  await expect(page.locator(".reading")).toHaveCount(0)
  await expect(profileSignal).not.toHaveAttribute("data-fresh", "true")
  expect(arrival.unread).toBe(true)
  await page.locator(".mail-row").click()
  await expect.poll(() => arrival.unread).toBe(false)
  await compose.click()
  await expect(subject).toHaveValue("下周的项目安排")
  await expect(sender).toBeVisible()
  await expect(profileSignal).toHaveCount(0)
  await expect(sender.locator(".mail-signal")).toHaveCount(0)
  expect(state.prefs.email).toBe(personal)
})

test("arrivals stay distinct across accounts and remain visible with the sidebar hidden", async ({
  page,
}, info) => {
  const { deliver, messages } = await mailbox(page)
  await page.getByRole("button", { name: "收起侧栏" }).click()
  messages.unshift(message("工作室评审", studio), message("设计变更"))
  await deliver({ email: studio, newCount: 1 }, { email: personal, newCount: 1 })
  const indicator = '.mail-signal[data-fresh="true"]'
  const expand = page.getByRole("button", { name: "展开侧栏" })
  await expect(expand.locator(indicator)).toBeVisible()
  const dismiss = page.getByRole("button", { name: "关闭新邮件提醒" })
  await expect(dismiss).toHaveCount(2)
  await dismiss.first().click()
  await dismiss.click()
  await expand.click()
  const profile = page.locator(".profile")
  await expect(profile).toHaveAccessibleDescription(`${personal} · 有新邮件 ${studio} · 有新邮件`)
  await profile.click()
  const fresh = page.locator('button.account-unread[data-fresh="true"]')
  await expect(fresh).toHaveText(["3", "1"])
  await fresh.first().click()
  await expect(page.locator(".mail-row.unread")).toHaveCount(3)
  await profile.click()
  await expect(fresh).toHaveText("1")
  await page.screenshot({ path: info.outputPath("account-profile.png"), animations: "disabled" })
  await page.keyboard.press("Escape")
  await page.getByRole("button", { name: "切换深色" }).click()
  await page.setViewportSize({ width: 390, height: 760 })
  await expect(page.locator(".show-drawer").locator(indicator)).toBeVisible()
  await page.locator(".list-tools .sender").click()
  await expect(fresh).toBeInViewport({ ratio: 1 })
  await page.screenshot({ path: info.outputPath("account-narrow.png"), animations: "disabled" })
  await fresh.click()
  await expect(page.locator(".mail-row.unread")).toContainText("工作室评审")
  await expect(page.locator(indicator)).toHaveCount(0)
  await expect(page.locator(".show-drawer .mail-signal")).toBeVisible()
})

test("the account menu reconciles unread categories after a gap without counting stars or junk", async ({
  page,
}) => {
  const { deliver, messages, state } = await mailbox(page, "en")
  const profile = page.getByRole("button", { name: "Switch account " + personal })
  await profile.click()
  const badges = page.locator("button.account-unread")
  await expect(badges).toHaveText("2")
  const other = state.accounts![1]
  other.unreadByFolder = { subscriptions: 100, starred: 1, sent: 2, junk: 1, trash: 3 }
  await deliver({ email: studio, newCount: 0 })
  await expect(badges).toHaveText(["2", "99+"])
  const signal = profile.locator(".mail-signal")
  await expect(signal).toBeVisible()
  await expect(signal).not.toHaveAttribute("data-fresh", "true")

  // A ready frame with no mail event refreshes counts while the picker is still open.
  const social = { ...message("Studio invitation", studio), folder: "social", starred: true }
  messages.push(social)
  Object.assign(other.unreadByFolder, { subscriptions: 0, social: 1, updates: 2 })
  other.folders = [{ id: "custom-project", name: "Projects", unread: 3 }]
  await deliver()
  await expect(badges).toHaveText(["2", "6"])
  await expect(page.locator(".mail-alert")).toHaveCount(0)
  await badges.last().click()
  await expect(page.locator(".folder-title")).toHaveText("Social")
  await expect(page.locator(".mail-row.unread")).toContainText(social.subject)
  expect(state.prefs.email).toBe(personal)
})

test("legacy alerts without a message ID open the cached inbox without guessing or changing drafts", async ({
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
  await expect(page.locator(".reading")).toHaveCount(0)
  expect(messages[0].unread).toBe(true)
  await expect(alert).toHaveCount(0)
  expect(syncs).toEqual([])
  await compose.click()
  await expect(subject).toHaveValue("Unfinished draft")
  await expect(page.getByRole("button", { name: "From " + personal })).toBeVisible()
  expect(state.prefs.email).toBe(personal)
})

test("a merged alert opens only its latest message in the right account and preserves the draft", async ({
  page,
}, info) => {
  const { deliver, messages, state, syncs } = await mailbox(page)
  const compose = page.getByRole("radio", { name: "新邮件" })
  await compose.click()
  const subject = page.locator("#subject")
  await subject.fill("正在编辑的邮件")
  const first = message("上周评审纪要", studio)
  // Different accounts can have the same ID. List order can differ from arrival order.
  const latest = {
    ...message("明天的评审安排", studio),
    id: messages[0].id,
    preview: "明天下午两点在会议室看新版设计稿。",
    body: "明天下午两点在会议室看新版设计稿，请带上移动端原型。",
  }
  messages.push(first, latest)
  let pending: Route | undefined
  await page.route("**/omniweb/v1/call", (route) => {
    if (route.request().postDataJSON().method !== "mail.read") return route.fallback()
    pending = route
  })
  await deliver(
    { email: studio, newCount: 1, latestId: first.id },
    { email: studio, newCount: 1, latestId: latest.id },
    { email: studio, newCount: 0 },
  )
  const alert = page.locator(".mail-alert")
  await expect(alert).toContainText("收到 2 封新邮件")
  await expect(alert).toContainText(studio)
  await expect(subject).toBeFocused()
  expect(pending).toBeUndefined()
  await page.screenshot({ path: info.outputPath("new-mail-merged.png"), animations: "disabled" })
  await alert.locator(".mail-alert-open").click()
  await expect.poll(() => !!pending).toBe(true)
  const { id, params } = pending!.request().postDataJSON()
  expect(params).toMatchObject({ email: studio, folder: "inbox", id: latest.id })
  expect(messages.every((m) => m.unread)).toBe(true)
  await pending!.fulfill({ json: { v: 1, id, result: { messages: [latest], error: "" } } })
  await expect(page.getByRole("article", { name: "邮件正文" })).toContainText(latest.body)
  await expect(page.locator('.mail-row[aria-current="true"]')).toContainText(latest.subject)
  await expect.poll(() => messages.filter((m) => !m.unread)).toEqual([latest])
  await expect(alert).toHaveCount(0)
  expect(syncs).toEqual([])
  await page.screenshot({ path: info.outputPath("new-mail-detail.png"), animations: "disabled" })
  await compose.click()
  await expect(subject).toHaveValue("正在编辑的邮件")
  await expect(page.getByRole("button", { name: "发件邮箱 " + personal })).toBeVisible()
  expect(state.prefs.email).toBe(personal)
})

test("clicking an alert in a narrow window finds a later cached page only once", async ({ page }) => {
  await page.setViewportSize({ width: 660, height: 760 })
  const { deliver, messages } = await mailbox(page)
  const arrival = message("稍早寄出的邀请")
  messages.push(arrival)
  const offsets: number[] = []
  await page.route("**/omniweb/v1/call", (route) => {
    const { method, id, params } = route.request().postDataJSON()
    if (method !== "mail.list" || params.folder !== "inbox") return route.fallback()
    const offset = params.offset ?? 0
    offsets.push(offset)
    return route.fulfill({
      json: {
        v: 1,
        id,
        result: { messages: messages.slice(offset, offset + 2), more: offset === 0, error: "" },
      },
    })
  })
  await deliver({ email: personal, newCount: 1, latestId: arrival.id })
  await page.locator(".mail-alert-open").click()
  await expect(page.locator(".reading h2")).toHaveText(arrival.subject)
  await expect.poll(() => arrival.unread).toBe(false)
  expect(offsets.slice(0, 2)).toEqual([0, 2])
  await page.getByRole("button", { name: "返回列表" }).click()
  await expect(page.locator(".mail-row")).toHaveCount(3)
  await expect(page.locator(".reading")).toHaveCount(0)
  expect(messages.slice(0, 2).every((m) => m.unread)).toBe(true)
})

test("a stale alert does not open or mark a different message as read", async ({ page }) => {
  const { deliver, messages, syncs } = await mailbox(page)
  const removed = message("已移走的邮件")
  messages.unshift(removed)
  await deliver({ email: personal, newCount: 1, latestId: removed.id })
  const open = page.locator(".mail-alert-open")
  await expect(open).toBeVisible()
  messages.shift()
  await open.click()
  await expect(page.locator(".mail-row")).toHaveCount(messages.length)
  await expect(page.locator(".reading")).toHaveCount(0)
  await expect(page.locator('.mail-row[aria-current="true"]')).toHaveCount(0)
  expect(messages.every((m) => m.unread)).toBe(true)
  expect(syncs).toEqual([])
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
  await expect(page.locator(".profile .mail-signal")).toHaveAttribute("data-fresh", "true")
})
