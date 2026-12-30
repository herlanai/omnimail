import { expect, test, type Locator, type Page } from "@playwright/test"

const button = (page: Page, name: string) => page.getByRole("button", { name, exact: true })
const event = (page: Page, title: string) => page.locator(".agenda-event").filter({ hasText: title })

function timeFields(editor: Locator, name: string) {
  const group = editor.getByRole("group", { name, exact: true })
  return {
    hours: group.getByRole("spinbutton", { name: /小时|Hours/ }),
    minutes: group.getByRole("spinbutton", { name: /分钟|Minutes/ }),
  }
}

// Only pin the demo account and locale. The host owns the mail, calendar and links.
async function demo(page: Page, en = false) {
  await page.route("**/omniweb/v1/call", async (route) => {
    if (route.request().postDataJSON().method !== "app.state") return route.continue()
    const response = await route.fetch()
    const json = await response.json()
    Object.assign(json.result.prefs, {
      email: "lin@example.com",
      language: en ? "en" : "zh",
      glaze: "ivory",
      dark: en,
    })
    await route.fulfill({ response, json })
  })
  await page.goto("/")
}

async function removeEvent(page: Page, title: string) {
  const row = event(page, title)
  await row.click()
  await button(page, "删除日程").click()
  await button(page, "确认删除").click()
  await expect(page.getByRole("dialog")).toBeHidden()
  await expect(row).toHaveCount(0)
}

test("a suggested meeting needs confirmation, stays linked after edits and reopens its email", async ({
  page,
}, info) => {
  const subject = "周五的产品评审会"
  const title = "交互原型评审"
  const openMail = async () => {
    await page
      .getByRole("navigation")
      .getByRole("button", { name: /^收件箱/ })
      .click()
    await page.locator(".mail-row").filter({ hasText: subject }).click()
  }
  // The host seeds this message two hours ago. Keep its Friday afternoon
  // in the future even when running on Friday night or early Saturday.
  await page.clock.setFixedTime(new Date(Date.now() - 24 * 60 * 60 * 1000))
  await demo(page)
  await openMail()
  const add = button(page, "加入日程")
  const create = page.getByRole("dialog", { name: "新建日程" })
  await expect(add).toBeInViewport()
  await page.screenshot({ path: info.outputPath("mail-suggestion.png"), animations: "disabled" })
  await add.click()
  await expect(create.getByLabel("标题")).toHaveValue(subject)
  const suggested = timeFields(create, "开始时间")
  await expect(suggested.hours).toHaveValue("15")
  await expect(suggested.minutes).toHaveValue("00")
  await page.keyboard.press("Escape")
  await button(page, "忽略建议").click()
  await expect(add).toBeHidden()
  await page.getByRole("toolbar", { name: "邮件操作" }).getByRole("button", { name: "添加到日历" }).click()
  await create.getByLabel("地点").fill("三号会议室")
  await create.getByLabel("备注").fill("带上最新版本")
  await create.getByRole("button", { name: "保存", exact: true }).click()

  const view = button(page, "查看日程")
  await view.click()
  await expect(event(page, subject)).toHaveAttribute("aria-current", "true")
  await event(page, subject).click()
  const edit = page.getByRole("dialog", { name: "编辑日程" })
  await expect(edit.getByLabel("地点")).toHaveValue("三号会议室")
  await edit.getByLabel("标题").fill(title)
  const start = timeFields(edit, "开始时间")
  const end = timeFields(edit, "结束时间")
  for (const [field, value] of [
    [start.hours, "14"],
    [start.minutes, "25"],
    [end.hours, "15"],
    [end.minutes, "34"],
  ] as const) {
    await field.click()
    await field.pressSequentially(value)
    await expect(field).toHaveValue(value)
  }
  await edit.getByRole("group", { name: "结束时间" }).getByRole("button", { name: "增加分钟" }).click()
  await expect(end.minutes).toHaveValue("35")
  await page.screenshot({ path: info.outputPath("calendar-editor.png"), animations: "disabled" })
  await edit.getByRole("button", { name: "保存", exact: true }).click()
  await expect(event(page, title)).toBeVisible()

  await page.reload()
  await openMail()
  await expect(view).toBeVisible()
  await expect(add).toBeHidden()
  await view.click()
  await expect(event(page, title)).toBeInViewport()
  await event(page, title).click()
  await expect(start.hours).toHaveValue("14")
  await expect(start.minutes).toHaveValue("25")
  await expect(end.hours).toHaveValue("15")
  await expect(end.minutes).toHaveValue("35")
  await edit.getByRole("button", { name: "取消" }).click()
  await page.screenshot({ path: info.outputPath("calendar-linked.png"), animations: "disabled" })
  await button(page, "打开原邮件").click()
  await expect(page.locator(".reading h2")).toHaveText(subject)
  await expect(page.getByRole("article", { name: "邮件正文" })).toContainText("交互原型")
  await view.click()
  await removeEvent(page, title)
  await page.reload()
  await openMail()
  await expect(add).toBeVisible()
  await expect(view).toHaveCount(0)
})

test("desktop month and week views keep a compact centered card and visible navigation", async ({
  page,
}, info) => {
  await page.setViewportSize({ width: 1280, height: 820 })
  await page.clock.setFixedTime(new Date(2026, 11, 30, 9))
  await demo(page)
  await button(page, "日历").click()
  const pane = page.locator(".calendar-page")
  const card = pane.locator(".calendar-card")
  const grid = pane.locator(".ce-cal-grid")
  async function checkLayout() {
    await expect(grid).toBeInViewport({ ratio: 0.99 })
    await expect(button(page, "添加日程")).toBeInViewport({ ratio: 0.99 })
    await expect(pane.locator(".calendar-nav")).toBeInViewport({ ratio: 0.99 })
    const available = (await pane.boundingBox())!
    const bounds = (await card.boundingBox())!
    expect(bounds.width).toBeLessThanOrEqual(500)
    expect(bounds.x + bounds.width / 2).toBeCloseTo(available.x + available.width / 2, 0)
    expect(await pane.evaluate((el) => el.scrollWidth - el.clientWidth)).toBe(0)
    return bounds.width
  }
  await expect(grid.getByRole("button")).toHaveCount(35)
  const monthWidth = await checkLayout()
  expect(monthWidth).toBeGreaterThan(400)
  await page.screenshot({ path: info.outputPath("calendar-desktop.png"), animations: "disabled" })
  await button(page, "周").click()
  await expect(grid.getByRole("button")).toHaveCount(7)
  expect(await checkLayout()).toBe(monthWidth)
  await page.screenshot({ path: info.outputPath("calendar-week.png"), animations: "disabled" })

  // November 2026 has six rows with Monday as the first weekday.
  await button(page, "月").click()
  await button(page, "上月").click()
  await page.setViewportSize({ width: 1000, height: 610 })
  await expect(grid.getByRole("button")).toHaveCount(42)
  await checkLayout()
  await expect(grid.getByRole("button").last()).toBeInViewport({ ratio: 0.99 })
  await page.setViewportSize({ width: 780, height: 560 })
  await checkLayout()
  await expect.poll(() => pane.evaluate((el) => el.scrollHeight - el.clientHeight)).toBe(0)
  await page.setViewportSize({ width: 1600, height: 1080 })
  await checkLayout()
})

test("date pickers stay in the event dialog and a late start rolls the end into tomorrow", async ({
  page,
}, info) => {
  await page.clock.setFixedTime(new Date(2026, 11, 30, 14, 59))
  await demo(page)
  await button(page, "日历").click()
  await button(page, "添加日程").click()
  const editor = page.getByRole("dialog", { name: "新建日程" })
  await editor.getByLabel("标题").fill("年末发布安排")
  const date = editor.getByRole("button", { name: /开始日期/ })
  const endDate = editor.getByRole("button", { name: /结束日期/ })
  const picker = page.getByRole("dialog", { name: "选择日期" })
  await date.click()
  await expect(picker.getByRole("grid")).toBeInViewport({ ratio: 0.99 })
  await expect(picker.getByRole("button", { name: "今天" })).toBeInViewport()
  await page.screenshot({ path: info.outputPath("event-date-picker.png"), animations: "disabled" })
  await page.keyboard.press("Escape")
  await expect(picker).toBeHidden()
  await expect(date).toBeFocused()
  await endDate.click()
  await editor.getByRole("button", { name: "关闭", exact: true }).click()
  await expect(editor.getByLabel("标题")).toHaveValue("年末发布安排")
  await expect(endDate).toBeFocused()
  await date.click()
  await picker.getByRole("button", { name: /2026年12月31日/ }).click()
  await expect(date).toContainText("2026/12/31")
  await expect(endDate).toContainText("2026/12/31")

  const start = timeFields(editor, "开始时间")
  await start.minutes.fill("15")
  await start.hours.fill("23")
  await expect(endDate).toContainText("2027/01/01")
  const end = timeFields(editor, "结束时间")
  await expect(end.hours).toHaveValue("00")
  await expect(end.minutes).toHaveValue("15")
  await end.minutes.press("ArrowUp")
  await expect(end.minutes).toHaveValue("16")
  await page.screenshot({ path: info.outputPath("event-time-picker.png"), animations: "disabled" })
  await editor.getByRole("button", { name: "取消" }).click()
})

test("the compact calendar shows a new all-day event in month and week view", async ({ page }, info) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.clock.setFixedTime(new Date(2026, 11, 25, 9))
  await demo(page)
  await button(page, "日历").click()
  const calendar = page.locator(".ce-calendar")
  const grid = calendar.locator(".ce-cal-grid")
  const title = "假期安排"
  await expect(calendar.getByRole("button", { name: "月", exact: true })).toHaveAttribute(
    "aria-pressed",
    "true",
  )
  await expect(button(page, "添加日程")).toBeInViewport()
  await button(page, "添加日程").click()
  const editor = page.getByRole("dialog", { name: "新建日程" })
  await editor.getByLabel("标题").fill(title)
  await expect(timeFields(editor, "结束时间").minutes).toBeInViewport()
  await editor.getByLabel("全天").check()
  await expect(editor.getByRole("spinbutton")).toHaveCount(0)
  await editor.getByRole("button", { name: /结束日期/ }).click()
  const picker = page.getByRole("dialog", { name: "选择日期" })
  await expect(picker.getByRole("button", { name: /2026年12月24日/ })).toBeDisabled()
  await expect(picker.getByRole("button", { name: "返回" })).toBeInViewport()
  await picker.getByRole("button", { name: "返回" }).click()
  await editor.getByRole("button", { name: "保存", exact: true }).click()
  const marked = grid.getByRole("button", { name: /12月25日.*1 项日程/ })
  await expect(marked).toHaveAttribute("aria-pressed", "true")
  await expect(event(page, title)).toContainText("全天")
  await page.screenshot({ path: info.outputPath("calendar-compact.png"), animations: "disabled" })
  await calendar.getByRole("button", { name: "周", exact: true }).click()
  await expect(grid.getByRole("button")).toHaveCount(7)
  await marked.press("ArrowRight")
  await expect(event(page, title)).toHaveCount(0)
  await marked.click()
  await expect(event(page, title)).toBeInViewport()
  await expect(button(page, "打开原邮件")).toHaveCount(0)
  await removeEvent(page, title)
  await expect(marked).toHaveCount(0)
})

test("manual scheduling works without a suggestion and links back across a month boundary", async ({
  page,
}, info) => {
  await page.clock.setFixedTime(new Date(2026, 11, 31, 9))
  await demo(page, true)
  await page
    .getByRole("navigation")
    .getByRole("button", { name: /^Inbox/ })
    .click()
  const subject = "字体授权确认"
  await page.locator(".mail-row").filter({ hasText: subject }).click()
  const add = button(page, "Add to calendar")
  await expect(add).toBeEnabled()
  await expect(page.locator(".reader-calendar")).toHaveCount(0)
  await add.click()
  const editor = page.getByRole("dialog")
  await expect(editor.getByLabel("Title")).toHaveValue(subject)
  const start = timeFields(editor, "Start time")
  const end = timeFields(editor, "End time")
  await start.hours.fill("18")
  await start.minutes.fill("00")
  await end.hours.fill("17")
  await end.minutes.fill("00")
  await expect(editor.getByRole("alert")).toBeVisible()
  await expect(button(page, "Save")).toBeDisabled()
  await editor.getByRole("button", { name: /End date/ }).click()
  const picker = page.getByRole("dialog", { name: "Choose date" })
  await picker.getByRole("button", { name: "Next month" }).click()
  await picker.getByRole("button", { name: /January 2, 2027/ }).click()
  await expect(editor.getByRole("alert")).toBeHidden()
  await button(page, "Save").click()
  await button(page, "View event").click()
  const grid = page.locator(".ce-cal-grid")
  await expect(grid.getByRole("button", { name: /January 1, 2027, 1 event/ })).toBeVisible()
  await grid.getByRole("button", { name: /January 1, 2027/ }).click()
  await expect(event(page, subject)).toContainText("All day")
  await page.screenshot({ path: info.outputPath("calendar-dark.png"), animations: "disabled" })
  await button(page, "Back to mail").click()
  await expect(page.locator(".reading h2")).toHaveText(subject)
  await button(page, "Calendar").click()
  await event(page, subject).click()
  await editor.getByRole("button", { name: "Open email" }).click()
  await expect(page.locator(".reading h2")).toHaveText(subject)
  await button(page, "View event").click()
  await event(page, subject).click()
  await button(page, "Delete event").click()
  await button(page, "Confirm deletion").click()
  await expect(event(page, subject)).toHaveCount(0)
  await button(page, "Back to mail").click()
  await expect(add).toBeEnabled()
})
