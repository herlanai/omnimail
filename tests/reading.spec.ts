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
