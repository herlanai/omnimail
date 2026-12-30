import { expect, test as base, type Locator, type Page } from "@playwright/test"
import type { Services } from "../src/services.gen"

type Entry = Omit<Services["contact.update"]["input"], "remove">
const button = (scope: Locator, name: string) => scope.getByRole("button", { name, exact: true })
const field = (scope: Locator, name: string) => scope.getByLabel(name, { exact: true })
const title = "从通讯录选择收件人"
const editor = (page: Page) => page.getByRole("region", { name: "新邮件", exact: true })

async function update(page: Page, entry: Entry, remove: boolean) {
  const response = await page.evaluate(
    async (params) => {
      const res = await fetch("/omniweb/v1/call", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ v: 1, id: crypto.randomUUID(), method: "contact.update", params }),
      })
      return res.json()
    },
    { ...entry, remove },
  )
  expect(response.error).toBeUndefined()
  expect(response.result.error).toBeFalsy()
}

// Use the real demo address books. Only change the sender on the draft, never
// the shared mailbox preference. Remove only contacts created by this test.
const test = base.extend<{ books: { primary: Entry; other: Entry } }>({
  books: async ({ page }, use) => {
    const state = page.waitForResponse(
      (r) => r.url().endsWith("/omniweb/v1/call") && r.request().postDataJSON().method === "app.state",
    )
    await page.goto("/")
    const { result }: { result: Services["app.state"]["output"] } = await (await state).json()
    const local = result.accounts?.filter((a) => a.local) ?? []
    const owner = result.prefs.email
    expect(local.some((a) => a.email === owner)).toBe(true)
    const alternate = local.find((a) => a.email !== owner)
    expect(alternate).toBeDefined()
    const primary = {
      owner,
      name: "叶清和",
      email: "qinghe@example.org",
      group: "编辑部",
      company: "山海出版社",
      favorite: true,
    }
    const other = { owner: alternate!.email, name: "梁安", email: "liang@example.org" }
    const added: Entry[] = []
    try {
      for (const entry of [primary, other]) {
        await update(page, entry, false)
        added.push(entry)
      }
      await page.reload()
      await page.getByRole("radio", { name: "新邮件" }).click()
      await expect(button(editor(page), "发件邮箱 " + owner)).toBeVisible()
      await use({ primary, other })
    } finally {
      await Promise.all(added.map((entry) => update(page, entry, true)))
    }
  },
})

test.beforeEach(async ({ page }) => {
  await page.route("**/omniweb/v1/call", async (route) => {
    const { method } = route.request().postDataJSON()
    if (method === "mail.send" || method === "mail.compose") {
      await route.abort()
      throw new Error("Choosing contacts must not send or save a letter")
    }
    if (method !== "app.state") return route.continue()
    const response = await route.fetch()
    const json = await response.json()
    Object.assign(json.result.prefs, { language: "system", glaze: "ivory", dark: false })
    await route.fulfill({ response, json })
  })
})

test.afterEach(async ({ page }) => {
  expect((await page.pageErrors()).map((error) => error.message)).toEqual([])
})

test("keeps selections across searches and never copies hidden Bcc addresses to To or Cc", async ({
  page,
  books,
}, info) => {
  const manual = editor(page)
  const to = field(manual, "收件人")
  const original = "guest@example.org"
  const privateAddress = "陈思远 <SIYUAN@example.com>"
  await to.fill(original + "，")
  await button(manual, "抄送 / 密送").click()
  await field(manual, "密送").fill(privateAddress)
  await button(manual, "收起").click()
  await button(manual, title).click()
  const picker = page.getByRole("dialog", { name: title })
  const search = picker.getByRole("searchbox", { name: "搜索联系人" })
  const hidden = picker.getByRole("checkbox", { name: /siyuan@example\.com/ })
  await expect(hidden).toBeChecked()
  await expect(hidden).toBeDisabled()
  await expect(button(picker, "添加")).toBeDisabled()
  for (const term of ["清和", "QINGHE", "编辑部", "山海"]) {
    await search.fill(term)
    await expect(picker.getByRole("checkbox")).toHaveCount(1)
    await expect(picker.getByRole("checkbox")).toHaveAccessibleName("叶清和 " + books.primary.email)
  }
  await picker.getByRole("checkbox").check()
  await search.fill("林夏")
  await picker.getByRole("checkbox", { name: /xia@example\.com/ }).check()
  await search.clear()
  await expect(picker.getByText("已选 2 人")).toBeVisible()
  await page.screenshot({ path: info.outputPath("contact-picker.png"), animations: "disabled" })
  await button(picker, "添加").click()
  const expected = [original, books.primary.email, "xia@example.com"].join(", ")
  await expect(to).toHaveValue(expected)

  await button(manual, title).click()
  await picker.getByRole("radio", { name: "抄送" }).click()
  await expect(hidden).toBeDisabled()
  await expect(picker.getByRole("checkbox", { name: /叶清和/ })).toBeDisabled()
  await picker.getByRole("checkbox", { name: /ran@example\.com/ }).check()
  await button(picker, "添加").click()
  await expect(field(manual, "抄送")).toHaveValue("ran@example.com")
  await expect(field(manual, "密送")).toHaveValue(privateAddress)
  await expect(to).toHaveValue(expected)
})

test("switches both the picker and autocomplete to the draft sender's contacts", async ({ page, books }) => {
  const { primary, other } = books
  const owners = new Set<string>()
  page.on("request", (request) => {
    if (!request.url().endsWith("/omniweb/v1/call")) return
    const { method, params } = request.postDataJSON()
    if (method === "contact.list") owners.add(params.owner)
  })
  const manual = editor(page)
  const picker = page.getByRole("dialog", { name: title })
  const to = field(manual, "收件人")
  await to.fill("review@example.org")
  await expect(to).toHaveAttribute("list", "recipients")
  for (const [current, next] of [
    [primary, other],
    [other, primary],
  ]) {
    await button(manual, "发件邮箱 " + current.owner).click()
    await page
      .getByRole("dialog", { name: "选择邮箱" })
      .getByRole("button")
      .filter({ hasText: next.owner })
      .click()
    await expect(button(manual, "发件邮箱 " + next.owner)).toBeVisible()
    await button(manual, title).click()
    await expect(picker.getByRole("checkbox", { name: next.name + " " + next.email })).toBeVisible()
    await expect(picker.getByRole("checkbox", { name: current.name + " " + current.email })).toHaveCount(0)
    await picker.getByRole("checkbox", { name: next.name + " " + next.email }).check()
    await button(picker, "取消").click()
    await expect(to).toHaveValue("review@example.org")
    await expect(manual.locator(`#recipients option[value="${next.email}"]`)).toHaveCount(1)
    await expect(manual.locator(`#recipients option[value="${current.email}"]`)).toHaveCount(0)
  }
  // The primary book is already part of app.state.
  expect([...owners]).toEqual([other.owner])
})

test.describe("English contact picker", () => {
  test.use({ locale: "en-US", viewport: { width: 360, height: 800 } })

  test("adds a demo recipient to Bcc on a narrow screen", async ({ page }, info) => {
    await page.goto("/")
    await page.getByRole("radio", { name: "New mail" }).click()
    const manual = page.getByRole("region", { name: "New mail", exact: true })
    const label = "Choose recipients from contacts"
    await field(manual, "To").fill("editor@example.org")
    await expect(button(manual, label)).toBeInViewport({ ratio: 1 })
    await button(manual, label).click()
    const picker = page.getByRole("dialog", { name: label })
    await picker.getByRole("radio", { name: "Bcc", exact: true }).click()
    await picker.getByRole("searchbox", { name: "Search contacts" }).fill("siyuan")
    await picker.getByRole("checkbox", { name: /siyuan@example\.com/ }).check()
    await expect(button(picker, "Add")).toBeInViewport({ ratio: 1 })
    expect(await picker.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
    await page.screenshot({ path: info.outputPath("contact-picker-mobile.png"), animations: "disabled" })
    await button(picker, "Add").click()
    await expect(field(manual, "Bcc")).toHaveValue("siyuan@example.com")
    await expect(field(manual, "To")).toHaveValue("editor@example.org")
    await expect(field(manual, "Cc")).toHaveValue("")
  })
})
