import { expect, test, type Page } from "@playwright/test"
import type { State } from "../src/api"
import type { Services } from "../src/services.gen"

const gmail = "team@workspace.invalid"
const other = "editor@example.invalid"

async function openMailbox(page: Page, protocol: "pop3" | "imap", language = "zh") {
  const messages = [
    { id: "order", folder: "promotions", subject: "Your order confirmation" },
    { id: "invite", folder: "social", subject: "You have a new connection" },
    { id: "receipt", folder: "updates", subject: "Your monthly statement" },
  ].map((item) => ({
    ...item,
    unread: true,
    starred: false,
    fromName: "Studio",
    from: "studio@example.invalid",
    to: gmail,
    preview: item.subject,
    date: "2026-12-30T03:30:00Z",
  }))
  const custom = { id: "custom-sales", name: "Sales", after: "social", unread: 0 }
  const account = {
    email: gmail,
    name: "Team",
    local: false,
    gmailCategories: true,
    unread: 0,
    drafts: 0,
    folders: [custom],
    server: {
      email: gmail,
      protocol,
      host: protocol === "pop3" ? "pop.gmail.com" : "imap.gmail.com",
      port: protocol === "pop3" ? 995 : 993,
    },
  }
  const state: State = {
    accounts: [
      account,
      {
        email: other,
        name: "Editor",
        local: false,
        unread: 0,
        drafts: 0,
        server: { email: other, protocol: "imap", host: "imap.example.invalid", port: 993 },
      },
    ],
    prefs: { email: gmail, language, dark: false, glaze: "ivory" },
    contacts: [],
    chats: [],
    desktop: false,
    model: { name: "", url: "", key: false },
  }
  const lists: Services["mail.list"]["input"][] = []
  const marked: Services["mail.readFolder"]["input"][] = []
  let offline = false
  await page.route("**/omniweb/v1/events", (route) => route.abort())
  await page.route("**/omniweb/v1/call", (route) => {
    const { id, method, params } = route.request().postDataJSON()
    const respond = (result: unknown) => route.fulfill({ json: { v: 1, id, result } })
    if (method === "app.state") {
      const unread = (folder: string) => messages.filter((m) => m.folder === folder && m.unread).length
      state.accounts![0].unreadByFolder = {
        promotions: unread("promotions"),
        social: unread("social"),
        updates: unread("updates"),
      }
      return respond(state)
    }
    if (method === "app.preferences") {
      state.prefs = params
      return respond({ error: "" })
    }
    const rows = messages.filter((m) => m.to === params.email && m.folder === params.folder)
    if (method === "mail.list") {
      lists.push(params)
      const warning = offline && !params.cached ? "Gmail 分类暂时无法同步，已保留上次分类" : ""
      return respond({ messages: rows, warning, error: "" })
    }
    if (method === "mail.readFolder") {
      marked.push(params)
      for (const row of rows) row.unread = false
      return respond({ count: rows.length, error: "" })
    }
    if (method === "mail.folder" && params.action === "reorder") {
      custom.after = params.after
      return respond({ error: "" })
    }
    if (method === "mail.move" && params.kind === "single") {
      const row = rows.find((m) => m.id === params.id)!
      row.folder = params.destination
      return respond({ count: 1, movedIds: [row.id], error: "" })
    }
    return route.abort()
  })
  await page.goto("/")
  const nav = page.getByRole("navigation")
  const folder = (label: string) => nav.getByRole("button", { name: new RegExp("^" + label) })
  return {
    nav,
    folder,
    lists,
    marked,
    setOffline: (value: boolean) => {
      offline = value
    },
  }
}

test("Gmail POP categories refresh after cache, keep separate counts and stay scoped to the account", async ({
  page,
}, info) => {
  const { nav, folder, lists, marked } = await openMailbox(page, "pop3")
  const rows = page.locator(".mail-row")
  await expect(folder("广告邮件")).toHaveCount(0)
  for (const [label, subject] of [
    ["推广", "order confirmation"],
    ["社交", "new connection"],
    ["动态", "monthly statement"],
  ]) {
    await expect(folder(label).locator(".count")).toHaveText("1")
    await folder(label).click()
    await expect(page.locator(".folder-title")).toHaveText(label)
    await expect(rows).toContainText(subject)
    await expect(page.getByRole("button", { name: "刷新邮箱" })).toBeEnabled()
  }
  expect(lists.filter((q) => q.cached).map((q) => q.folder)).toEqual(["promotions", "social", "updates"])
  expect(lists.filter((q) => !q.cached).map((q) => q.folder)).toEqual(["promotions", "social", "updates"])
  await expect(nav.locator(".nav-row").nth(7)).toHaveText("Sales")
  await folder("Sales").press("Alt+ArrowDown")
  await expect(nav.locator(".nav-row").nth(8)).toHaveText("Sales")
  await page.screenshot({ path: info.outputPath("gmail-categories.png"), animations: "disabled" })
  await folder("社交").click({ button: "right" })
  await page.getByRole("menuitem", { name: /全部标为已读/ }).click()
  await expect(folder("社交").locator(".count")).toHaveCount(0)
  await expect(folder("动态").locator(".count")).toHaveText("1")
  expect(marked).toEqual([{ email: gmail, folder: "social" }])
  await rows.click({ button: "right" })
  await page.getByRole("menuitem", { name: /移动到文件夹/ }).click()
  const dialog = page.getByRole("dialog", { name: "移动到文件夹" })
  const choices = dialog.getByRole("combobox")
  await expect(choices.locator("option[value=promotions]")).toHaveText("推广")
  await expect(choices.locator("option[value=updates]")).toHaveCount(0)
  await choices.selectOption("social")
  await dialog.getByRole("button", { name: "移动", exact: true }).click()
  await expect(rows).toHaveCount(0)
  await expect(folder("社交").locator(".count")).toHaveText("1")
  await page.getByRole("button", { name: "切换邮箱 " + gmail }).click()
  await page.getByRole("dialog", { name: "选择邮箱" }).getByRole("button").filter({ hasText: other }).click()
  await expect(folder("收件箱")).toHaveAttribute("aria-current", "page")
  await expect(folder("广告邮件")).toBeVisible()
  await expect(nav.getByRole("button", { name: /^(社交|动态|推广|Sales)/ })).toHaveCount(0)
  await expect.poll(() => lists.some((r) => r.email === other && !r.cached)).toBe(true)
  expect(lists.filter((r) => r.email === other).every((r) => r.folder === "inbox")).toBe(true)
})

test("Gmail IMAP on narrow screens keeps cached rows when category sync is unavailable", async ({
  page,
}, info) => {
  await page.setViewportSize({ width: 390, height: 740 })
  const { folder, setOffline } = await openMailbox(page, "imap", "en")
  const menu = page.getByRole("button", { name: "Open menu" })
  const refresh = page.getByRole("button", { name: "Refresh", exact: true })
  const warning = page.locator(".mail-rows [role=status]")
  await menu.click()
  for (const name of ["Promotions", "Social", "Updates"]) await expect(folder(name)).toBeInViewport()
  await page.screenshot({ path: info.outputPath("gmail-drawer.png"), animations: "disabled" })
  await folder("Social").click()
  const row = page.locator(".mail-row")
  await expect(row).toContainText("new connection")
  setOffline(true)
  await refresh.click()
  await expect(warning).toContainText("Couldn’t sync Gmail categories")
  await expect(row).toBeInViewport()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  // A local list refresh alone does not indicate that category sync recovered.
  await menu.click()
  await folder("Social").click({ button: "right" })
  await page.getByRole("menuitem", { name: /Mark all as read/ }).click()
  await expect(row).not.toHaveClass(/unread/)
  await expect(warning).toContainText("Couldn’t sync Gmail categories")
  await page.keyboard.press("Escape")
  setOffline(false)
  await refresh.click()
  await expect(refresh).toBeEnabled()
  await expect(warning).toHaveCount(0)
})
