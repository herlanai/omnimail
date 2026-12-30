import { expect, test, type Page } from "@playwright/test"
import type { Services } from "../src/services.gen"

const email = "lin@example.com"
const folder = (page: Page, name: string) =>
  page.getByRole("navigation").getByRole("button", { name: new RegExp("^" + name) })

async function openInbox(page: Page, allRead = false) {
  const message = (subject: string, unread = false, folder = "inbox") => ({
    id: subject,
    subject,
    folder,
    unread,
    starred: false,
    to: email,
    from: "studio@example.com",
    fromName: "设计团队",
    date: "2026-12-28T08:30:00Z",
  })
  const messages = [message("设计评审"), message("会议邀请", !allRead), message("旧周报", false, "trash")]
  let failAfterFirst = false
  const applied: Services["mail.deleteBatch"]["input"][] = []
  await page.route("**/omniweb/v1/events", (route) => route.abort())
  await page.route("**/omniweb/v1/call", (route) => {
    const { method, params, id } = route.request().postDataJSON()
    const respond = (result: unknown) => route.fulfill({ json: { v: 1, id, result } })
    if (method === "app.state") {
      const unread = messages.filter((m) => m.folder === "inbox" && m.unread).length
      return respond({
        accounts: [{ email, name: "林沐", local: true, unread, drafts: 2 }],
        prefs: { email, language: "zh", glaze: "ivory", dark: false },
        contacts: [],
        chats: [],
        model: { name: "", url: "", key: false },
        desktop: false,
      })
    }
    if (method === "mail.list")
      return respond({ messages: messages.filter((m) => m.folder === params.folder), error: "" })
    if (method !== "mail.deleteBatch") return route.abort()
    const selected = messages.filter(
      (m) =>
        m.folder === params.folder &&
        (params.scope === "all" || params.scope === (m.unread ? "unread" : "read")),
    )
    const count = selected.length
    const token = selected.map((m) => m.id).join("|")
    if (params.preview) return respond({ count, token, examples: selected.map((m) => m.subject), error: "" })
    applied.push(params)
    if (params.token !== token) return respond({ count: 0, error: "匹配结果已变化，请重新预览" })
    if (failAfterFirst) {
      selected[0].folder = "trash"
      return respond({ count: 1, error: "未能确认邮件移动结果，请刷新文件夹后核对" })
    }
    for (const m of selected) m.folder = params.permanent ? "purged" : "trash"
    return respond({ count, error: "" })
  })
  await page.goto("/")
  const inbox = folder(page, "收件箱")
  await inbox.click()
  const rows = page.locator(".mail-row")
  await expect(rows).toHaveCount(2)
  return {
    applied,
    inbox,
    rows,
    arrive: () => messages.push(message("刚收到的邮件", true)),
    interrupt: () => {
      failAfterFirst = true
    },
  }
}

test("all built-in folders suppress the browser menu even with no unread mail", async ({ page }, info) => {
  const { inbox, applied } = await openInbox(page, true)
  const menu = page.getByRole("menu", { name: "文件夹菜单" })
  await page.evaluate(() =>
    window.addEventListener("contextmenu", (e) => {
      if (!e.defaultPrevented) throw new Error("The native context menu was not suppressed")
    }),
  )
  for (const name of ["收件箱", "星标邮件", "草稿箱", "已发送", "订阅", "广告邮件", "垃圾邮件", "已删除"]) {
    await folder(page, name).click({ button: "right" })
    await expect(menu).toBeInViewport()
    await expect(
      menu.getByRole("menuitem", { name: name === "已删除" ? /彻底删除邮件/ : /批量删除邮件/ }),
    ).toBeEnabled()
    await expect(menu.getByRole("menuitem", { name: "全部标为已读" })).toBeDisabled()
    await expect(menu.getByRole("menuitem", { name: /删除文件夹|编辑文件夹|管理规则/ })).toHaveCount(0)
    if (name === "收件箱")
      await page.screenshot({ path: info.outputPath("inbox-menu.png"), animations: "disabled" })
    await page.keyboard.press("Escape")
    await expect(menu).toHaveCount(0)
    await expect(inbox).toHaveAttribute("aria-current", "page")
  }
  expect(await page.pageErrors()).toEqual([])
  expect(applied).toEqual([])
})

test("previewing and canceling never deletes, confirming moves only the previewed scope", async ({
  page,
}, info) => {
  const { inbox, rows, applied } = await openInbox(page)
  const open = async () => {
    await inbox.click({ button: "right" })
    await page.getByRole("menuitem", { name: /批量删除邮件/ }).click()
  }
  const dialog = page.getByRole("dialog")
  const confirm = dialog.getByRole("button", { name: /移入已删除/ })
  await open()
  await expect(dialog).toContainText("设计评审")
  await dialog.getByRole("button", { name: "取消" }).click()
  await expect(dialog).toHaveCount(0)
  expect(applied).toEqual([])
  await open()
  await dialog.getByRole("radio", { name: /未读邮件/ }).click()
  await expect(dialog).toContainText("会议邀请")
  await expect(dialog).not.toContainText("设计评审")
  await page.screenshot({ path: info.outputPath("delete-preview.png"), animations: "disabled" })
  await confirm.click()
  await expect(dialog).toHaveCount(0)
  await expect(inbox.locator(".count")).toHaveCount(0)
  await expect(rows).toHaveCount(1)
  await expect(rows).toContainText("设计评审")
  expect(applied).toMatchObject([{ email, folder: "inbox", scope: "unread", token: "会议邀请" }])
  expect(applied[0].permanent).toBeFalsy()
  await folder(page, "已删除").click()
  await expect(rows).toHaveCount(2)
})

test("an arrival invalidates confirmation without automatically retrying deletion", async ({ page }) => {
  const { inbox, arrive, applied } = await openInbox(page)
  await inbox.press("Shift+F10")
  await page.getByRole("menuitem", { name: /批量删除邮件/ }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("radio", { name: /全部邮件/ }).click()
  await expect(dialog).toContainText("设计评审")
  await expect(dialog).toContainText("会议邀请")
  arrive()
  await dialog.getByRole("button", { name: /移入已删除/ }).click()
  await expect(page.getByText(/已变化/)).toBeVisible()
  expect(applied).toMatchObject([{ email, folder: "inbox", scope: "all", token: "设计评审|会议邀请" }])
  await dialog.getByRole("button", { name: "重新预览" }).click()
  await expect(dialog).toContainText("刚收到的邮件")
  expect(applied).toHaveLength(1)
})

test("hiding the sidebar on resize keeps the preview and cancel button available", async ({ page }) => {
  const { inbox, applied } = await openInbox(page)
  await inbox.press("Shift+F10")
  await page.getByRole("menuitem", { name: /批量删除邮件/ }).click()
  const dialog = page.getByRole("dialog")
  await dialog.getByRole("radio", { name: "已读邮件" }).click()
  await expect(dialog).toContainText("设计评审")
  await page.setViewportSize({ width: 390, height: 570 })
  await expect(inbox).toBeHidden()
  await expect(dialog.getByRole("radio", { name: "已读邮件" })).toBeChecked()
  const cancel = dialog.getByRole("button", { name: "取消" })
  await expect(cancel).toBeInViewport()
  await cancel.click()
  await expect(dialog).toHaveCount(0)
  await expect(page.locator(".show-drawer")).toBeEnabled()
  expect(applied).toEqual([])
})

test("empty results disable deletion and interrupted batches show confirmed progress", async ({ page }) => {
  const { inbox, applied, rows, interrupt } = await openInbox(page, true)
  await inbox.click({ button: "right" })
  await page.getByRole("menuitem", { name: /批量删除邮件/ }).click()
  const dialog = page.getByRole("dialog")
  const confirm = dialog.getByRole("button", { name: /移入已删除/ })
  await dialog.getByRole("radio", { name: "未读邮件" }).click()
  await expect(dialog).toContainText("没有已同步的邮件")
  await expect(confirm).toBeDisabled()
  await dialog.getByRole("radio", { name: "已读邮件" }).click()
  await expect(dialog).toContainText("共 2 封")
  interrupt()
  await confirm.click()
  await expect(dialog.getByRole("alert")).toContainText("已处理 1 封邮件")
  await expect(rows).toHaveCount(1)
  await expect(rows).toContainText("会议邀请")
  await expect(confirm).toHaveCount(0)
  await dialog.getByRole("button", { name: "重新预览" }).click()
  await expect(dialog).toContainText("共 1 封")
  expect(applied).toHaveLength(1)
})

test("permanently deleting from inactive Trash requires explicit acknowledgment", async ({ page }, info) => {
  const { inbox, rows, applied } = await openInbox(page)
  const trash = folder(page, "已删除")
  await trash.click({ button: "right" })
  await page.getByRole("menuitem", { name: /彻底删除邮件/ }).click()
  const dialog = page.getByRole("dialog")
  const confirm = dialog.getByRole("button", { name: /确认彻底删除/ })
  await expect(dialog).toContainText("旧周报")
  await expect(confirm).toBeDisabled()
  await page.screenshot({ path: info.outputPath("trash-confirm.png"), animations: "disabled" })
  await dialog.getByRole("checkbox").check()
  await confirm.click()
  await expect(dialog).toHaveCount(0)
  expect(applied).toMatchObject([{ email, folder: "trash", permanent: true, token: "旧周报" }])
  await expect(inbox).toHaveAttribute("aria-current", "page")
  await expect(rows).toHaveCount(2)
})
