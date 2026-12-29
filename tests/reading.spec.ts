import { expect, test, type Page } from "@playwright/test"

const folder = (page: Page, label: string) =>
  page.getByRole("navigation").getByRole("button", { name: new RegExp("^" + label) })
const row = (page: Page) => page.locator(".mail-row").filter({ hasText: "新版首页设计反馈" })
const tool = (page: Page, name: string) =>
  page.getByRole("toolbar", { name: "邮件操作" }).getByRole("button", { name, exact: true })
const item = (page: Page, name: string) => page.getByRole("menuitem", { name, exact: true })
async function enter(page: Page) {
  const state = page.waitForResponse(
    (r) => r.url().endsWith("/omniweb/v1/call") && r.request().postDataJSON().method === "app.state",
  )
  await page.goto("/")
  const { result } = await (await state).json()
  expect(result.accounts.every((a: { local: boolean }) => a.local)).toBe(true)
  if (result.prefs.email !== "lin@example.com") {
    await page.locator(".profile").click()
    await page.locator(".account-menu button").filter({ hasText: "lin@example.com" }).click()
  }
  await folder(page, "收件箱").click()
  await row(page).click()
}
test("read, translate, classify, restore and open a separate reader", async ({ page }, info) => {
  await enter(page)
  await expect(page.getByRole("heading", { name: "新版首页设计反馈" })).toBeVisible()
  await tool(page, "标为未读").click()
  await tool(page, "标为已读").click()
  await expect(tool(page, "标为未读")).toBeEnabled()
  await tool(page, "更多操作").click()
  await expect(item(page, "用这封邮件…")).toBeVisible()
  await page.screenshot({ path: info.outputPath("actions.png"), animations: "disabled" })
  await item(page, "翻译邮件").click()
  await page.getByRole("dialog").getByRole("button", { name: "翻译", exact: true }).click()
  await expect(page.locator(".translated")).toContainText("homepage")
  await tool(page, "翻译邮件").click()
  await page.getByRole("dialog").getByRole("radio", { name: "简体中文" }).click()
  await page.getByRole("dialog").getByRole("button", { name: "取消", exact: true }).click()
  await expect(page.locator(".translated")).toContainText("English")
  await expect(page.locator(".reading")).toContainText("导航和移动端布局")
  const popup = page.waitForEvent("popup")
  await tool(page, "独立窗口").click()
  const separate = await popup
  await expect(separate.locator("body")).toContainText("导航和移动端布局")
  await separate.close()
  for (const [action, next] of [
    ["归入广告邮件", "广告邮件"],
    ["归入订阅", "订阅"],
    ["移回收件箱", "收件箱"],
    ["移入垃圾邮件", "垃圾邮件"],
    ["移回收件箱", "收件箱"],
    ["移入已删除", "已删除"],
    ["移回收件箱", "收件箱"],
  ]) {
    await tool(page, "更多操作").click()
    await item(page, action).click()
    await expect(page.locator(".reading")).toHaveCount(0)
    await expect(row(page)).toHaveCount(0)
    await folder(page, next).click()
    await row(page).click()
  }
  await page.getByRole("button", { name: "取消星标" }).click()
  await page.getByRole("button", { name: "添加星标" }).click()
  await expect(page.getByRole("button", { name: "取消星标" })).toBeVisible()
  expect(await page.pageErrors()).toEqual([])
})
test("reply, forward and reuse an email populate a fresh composer without sending", async ({ page }) => {
  for (const action of ["回复", "转发", "用这封邮件…"]) {
    await enter(page)
    if (action === "用这封邮件…") {
      await tool(page, "更多操作").click()
      await item(page, action).click()
      await page.getByRole("button", { name: "作为新邮件模板" }).click()
    } else await tool(page, action).click()
    await expect(page.locator(".letter-editor")).toContainText("移动端布局")
    await expect(page.locator(".letter-editor blockquote")).toHaveCount(action === "用这封邮件…" ? 0 : 1)
    await expect(page.locator("#to")).toHaveValue(action === "回复" ? "siyuan@example.com" : "")
    await expect(page.locator("#subject")).toHaveValue(
      (action === "回复" ? "Re: " : action === "转发" ? "Fwd: " : "") + "新版首页设计反馈",
    )
  }
})

test("the row menu targets unopened mail, preserves the reader and supports keyboard navigation", async ({
  page,
}, info) => {
  await enter(page)
  const other = page.locator(".mail-row").filter({ hasText: "周五的产品评审会" })
  const menu = page.getByRole("menu", { name: "邮件菜单" })
  const open = async () => {
    await other.click({ button: "right" })
    await expect(menu).toBeInViewport({ ratio: 1 })
  }
  const actions: string[] = []
  page.on("request", (r) => {
    if (r.url().endsWith("/omniweb/v1/call")) actions.push(r.postDataJSON().method)
  })
  await open()
  await expect(page.locator(".reading h2")).toHaveText("新版首页设计反馈")
  const appearance = () =>
    menu.evaluate((panel) => {
      const { backgroundImage, boxShadow, borderRadius } = getComputedStyle(panel)
      const item = getComputedStyle(panel.querySelector('[role="menuitem"]')!)
      return { backgroundImage, boxShadow, borderRadius, font: item.font, padding: item.padding }
    })
  const rowStyle = await appearance()
  expect(rowStyle.boxShadow).not.toBe("none")
  await item(page, "回复全部").hover()
  await page.screenshot({ path: info.outputPath("row-menu.png"), animations: "disabled" })
  await page.keyboard.press("Escape")
  await expect(menu).toHaveCount(0)
  await expect(other).toBeFocused()
  await tool(page, "更多操作").click()
  await expect(item(page, "翻译邮件")).toBeVisible()
  expect(await appearance()).toEqual(rowStyle)
  await page.keyboard.press("Escape")
  await expect(menu).toHaveCount(0)
  await other.press("Shift+F10")
  await expect(item(page, "回复")).toBeFocused()
  await page.keyboard.press("ArrowDown")
  await expect(item(page, "回复全部")).toBeFocused()
  await page.locator(".reading h2").click()
  await expect(menu).toHaveCount(0)
  expect(actions).not.toContain("mail.read")
  expect(actions).not.toContain("mail.action")

  await open()
  await item(page, "置顶").click()
  await expect(page.locator(".mail-row").first()).toContainText("周五的产品评审会")
  await open()
  await item(page, "取消置顶").click()
  await expect(page.locator(".mail-row").first()).toContainText("新版首页设计反馈")
  const unread = await other.evaluate((el) => el.classList.contains("unread"))
  for (const read of [unread, !unread]) {
    await open()
    await item(page, read ? "标为已读" : "标为未读").click()
    await expect(other).toHaveClass(read ? "mail-row" : "mail-row unread")
  }
  await open()
  await item(page, "标为红旗").click()
  await expect(other.locator(".lucide-star")).toHaveCount(1)
  await open()
  await item(page, "取消红旗").click()
  await expect(other.locator(".lucide-star")).toHaveCount(0)
  await open()
  const download = page.waitForEvent("download")
  await item(page, "导出邮件").click()
  const file = await download
  expect(file.suggestedFilename()).toMatch(/\.eml$/)
  expect(await file.failure()).toBeNull()
  await open()
  const popup = page.waitForEvent("popup")
  await item(page, "独立窗口打开").click()
  const view = await popup
  await expect(view.locator("body")).toContainText("交互原型")
  await view.close()
  await open()
  await item(page, "删除邮件").click()
  await expect(other).toHaveCount(0)
  await expect(page.locator(".reading h2")).toHaveText("新版首页设计反馈")
  await folder(page, "已删除").click()
  await open()
  await expect(item(page, "删除邮件")).toHaveCount(0)
  await item(page, "移回普通收件箱").click()
  await expect(other).toHaveCount(0)
  expect(await page.pageErrors()).toEqual([])
})

test("the dark English row menu follows pointer focus and scrolls within a short window", async ({
  page,
}, info) => {
  const actions: string[] = []
  await page.route("**/omniweb/v1/call", async (route) => {
    const { method } = route.request().postDataJSON()
    if (method === "mail.read" || method === "mail.action") {
      actions.push(method)
      return route.abort()
    }
    if (method !== "app.state") return route.continue()
    const response = await route.fetch()
    const json = await response.json()
    Object.assign(json.result.prefs, {
      email: "lin@example.com",
      language: "en",
      dark: true,
      glaze: "celadon",
    })
    return route.fulfill({ response, json })
  })
  await page.goto("/")
  await folder(page, "Inbox").click()
  const target = row(page)
  const menu = page.getByRole("menu", { name: "Message menu" })
  await target.click({ button: "right" })
  await expect(menu).toHaveCSS("color-scheme", "dark")
  await expect(menu).toBeInViewport({ ratio: 1 })
  await item(page, "Reply all").hover()
  await expect(item(page, "Reply all")).toBeFocused()
  await page.screenshot({ path: info.outputPath("row-menu-dark-en.png"), animations: "disabled" })
  await page.keyboard.press("ArrowDown")
  await expect(item(page, "Forward")).toBeFocused()
  await page.keyboard.press("Escape")
  await expect(target).toBeFocused()

  await page.setViewportSize({ width: 960, height: 320 })
  await target.press("Shift+F10")
  await expect(menu).toBeInViewport({ ratio: 1 })
  await expect(item(page, "Reply")).toBeFocused()
  await page.keyboard.press("End")
  const last = menu.getByRole("menuitem").last()
  await expect(last).toBeFocused()
  await expect(last).toBeInViewport({ ratio: 1 })
  expect(await menu.evaluate((el) => el.scrollTop > 0 && el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.keyboard.press("Escape")
  await expect(target).toBeFocused()
  await expect(page.locator(".reading")).toHaveCount(0)
  expect(actions).toEqual([])
})

test("reply all reads the right-clicked row and removes duplicates, self and blind recipients", async ({
  page,
}) => {
  await enter(page)
  await page.route("**/omniweb/v1/call", async (route) => {
    const { method, params, id } = route.request().postDataJSON()
    if (method !== "mail.read") return route.continue()
    expect(params).toMatchObject({ id: "in-1", peek: true })
    const message = {
      ...params,
      subject: "周五的产品评审会",
      from: "xia@example.com",
      to: "lin@example.com, team@example.org",
      cc: "TEAM@example.org, xia@example.com, editor@example.org",
      bcc: "private@example.org",
      body: "Meeting details",
      date: new Date().toISOString(),
    }
    await route.fulfill({ json: { v: 1, id, result: { messages: [message], error: "" } } })
  })
  await page.locator(".mail-row").filter({ hasText: "周五的产品评审会" }).click({ button: "right" })
  await item(page, "回复全部").click()
  await expect(page.locator("#to")).toHaveValue("xia@example.com")
  await expect(page.getByLabel("抄送", { exact: true })).toHaveValue("team@example.org, editor@example.org")
  await expect(page.getByLabel("密送", { exact: true })).toHaveValue("")
  await expect(page.locator(".letter-editor blockquote")).toContainText("Meeting details")
})

test("the row menu fits a narrow window and opens drafts in the composer", async ({ page }) => {
  await enter(page)
  await folder(page, "草稿箱").click()
  await page.setViewportSize({ width: 390, height: 520 })
  const draft = page.locator(".mail-row").filter({ hasText: "确认下周的项目排期" }).first()
  await draft.click({ button: "right", position: { x: 285, y: 60 } })
  await expect(page.getByRole("menu", { name: "邮件菜单" })).toBeInViewport({ ratio: 1 })
  await expect(item(page, "回复")).toHaveCount(0)
  await item(page, "编辑草稿").click()
  await expect(page.locator("#subject")).toHaveValue("确认下周的项目排期")
  await expect(page.locator(".letter-editor")).toContainText("排期")
})
