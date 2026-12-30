import { expect, test, type Page } from "@playwright/test"

const button = (page: Page, name: string) => page.getByRole("button", { name, exact: true })
const event = (page: Page, title: string) => page.locator(".agenda-event").filter({ hasText: title })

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
  await expect(create.getByLabel("开始时间")).toHaveValue("15:00")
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
  await page.screenshot({ path: info.outputPath("calendar-editor.png"), animations: "disabled" })
  await edit.getByRole("button", { name: "保存", exact: true }).click()
  await expect(event(page, title)).toBeVisible()

  await page.reload()
  await openMail()
  await expect(view).toBeVisible()
  await expect(add).toBeHidden()
  await view.click()
  await expect(event(page, title)).toBeInViewport()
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
  await editor.getByLabel("全天").check()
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
  await editor.getByLabel("Start time").fill("18:00")
  await editor.getByLabel("End time").fill("17:00")
  await expect(editor.getByRole("alert")).toBeVisible()
  await expect(button(page, "Save")).toBeDisabled()
  await editor.getByLabel("End date").fill("2027-01-02")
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
