import { expect, test, type Page } from "@playwright/test"
import type { State } from "../src/api"

async function openChat(page: Page, language = "zh") {
  const email = "lin@example.com"
  const state: State = {
    accounts: [{ name: "个人邮箱", email, local: true, unread: 0, drafts: 0 }],
    prefs: { email, language, dark: false, glaze: "ivory" },
    desktop: false,
    chats: [],
    model: { name: "", url: "", key: false },
    contacts: [
      { name: "陈思远", email: "siyuan@example.com", group: "设计组", example: false },
      { name: "林夏", email: "xia@example.com", example: true },
      { name: "叶清和", email: "qinghe@example.org", group: "设计组", favorite: true, example: false },
      { name: "苏然", email: "ran@example.com", company: "青山工作室", example: false },
      {
        name: "Mia Chen",
        email: "mchen@example.org",
        group: "Editorial",
        company: "Westwind",
        example: false,
      },
    ],
  }
  // An accidental Enter must not create a chat, draft, or submission on the shared Go host.
  await page.route("**/omniweb/v1/{call,stream}", async (route) => {
    const { id, method } = route.request().postDataJSON()
    if (method === "app.state") return route.fulfill({ json: { v: 1, id, result: state } })
    await route.abort()
    throw new Error("Unexpected RPC while selecting a contact: " + method)
  })
  await page.goto("/")
  const prompt = page.getByRole("textbox", { name: language === "zh" ? "写信要求" : "Writing instructions" })
  const menu = page.getByRole("listbox")
  await expect(prompt).toBeEditable()
  return { prompt, menu, options: menu.getByRole("option") }
}

test.afterEach(async ({ page }) => {
  expect((await page.pageErrors()).map((error) => error.message)).toEqual([])
})

test("shows favorites first after Chinese text and selects with arrows and Enter", async ({ page }, info) => {
  const { prompt, menu, options } = await openChat(page)
  await prompt.fill("请写一封会议邀请给")
  await page.keyboard.insertText("@")
  await expect(options).toHaveCount(5)
  await expect(options.first()).toContainText("叶清和")
  await expect(options.first()).toContainText("qinghe@example.org")
  await page.screenshot({ path: info.outputPath("chat-mentions.png"), animations: "disabled" })
  await page.keyboard.insertText("设计组")
  await expect(options).toHaveCount(2)
  await expect(options.nth(1)).toContainText("陈思远")
  await prompt.press("ArrowDown")
  await expect(options.nth(1)).toHaveAttribute("aria-selected", "true")
  await prompt.press("ArrowUp")
  await expect(options.first()).toHaveAttribute("aria-selected", "true")
  await prompt.press("ArrowDown")
  await prompt.press("Enter")
  await expect(menu).toBeHidden()
  await expect(prompt).toHaveValue(/^请写一封会议邀请给 *siyuan@example\.com *$/)
  await expect(prompt).toBeFocused()
})

test("clicking a full-width mention replaces only the token at the caret", async ({ page }) => {
  const { prompt, menu, options } = await openChat(page)
  await prompt.fill("给 写信，抄送 team@example.org")
  await prompt.evaluate((input: HTMLTextAreaElement) => input.setSelectionRange(1, 1))
  await page.keyboard.insertText("＠林夏")
  await expect(options).toHaveCount(1)
  await options.filter({ hasText: "xia@example.com" }).click()
  await expect(menu).toBeHidden()
  await expect(prompt).toBeFocused()
  await page.keyboard.insertText("明天")
  await expect(prompt).toHaveValue(/^给 *xia@example\.com *明天 *写信，抄送 team@example\.org$/)
})

test("matches names, email, company and group, and accepts a match with Tab", async ({ page }) => {
  const { prompt, menu, options } = await openChat(page)
  for (const query of ["Mia", "Mia Chen", "MCHEN", "mchen@example.org", "westwind", "Editorial"]) {
    await prompt.fill("邀请 @" + query)
    await expect(options).toHaveCount(1)
    await expect(options.first()).toContainText("mchen@example.org")
  }
  await prompt.press("Tab")
  await expect(menu).toBeHidden()
  await expect(prompt).toBeFocused()
  await expect(prompt).toHaveValue(/^邀请 +mchen@example\.org *$/)
})

test("leaves email addresses alone, dismisses with Escape and preserves Shift+Enter", async ({ page }) => {
  const { prompt, menu } = await openChat(page)
  await prompt.fill("发给 pm+notes@")
  await expect(menu).toBeHidden()
  await page.keyboard.insertText("example.org")
  await expect(menu).toBeHidden()
  await page.keyboard.insertText("，抄送@")
  await expect(menu).toBeVisible()
  await prompt.press("Escape")
  await expect(menu).toBeHidden()
  await expect(prompt).toHaveValue("发给 pm+notes@example.org，抄送@")
  await prompt.fill("参会人 @清和")
  await expect(menu).toBeVisible()
  await prompt.press("Shift+Enter")
  await expect(prompt).toHaveValue("参会人 @清和\n")
  await expect(menu).toBeHidden()
})

test("IME confirmation does not accept a suggestion or submit the writing request", async ({ page }) => {
  const { prompt, menu } = await openChat(page)
  await prompt.fill("请联系@苏")
  await expect(menu).toBeVisible()
  await prompt.dispatchEvent("keydown", { key: "Enter", code: "Enter", isComposing: true })
  await expect(prompt).toHaveValue("请联系@苏")
  await prompt.dispatchEvent("keydown", { key: "Enter", code: "Enter", keyCode: 229 })
  await expect(prompt).toHaveValue("请联系@苏")
})

test("keeps English suggestions inside a narrow viewport", async ({ page }, info) => {
  await page.setViewportSize({ width: 360, height: 800 })
  const { prompt, menu, options } = await openChat(page, "en")
  await prompt.fill("Send the invitation to @")
  await expect(options).toHaveCount(5)
  await expect(menu).toBeInViewport({ ratio: 1 })
  await expect(prompt).toBeInViewport({ ratio: 1 })
  expect(await menu.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  await page.screenshot({ path: info.outputPath("chat-mentions-mobile.png"), animations: "disabled" })
  await options.filter({ hasText: "mchen@example.org" }).click()
  await expect(prompt).toHaveValue(/^Send the invitation to +mchen@example\.org *$/)
  await expect(menu).toBeHidden()
})
