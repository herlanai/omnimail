import { expect, test, type Page, type Route } from "@playwright/test"
import type { Services } from "../src/services.gen"

const email = "reader@demo.invalid"
const folder = "inbox"
const first = { email, folder, id: "imap-1", action: "read" }

async function openInbox(page: Page, { failBody = false, withFolders = false } = {}) {
  const messages = ["设计评审", "周五会议"].map((subject, index) => ({
    id: "imap-" + (index + 1),
    folder,
    subject,
    to: email,
    from: "editor@demo.invalid",
    fromName: "陈思远",
    date: "2026-12-28T08:30:00Z",
    unread: true,
    starred: false,
    preview: subject + "摘要",
  }))
  if (withFolders) {
    for (const [folder, count] of Object.entries({ inbox: 50, subscriptions: 24, promotions: 1 })) {
      for (let i = 1; i <= count; i++) {
        messages.push({ ...messages[0], folder, id: folder + i, subject: "设计周刊 · " + i })
      }
    }
  }
  const unread = (name: string) => messages.filter((m) => m.folder === name && m.unread).length
  const actions: Services["mail.action"]["input"][] = []
  const pending = new Map<string, Route>()
  const reads: string[] = []
  let syncs = 0
  await page.route("**/omniweb/v1/events", (route) => route.abort())
  await page.route("**/omniweb/v1/call", (route) => {
    const { method, id, params } = route.request().postDataJSON()
    const respond = (result: unknown) => route.fulfill({ json: { v: 1, id, result } })
    if (method === "app.state")
      return respond({
        accounts: [
          {
            email,
            name: "林沐",
            local: false,
            unread: unread("inbox"),
            drafts: withFolders ? 3 : 0,
            unreadByFolder: withFolders
              ? { subscriptions: unread("subscriptions"), promotions: unread("promotions") || undefined }
              : undefined,
            server: { email, protocol: "imap", host: "imap.demo.invalid", port: 993 },
          },
        ],
        prefs: { email, language: "zh", glaze: "ivory", dark: false },
        model: { name: "", url: "", key: false },
        contacts: [],
        chats: [],
        desktop: false,
      })
    if (method === "mail.list") {
      if (!params.cached) syncs++
      return respond({ messages: messages.filter((m) => m.folder === params.folder), error: "" })
    }
    const message = messages.find((m) => m.id === params.id)!
    if (method === "mail.read") {
      reads.push(params.id)
      if (failBody) return respond({ messages: [], error: "读取邮件失败，请刷新后重试" })
      // IMAP fetches the body without changing the server's unread flag.
      return respond({ messages: [{ ...message, body: message.subject + "正文" }], error: "" })
    }
    if (method === "mail.action") {
      actions.push(params)
      if (params.action === "read") {
        pending.set(message.id, route)
        return
      }
      if (params.action === "unread") {
        message.unread = true
        return respond({ error: "" })
      }
    }
    return route.abort()
  })
  async function acknowledge(id: string, error = "") {
    await expect.poll(() => pending.has(id)).toBe(true)
    const route = pending.get(id)!
    pending.delete(id)
    if (!error) messages.find((m) => m.id === id)!.unread = false
    await route.fulfill({ json: { v: 1, id: route.request().postDataJSON().id, result: { error } } })
  }
  const refreshButton = page.getByRole("button", { name: "刷新邮箱" })
  async function refresh() {
    const before = syncs
    await refreshButton.click()
    await expect.poll(() => syncs).toBe(before + 1)
    await expect(refreshButton).toBeEnabled()
  }
  await page.goto("/")
  const inbox = page.getByRole("navigation").getByRole("button", { name: /^收件箱/ })
  await inbox.click()
  await expect.poll(() => syncs).toBe(1)
  await expect(refreshButton).toBeEnabled()
  const rows = page.locator(".mail-row")
  const count = inbox.locator(".count")
  await expect(count).toHaveText(String(unread("inbox")))
  await expect(page.locator(".mail-row.unread")).toHaveCount(unread("inbox"))
  expect(reads).toEqual([])
  expect(actions).toEqual([])
  return { rows, count, actions, acknowledge, refresh, inbox }
}

test("sidebar counts update only the opened folder and restore a failed read", async ({ page }, info) => {
  const { rows, count, acknowledge, refresh } = await openInbox(page, { withFolders: true })
  const nav = page.getByRole("navigation")
  const subscriptions = nav.getByRole("button", { name: /^订阅/ })
  const promotions = nav.getByRole("button", { name: /^广告邮件/ })
  const subscribed = subscriptions.locator(".count")
  const promoted = promotions.locator(".count")
  await expect(count).toHaveText("52")
  await expect(subscribed).toHaveText("24")
  await expect(promoted).toHaveText("1")
  await expect(nav.getByRole("button", { name: /^星标邮件/ }).locator(".count")).toHaveCount(0)
  await page
    .locator("aside")
    .screenshot({ path: info.outputPath("folder-badges.png"), animations: "disabled" })

  await subscriptions.click()
  await expect(rows).toHaveCount(24)
  await rows.first().click()
  await expect(subscribed).toHaveText("23")
  await expect(count).toHaveText("52")
  await refresh()
  await expect(subscribed).toHaveText("23")
  await acknowledge("subscriptions1")
  await refresh()
  await expect(subscribed).toHaveText("23")

  await promotions.click()
  await expect(rows).toHaveCount(1)
  await rows.click()
  await expect(promoted).toHaveCount(0)
  await acknowledge("promotions1", "无法更新邮件状态，请刷新列表后重试")
  await expect(promoted).toHaveText("1")
  await expect(rows).toHaveClass(/unread/)
  await rows.click()
  await acknowledge("promotions1")
  await refresh()
  await expect(promoted).toHaveCount(0)
  await expect(subscribed).toHaveText("23")
  await expect(count).toHaveText("52")
  await expect(nav.getByRole("button", { name: /^草稿箱/ }).locator(".count")).toHaveText("3")
})

test("opening IMAP mail clears its dot before server confirmation and respects manual unread", async ({
  page,
}, info) => {
  const { rows, count, actions, acknowledge, refresh } = await openInbox(page)
  const row = rows.first()
  await row.click()
  await expect.poll(() => actions).toEqual([first])
  await expect(page.locator(".reader-body")).toContainText("设计评审正文")
  await expect(row).not.toHaveClass(/unread/)
  await expect(rows.nth(1)).toHaveClass(/unread/)
  await expect(count).toHaveText("1")
  await page.screenshot({ path: info.outputPath("read-flag.png") })
  await acknowledge(first.id)
  await expect(count).toHaveText("1")
  await refresh()
  await expect(row).not.toHaveClass(/unread/)
  await page.getByRole("button", { name: "标为未读", exact: true }).click()
  await expect(row).toHaveClass(/unread/)
  await expect(count).toHaveText("2")
  await refresh()
  await expect(row).toHaveClass(/unread/)
  expect(actions).toEqual([first, { ...first, action: "unread" }])
})

test("an older list response cannot restore an already confirmed unread dot", async ({ page }) => {
  const { rows, acknowledge, count, actions } = await openInbox(page)
  let finish: (() => Promise<void>) | undefined
  await page.route("**/omniweb/v1/call", (route) => {
    const { method, params, id } = route.request().postDataJSON()
    if (method !== "mail.list" || params.cached) return route.fallback()
    const messages = ["设计评审", "周五会议"].map((subject, i) => ({
      subject,
      id: "imap-" + (i + 1),
      folder,
      unread: true,
      from: "editor@demo.invalid",
      to: email,
      date: "2026-12-28T08:30:00Z",
    }))
    finish = () => route.fulfill({ json: { v: 1, id, result: { messages, error: "" } } })
  })
  const refresh = page.getByRole("button", { name: "刷新邮箱" })
  await refresh.click()
  await expect.poll(() => !!finish).toBe(true)
  await rows.first().click()
  await acknowledge(first.id)
  await expect(count).toHaveText("1")
  await finish!()
  await expect(refresh).toBeEnabled()
  await expect(rows.first()).not.toHaveClass(/unread/)
  await expect(rows.nth(1)).toHaveClass(/unread/)
  expect(actions).toEqual([first])
})

test("reopening a cached folder during a pending read keeps the dot off without a second write", async ({
  page,
}) => {
  const { rows, count, actions, acknowledge, refresh, inbox } = await openInbox(page)
  await rows.first().click()
  await expect.poll(() => actions).toEqual([first])
  await page.getByRole("radio", { name: "对话", exact: true }).click()
  await inbox.click()
  await expect(rows).toHaveCount(2)
  await refresh()
  await expect(rows.first()).not.toHaveClass(/unread/)
  await expect(count).toHaveText("1")
  await rows.first().click()
  await expect(page.locator(".reader-body")).toContainText("设计评审正文")
  await acknowledge(first.id)
  await refresh()
  expect(actions).toEqual([first])
  await expect(rows.first()).not.toHaveClass(/unread/)
})

test("when the flag update fails the message stays open and the unread marker can be retried", async ({
  page,
}) => {
  const { rows, count, acknowledge } = await openInbox(page)
  await rows.first().click()
  await expect(rows.first()).not.toHaveClass(/unread/)
  await acknowledge(first.id, "无法更新邮件状态，请刷新列表后重试")
  await expect(page.getByRole("status")).toContainText("未能同步已读状态")
  await expect(rows.first()).toHaveClass(/unread/)
  await expect(count).toHaveText("2")
  await expect(page.locator(".reader-body")).toContainText("设计评审正文")
  await page.getByRole("button", { name: "标为已读", exact: true }).click()
  await acknowledge(first.id)
  await expect(rows.first()).not.toHaveClass(/unread/)
  await expect(count).toHaveText("1")
})

test("an unsuccessful IMAP body fetch leaves the message unread", async ({ page }) => {
  const { rows, count, actions } = await openInbox(page, { failBody: true })
  await rows.first().click()
  await expect(page.getByRole("alert")).toContainText("读取邮件失败")
  await expect(rows.first()).toHaveClass(/unread/)
  await expect(count).toHaveText("2")
  expect(actions).toEqual([])
})

test("switching messages does not wait for or get overwritten by an earlier IMAP read flag", async ({
  page,
}) => {
  const { rows, count, actions, acknowledge } = await openInbox(page)
  await rows.first().click()
  await expect.poll(() => actions).toEqual([first])
  await rows.nth(1).click()
  await expect(page.locator(".reader-body")).toContainText("周五会议正文")
  await expect(page.locator(".mail-row.unread")).toHaveCount(0)
  await expect(count).toHaveCount(0)
  await acknowledge("imap-2")
  await acknowledge(first.id)
  await expect(count).toHaveCount(0)
  await expect(rows.nth(1)).toHaveAttribute("aria-current", "true")
  await expect(page.locator(".reader-body")).toContainText("周五会议正文")
  expect(actions).toEqual([first, { ...first, id: "imap-2" }])
})
