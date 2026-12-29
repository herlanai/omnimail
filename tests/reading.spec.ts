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

async function createFolder(page: Page, name: string) {
  await page.getByRole("navigation").getByRole("button", { name: "新建文件夹" }).click()
  const create = page.getByRole("dialog", { name: "新建文件夹" })
  await create.getByRole("textbox", { name: "文件夹名称" }).fill(name)
  await create.getByRole("button", { name: "创建", exact: true }).click()
  await expect(folder(page, name)).toBeVisible()
}

async function openFolderMenu(page: Page, name: string, trigger: "right" | "more" = "right") {
  if (trigger === "more") {
    await folder(page, name).hover()
    await page.getByRole("button", { name: "管理文件夹 " + name }).click()
  } else await folder(page, name).click({ button: "right" })
  const menu = page.getByRole("menu", { name: "文件夹菜单" })
  await expect(menu).toBeInViewport({ ratio: 1 })
  return menu
}

async function manageRules(page: Page, name: string, trigger: "right" | "more" = "right") {
  await openFolderMenu(page, name, trigger)
  await item(page, "管理规则").click()
  const dialog = page.getByRole("dialog", { name: "管理规则" })
  await expect(dialog).toBeVisible()
  return dialog
}

async function deleteFolder(page: Page, name: string) {
  await openFolderMenu(page, name)
  await item(page, "删除文件夹").click()
  const dialog = page.getByRole("dialog", { name: "删除文件夹" })
  await expect(dialog).toContainText(name)
  await dialog.getByRole("button", { name: "确认删除" }).click()
  await expect(dialog).toHaveCount(0)
  await expect(folder(page, name)).toHaveCount(0)
}

test("custom folders support single moves, previewed keyword rules and safe deletion", async ({
  page,
}, info) => {
  await enter(page)
  const name = "项目资料"
  const inbox = folder(page, "收件箱")
  const custom = folder(page, name)
  const moveItem = page.getByRole("menuitem", { name: /移动到文件夹/ })
  const move = page.getByRole("dialog", { name: "移动到文件夹" })
  const destination = move.getByRole("combobox", { name: "目标文件夹" })
  const apply = move.getByRole("button", { name: "移动", exact: true })
  const rows = page.locator(".mail-row")
  const meeting = rows.filter({ hasText: "周五的产品评审会" })
  const plan = rows.filter({ hasText: "下周的工作安排" })

  await createFolder(page, name)
  await inbox.click()
  await row(page).click({ button: "right" })
  await moveItem.click()
  await destination.selectOption({ label: name })
  await apply.click()
  await expect(move).toHaveCount(0)
  await expect(row(page)).toHaveCount(0)
  await expect(meeting).toBeVisible()

  await page.reload()
  await custom.click()
  await expect(rows).toHaveCount(1)
  await row(page).click()
  await expect(page.locator(".reading")).toContainText("导航和移动端布局")
  await tool(page, "更多操作").click()
  await moveItem.click()
  await destination.selectOption({ label: "收件箱" })
  await apply.click()
  await expect(move).toHaveCount(0)
  await expect(rows).toHaveCount(0)
  await inbox.click()
  await expect(row(page)).toBeVisible()

  // One match in the subject and another only in the preview. The reader
  // should stay on the other message throughout this move.
  await row(page).click()
  await meeting.click({ button: "right" })
  await expect(moveItem).toBeVisible()
  await page.screenshot({ path: info.outputPath("folder-menu.png"), animations: "disabled" })
  await moveItem.click()
  await destination.selectOption({ label: name })
  await move.getByRole("radio", { name: "关键词" }).check()
  await move.getByRole("textbox", { name: "关键词" }).fill("评审")
  await move.getByRole("checkbox", { name: "对新邮件自动应用" }).check()
  await move.getByRole("button", { name: "预览匹配" }).click()
  await expect(move).toContainText("周五的产品评审会")
  await expect(move).toContainText("下周的工作安排")
  await page.screenshot({ path: info.outputPath("folder-rule-preview.png"), animations: "disabled" })
  await move.getByRole("button", { name: /移动.*2.*封/ }).click()
  await expect(move).toHaveCount(0)
  await expect(meeting).toHaveCount(0)
  await expect(plan).toHaveCount(0)
  await expect(page.locator(".reading h2")).toHaveText("新版首页设计反馈")
  await expect(row(page)).toBeVisible()
  await custom.click()
  await expect(rows).toHaveCount(2)
  await expect(meeting).toBeVisible()
  await expect(plan).toBeVisible()

  const manage = await manageRules(page, name, "more")
  await expect(manage).toContainText("评审")
  await manage.getByRole("button", { name: "完成" }).click()
  await deleteFolder(page, name)
  await expect(inbox).toHaveAttribute("aria-current", "page")
  await expect(meeting).toBeVisible()
  await expect(plan).toBeVisible()
  expect(await page.pageErrors()).toEqual([])
})

test("a folder created while moving stays selected and keeps its mail after removing a rule", async ({
  page,
}, info) => {
  await enter(page)
  const name = "客户来信"
  const renamed = "设计反馈归档"
  const sender = "siyuan@example.com"
  const move = page.getByRole("dialog", { name: "移动到文件夹" })
  await row(page).click({ button: "right" })
  await page.getByRole("menuitem", { name: /移动到文件夹/ }).click()
  await move.getByRole("button", { name: "新建文件夹" }).click()
  const create = page.getByRole("dialog", { name: "新建文件夹" })
  await create.getByRole("textbox", { name: "文件夹名称" }).fill(name)
  await create.getByRole("button", { name: "创建", exact: true }).click()
  const destination = move.getByRole("combobox", { name: "目标文件夹" })
  await expect(destination.locator("option:checked")).toHaveText(name)

  const preview = move.getByRole("button", { name: "预览匹配" })
  await move.getByRole("radio", { name: "相同主题" }).check()
  await preview.click()
  await expect(move.getByRole("status")).toContainText("新版首页设计反馈")
  await move.getByRole("radio", { name: "相同发件人" }).check()
  await expect(move.getByRole("status")).toHaveCount(0)
  await move.getByRole("checkbox", { name: "对新邮件自动应用" }).check()
  await preview.click()
  await expect(move.getByRole("status")).toContainText(sender)
  await move.getByRole("button", { name: /移动.*1.*封/ }).click()
  await expect(move).toHaveCount(0)
  await expect(row(page)).toHaveCount(0)

  await folder(page, name).click()
  await expect(row(page)).toBeVisible()
  await openFolderMenu(page, name)
  await item(page, "编辑文件夹").click()
  const edit = page.getByRole("dialog", { name: "编辑文件夹" })
  const field = edit.getByRole("textbox", { name: "文件夹名称" })
  await expect(field).toHaveValue(name)
  await field.fill(renamed)
  await edit.getByRole("button", { name: "保存", exact: true }).click()
  const archive = folder(page, renamed)
  await expect(archive).toHaveAttribute("aria-current", "page")
  const manage = await manageRules(page, renamed)
  const remove = manage.getByRole("button", { name: "移除规则 " + sender })
  await expect(remove).toBeVisible()
  await page.screenshot({ path: info.outputPath("folder-manage.png"), animations: "disabled" })
  await remove.click()
  await expect(remove).toHaveCount(0)
  await manage.getByRole("button", { name: "完成" }).click()

  await page.reload()
  await archive.click()
  await row(page).click()
  await expect(page.locator(".reading")).toContainText("导航和移动端布局")
  await manageRules(page, renamed)
  await expect(remove).toHaveCount(0)
  await manage.getByRole("button", { name: "完成" }).click()
  await deleteFolder(page, renamed)
  await folder(page, "收件箱").click()
  await expect(row(page)).toBeVisible()
})

test("an empty keyword preview can save a future rule in a narrow window", async ({ page }) => {
  await enter(page)
  const name = "季度报表"
  const keyword = "Quarterly finance report"
  await row(page).press("Shift+F10")
  await page.getByRole("menuitem", { name: /移动到文件夹/ }).click()
  const move = page.getByRole("dialog", { name: "移动到文件夹" })
  await page.setViewportSize({ width: 360, height: 540 })
  await move.getByRole("button", { name: "新建文件夹" }).click()
  const create = page.getByRole("dialog", { name: "新建文件夹" })
  await create.getByRole("textbox").fill(name)
  await create.getByRole("button", { name: "创建", exact: true }).click()
  await move.getByRole("radio", { name: "关键词" }).check()
  await move.getByRole("textbox").fill(keyword)
  await move.getByRole("button", { name: "预览匹配" }).click()
  await expect(move.getByRole("status")).toContainText("匹配到 0 封邮件")
  const save = move.getByRole("button", { name: "保存规则" })
  await expect(save).toBeDisabled()
  await move.getByRole("checkbox").check()
  expect(await move.locator(".ce-modal-body").evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  await save.click()
  await expect(move).toHaveCount(0)
  await page.setViewportSize({ width: 1280, height: 820 })
  await expect(row(page)).toBeVisible()
  const manage = await manageRules(page, name)
  await expect(manage).toContainText(keyword)
  await manage.getByRole("button", { name: "完成" }).click()
  await deleteFolder(page, name)
})

test("dragging custom folders between fixed mail folders preserves selection and order", async ({
  page,
}, info) => {
  await enter(page)
  const design = "设计项目"
  const clients = "客户往来"
  const nav = page.getByRole("navigation", { name: "邮箱文件夹" })
  const rows = nav.locator(".nav-row")
  const fixed = ["收件箱", "星标邮件", "草稿箱", "已发送", "订阅", "广告邮件", "垃圾邮件", "已删除"]
  const order = (...names: string[]) => expect(rows).toHaveText(names.map((name) => new RegExp("^" + name)))
  for (const name of [design, clients]) await createFolder(page, name)
  await order(...fixed, design, clients)
  await expect(nav.locator('.nav-row[draggable="true"]')).toHaveText([design, clients])

  async function drag(source: string, target: string, half: "upper" | "lower") {
    const from = folder(page, source)
    const to = folder(page, target)
    await expect(from).toHaveJSProperty("draggable", true)
    await expect(from).toBeInViewport({ ratio: 1 })
    await expect(to).toBeInViewport({ ratio: 1 })
    const start = (await from.boundingBox())!
    const end = (await to.boundingBox())!
    const x = start.x + start.width / 2
    const y = start.y + start.height / 2
    const dropY = end.y + end.height * (half === "upper" ? 0.25 : 0.75)
    await page.mouse.move(x, y)
    await page.mouse.down()
    await page.mouse.move(x + 10, y, { steps: 4 })
    await page.mouse.move(x, dropY, { steps: 16 })
    await page.mouse.move(x + 1, dropY)
    await page.mouse.up()
  }

  await drag(clients, "草稿箱", "upper")
  await order("收件箱", "星标邮件", clients, ...fixed.slice(2), design)
  await drag(design, clients, "lower")
  await order("收件箱", "星标邮件", clients, design, ...fixed.slice(2))
  await expect(folder(page, "收件箱")).toHaveAttribute("aria-current", "page")
  await expect(page.locator(".reading h2")).toHaveText("新版首页设计反馈")

  await folder(page, design).click()
  await drag(clients, "已发送", "lower")
  await order("收件箱", "星标邮件", design, "草稿箱", "已发送", clients, ...fixed.slice(4))
  await drag(design, "收件箱", "upper")
  const finalOrder = ["收件箱", design, "星标邮件", "草稿箱", "已发送", clients, ...fixed.slice(4)]
  await order(...finalOrder)
  await expect(folder(page, design)).toHaveAttribute("aria-current", "page")
  await page.reload()
  await order(...finalOrder)
  await folder(page, "收件箱").click()
  await row(page).click()
  await expect(page.locator(".reading h2")).toHaveText("新版首页设计反馈")
  await page.screenshot({ path: info.outputPath("folder-order.png"), animations: "disabled" })

  const active = folder(page, design)
  await active.focus()
  await page.keyboard.press("Alt+ArrowUp")
  await order(...finalOrder)
  await page.keyboard.press("Alt+ArrowDown")
  await order("收件箱", "星标邮件", design, "草稿箱", "已发送", clients, ...fixed.slice(4))
  await expect(active).toBeFocused()
  await page.keyboard.press("Alt+ArrowUp")
  await order(...finalOrder)

  for (const name of [design, clients]) await deleteFolder(page, name)
  await order(...fixed)
  expect(await page.pageErrors()).toEqual([])
})

test("marking an inactive folder as read preserves the inbox selection and other unread mail", async ({
  page,
}, info) => {
  await enter(page)
  const name = "评审会议"
  const inbox = folder(page, "收件箱")
  const custom = folder(page, name)
  const rows = page.locator(".mail-row")
  const subjects = ["周五的产品评审会", "下周的工作安排", "字体授权确认"]
  const [meeting, plan, other] = subjects.map((subject) => rows.filter({ hasText: subject }))
  const original = new Map<string, boolean>()
  async function setUnread(subject: string, unread: boolean) {
    const message = rows.filter({ hasText: subject })
    await expect(message).toBeVisible()
    const current = await message.evaluate((el) => el.classList.contains("unread"))
    if (!original.has(subject)) original.set(subject, current)
    if (current === unread) return
    await message.click({ button: "right" })
    await item(page, unread ? "标为未读" : "标为已读").click()
    await expect(message).toHaveClass(unread ? "mail-row unread" : "mail-row")
  }
  await createFolder(page, name)
  for (const subject of subjects) await setUnread(subject, true)
  await meeting.click({ button: "right" })
  await page.getByRole("menuitem", { name: /移动到文件夹/ }).click()
  const move = page.getByRole("dialog", { name: "移动到文件夹" })
  await move.getByRole("combobox", { name: "目标文件夹" }).selectOption({ label: name })
  await move.getByRole("radio", { name: "关键词" }).check()
  await move.getByRole("textbox", { name: "关键词" }).fill("评审")
  await move.getByRole("button", { name: "预览匹配" }).click()
  await move.getByRole("button", { name: /移动.*2.*封/ }).click()
  await expect(move).toHaveCount(0)
  await expect(custom.locator(".count")).toHaveText("2")
  await expect(meeting).toHaveCount(0)
  await expect(plan).toHaveCount(0)
  const remaining = await page.locator(".mail-row.unread").count()
  await expect(inbox.locator(".count")).toHaveText(String(remaining))

  await expect(page.locator(".notice")).toHaveCount(1)
  await page.getByRole("button", { name: "关闭提示" }).click()
  const menu = await openFolderMenu(page, name)
  for (const label of ["编辑文件夹", "管理规则", "全部标为已读", "删除文件夹"]) {
    await expect(menu.getByRole("menuitem", { name: label, exact: true })).toBeEnabled()
  }
  await expect(item(page, "全部标为已读")).toContainText("2")
  await expect(inbox).toHaveAttribute("aria-current", "page")
  await item(page, "管理规则").hover()
  await expect(item(page, "管理规则")).toBeFocused()
  await page.screenshot({ path: info.outputPath("folder-context-menu.png"), animations: "disabled" })
  await item(page, "全部标为已读").click()
  await expect(menu).toHaveCount(0)
  await expect(custom.locator(".count")).toHaveCount(0)
  await expect(inbox.locator(".count")).toHaveText(String(remaining))
  await expect(inbox).toHaveAttribute("aria-current", "page")
  await expect(page.locator(".reading h2")).toHaveText("新版首页设计反馈")
  await expect(other).toHaveClass(/unread/)
  await openFolderMenu(page, name, "more")
  await expect(item(page, "全部标为已读")).toBeDisabled()
  await page.keyboard.press("Escape")
  await custom.press("Shift+F10")
  await expect(item(page, "编辑文件夹")).toBeFocused()
  await page.keyboard.press("ArrowDown")
  await expect(item(page, "管理规则")).toBeFocused()
  await page.keyboard.press("ArrowDown")
  await expect(item(page, "删除文件夹")).toBeFocused()
  await page.keyboard.press("Escape")
  await expect(custom).toBeFocused()
  await custom.click()
  await expect(rows).toHaveCount(2)
  await expect(meeting).toHaveClass("mail-row")
  await expect(plan).toHaveClass("mail-row")

  // When the folder is already open, the visible unread dot also disappears.
  await setUnread(subjects[0], true)
  await expect(custom.locator(".count")).toHaveText("1")
  await openFolderMenu(page, name)
  await item(page, "全部标为已读").click()
  await expect(custom.locator(".count")).toHaveCount(0)
  await expect(meeting).toHaveClass("mail-row")
  await expect(custom).toHaveAttribute("aria-current", "page")
  await deleteFolder(page, name)
  await expect(other).toHaveClass(/unread/)
  for (const [subject, unread] of original) await setUnread(subject, unread)
  expect(await page.pageErrors()).toEqual([])
})

test("the rules dialog adds and edits rules persistently without moving existing mail", async ({
  page,
}, info) => {
  await enter(page)
  const name = "设计往来"
  await createFolder(page, name)
  const rules = await manageRules(page, name, "more")
  const type = rules.getByRole("combobox", { name: "规则类型" })
  const value = rules.getByRole("textbox", { name: "规则内容" })
  const save = rules.getByRole("button", { name: "保存规则" })
  const done = rules.getByRole("button", { name: "完成" })
  const edit = (text: string) => rules.getByRole("button", { name: "编辑规则 " + text, exact: true })
  const sender = "siyuan@example.com"
  const subject = "新版首页设计反馈"
  await rules.getByRole("button", { name: "添加规则" }).click()
  await type.selectOption({ label: "发件人" })
  await value.fill("missing-address")
  await save.click()
  await expect(rules.getByRole("alert")).toContainText("发件人邮箱地址")
  await value.fill(sender)
  await save.click()
  await edit(sender).click()
  await expect(value).toHaveValue(sender)
  await type.selectOption({ label: "主题" })
  await value.fill(subject)
  await save.click()
  await expect(edit(subject)).toBeVisible()
  await expect(edit(sender)).toHaveCount(0)
  await rules.getByRole("button", { name: "添加规则" }).click()
  await type.selectOption({ label: "关键词" })
  await value.fill("交互原型")
  await save.click()
  await expect(edit("交互原型")).toBeVisible()
  await page.screenshot({ path: info.outputPath("folder-rules.png"), animations: "disabled" })
  await done.click()
  await expect(row(page)).toBeVisible()

  await page.reload()
  await manageRules(page, name)
  await expect(edit(sender)).toHaveCount(0)
  await expect(edit("交互原型")).toBeVisible()
  await edit(subject).click()
  await expect(type.locator("option:checked")).toHaveText("主题")
  await expect(value).toHaveValue(subject)
  await type.selectOption({ label: "关键词" })
  await value.fill("交互原型")
  await save.click()
  await expect(rules.getByRole("alert")).toContainText("该移动规则已存在")
  await rules.getByRole("button", { name: "取消", exact: true }).click()
  await done.click()
  await folder(page, "收件箱").click()
  await expect(row(page)).toBeVisible()
  await expect(page.locator(".mail-row").filter({ hasText: "周五的产品评审会" })).toBeVisible()
  await deleteFolder(page, name)
  expect(await page.pageErrors()).toEqual([])
})

test("folder, message and reader menus share the same CeraUI surface and rows", async ({ page }, info) => {
  await enter(page)
  const name = "域名"
  await createFolder(page, name)
  await page.getByRole("button", { name: "关闭提示" }).click()
  async function appearance() {
    const menu = page.getByRole("menu")
    await expect(menu).toHaveClass(/ce-popup/)
    await expect(menu).toBeInViewport({ ratio: 1 })
    const first = menu.getByRole("menuitem").first()
    await first.hover()
    await expect(first).toBeFocused()
    return menu.evaluate((panel) => {
      const surface = getComputedStyle(panel)
      const row = panel.querySelector('[role="menuitem"]')!
      const item = getComputedStyle(row)
      const icon = getComputedStyle(row.querySelector("svg")!)
      return {
        background: surface.backgroundImage,
        shadow: surface.boxShadow,
        radius: surface.borderRadius,
        inset: surface.padding,
        separator: getComputedStyle(panel.querySelector("hr")!).margin,
        font: item.font,
        padding: item.padding,
        gap: item.gap,
        rowRadius: item.borderRadius,
        hover: item.backgroundImage,
        bevel: item.boxShadow,
        iconColor: icon.color,
        iconWidth: icon.width,
        destructive: getComputedStyle(panel.querySelector("[data-destructive]")!).color,
      }
    })
  }
  await row(page).click({ button: "right" })
  const style = await appearance()
  expect(style.shadow).not.toBe("none")
  expect(style.bevel).not.toBe("none")
  await page.screenshot({ path: info.outputPath("message-menu.png"), animations: "disabled" })
  await page.keyboard.press("Escape")
  await openFolderMenu(page, name)
  expect(await appearance()).toEqual(style)
  await page.screenshot({ path: info.outputPath("folder-menu.png"), animations: "disabled" })
  await page.keyboard.press("Escape")
  await openFolderMenu(page, name, "more")
  expect(await appearance()).toEqual(style)
  await page.keyboard.press("Escape")
  await tool(page, "更多操作").click()
  expect(await appearance()).toEqual(style)
  await page.keyboard.press("Escape")
  await deleteFolder(page, name)
})

test("the folder menu covers scrolling message text and intercepts clicks over it", async ({
  page,
}, info) => {
  await page.setViewportSize({ width: 1280, height: 550 })
  await enter(page)
  const name = "订单"
  await createFolder(page, name)
  await page.getByRole("button", { name: "关闭提示" }).click()
  await page.locator(".mail-rows").evaluate((list) => (list.scrollTop = 94))
  for (const trigger of ["right", "more"] as const) {
    const menu = await openFolderMenu(page, name, trigger)
    await expect(page.locator(".sidebar-scroll .mail-context")).toHaveCount(0)
    const { clip, hits } = await menu.evaluate((panel) => {
      panel.getAnimations().forEach((animation) => animation.finish())
      const { x, y, width, height } = panel.getBoundingClientRect()
      // Exclude the rounded corners and shadow. At least one subject must run under the menu.
      const clip = { x: x + 20, y: y + 20, width: width - 40, height: height - 40 }
      const hits = []
      for (const subject of document.querySelectorAll(".mail-summary b")) {
        const box = subject.getBoundingClientRect()
        const left = box.left + 6
        const top = box.top + box.height / 2
        if (left < clip.x || left >= clip.x + clip.width || top < clip.y || top >= clip.y + clip.height)
          continue
        hits.push(panel.contains(document.elementFromPoint(left, top)))
      }
      return { clip, hits }
    })
    expect(hits.length).toBeGreaterThan(0)
    expect(hits.every(Boolean)).toBe(true)
    await page.screenshot({ path: info.outputPath(`overlap-${trigger}.png`), animations: "disabled" })
    // A compositor can draw through the panel even when hit testing is correct.
    const visible = await page.screenshot({ clip, animations: "disabled" })
    const hidden = await page.screenshot({
      clip,
      animations: "disabled",
      style: ".message-list { visibility: hidden }",
    })
    expect(visible.equals(hidden)).toBe(true)
    await page.keyboard.press("Escape")
  }
  await deleteFolder(page, name)
})

test("dark folder and message menus keep the same theme and fit a short window", async ({ page }, info) => {
  await page.route("**/omniweb/v1/call", async (route) => {
    if (route.request().postDataJSON().method !== "app.state") return route.continue()
    const response = await route.fetch()
    const json = await response.json()
    const email = "lin@example.com"
    Object.assign(json.result.prefs, { email, language: "en", dark: true, glaze: "celadon" })
    const account = json.result.accounts.find((a: { email: string }) => a.email === email)
    account.folders = [{ id: "custom-projects", name: "Projects", unread: 31, after: "inbox" }]
    return route.fulfill({ response, json })
  })
  await page.goto("/")
  await folder(page, "Inbox").click()
  const projects = folder(page, "Projects")
  const menu = page.getByRole("menu")
  await projects.click({ button: "right" })
  await expect(menu).toHaveCSS("color-scheme", "dark")
  await item(page, "Manage rules").hover()
  await expect(item(page, "Manage rules")).toBeFocused()
  await expect(item(page, "Mark all as read")).toContainText("31")
  const colors = () => menu.evaluate((el) => [getComputedStyle(el).background, getComputedStyle(el).color])
  const theme = await colors()
  await page.screenshot({ path: info.outputPath("folder-dark.png"), animations: "disabled" })
  await page.keyboard.press("ArrowDown")
  await expect(item(page, "Mark all as read")).toBeFocused()
  await page.keyboard.press("Escape")
  await expect(projects).toBeFocused()

  await page.setViewportSize({ width: 960, height: 320 })
  const target = row(page)
  await target.press("Shift+F10")
  await expect(menu).toBeInViewport({ ratio: 1 })
  await expect(item(page, "Reply")).toBeFocused()
  expect(await colors()).toEqual(theme)
  await page.keyboard.press("End")
  const last = menu.getByRole("menuitem").last()
  await expect(last).toBeFocused()
  await expect(last).toBeInViewport({ ratio: 1 })
  expect(await menu.evaluate((el) => el.scrollTop > 0 && el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.keyboard.press("Escape")
  await expect(target).toBeFocused()
  await expect(page.locator(".reading")).toHaveCount(0)
})
