import { expect, test, type Locator, type Page } from "@playwright/test"

// Match the values OmniGo injects into the WKWebView on resize and when
// entering or leaving full screen. This can happen without a resize event.
async function titlebar(page: Page, fullscreen: boolean) {
  await page.evaluate((full) => {
    const style = document.documentElement.style
    style.setProperty("--omnigo-titlebar-height", full ? "0px" : "48px")
    style.setProperty("--omnigo-safe-area-inset-top", full ? "0px" : "48px")
    style.setProperty("--omnigo-titlebar-controls-bottom", full ? "0px" : "31px")
    style.setProperty("--omnigo-titlebar-inset-left", full ? "0px" : "82px")
  }, fullscreen)
}

const top = (el: Locator) => el.evaluate((node) => node.getBoundingClientRect().top)

test("native full screen keeps the brand, toolbar and dialogs below the macOS title bar", async ({
  page,
}, info) => {
  let desktop = true
  await page.route("**/omniweb/v1/events", (route) => route.abort())
  await page.route("**/omniweb/v1/call", (route) => {
    const { id, method } = route.request().postDataJSON()
    if (method !== "app.state") return route.abort()
    const accounts = Array.from({ length: 10 }, (_, i) => ({
      email: i ? `demo${i}@example.com` : "lin@example.com",
      name: "林沐",
      local: true,
      unread: 0,
      drafts: 0,
    }))
    const result = {
      desktop,
      accounts,
      prefs: { email: accounts[0].email, language: "zh", glaze: "ivory", dark: false },
      model: { name: "", url: "", key: false },
      contacts: [],
      chats: [],
    }
    return route.fulfill({ json: { v: 1, id, result } })
  })
  await page.goto("/")
  const logo = page.locator(".brand-mark")
  const toolbar = page.locator(".topbar")
  const settings = page.getByRole("button", { name: "设置", exact: true })
  await expect(logo).toBeVisible()
  const normalLogo = await top(logo)
  const normalSettings = await top(settings)
  expect(await top(toolbar)).toBe(0)
  await titlebar(page, false)
  await page.setViewportSize({ width: 1600, height: 940 })
  expect(await top(logo)).toBe(normalLogo)
  expect(await top(settings)).toBe(normalSettings)

  await titlebar(page, true)
  await expect.poll(() => top(toolbar)).toBe(48)
  expect(await top(logo)).toBe(normalLogo - 31 + 48)
  expect(await top(settings)).toBe(normalSettings + 48)
  await page.screenshot({ path: info.outputPath("native-fullscreen.png"), animations: "disabled" })
  await page.getByRole("button", { name: "收起侧栏" }).click()
  await expect(logo).toBeHidden()
  expect(await top(toolbar)).toBe(48)
  await titlebar(page, false)
  await expect.poll(() => top(toolbar)).toBe(0)
  expect((await page.getByRole("button", { name: "展开侧栏" }).boundingBox())!.x).toBeGreaterThan(82)
  await page.getByRole("button", { name: "展开侧栏" }).click()
  expect(await top(logo)).toBe(normalLogo)

  await titlebar(page, true)
  await page.setViewportSize({ width: 780, height: 560 })
  expect(await top(logo)).toBeGreaterThanOrEqual(48)
  await expect(page.locator(".profile")).toBeInViewport({ ratio: 1 })
  await page.locator(".profile").click()
  const accounts = page.getByRole("dialog", { name: "选择邮箱" })
  await expect(accounts).toBeInViewport({ ratio: 1 })
  expect(await top(accounts)).toBeGreaterThanOrEqual(48)
  await page.keyboard.press("Escape")
  await settings.click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toBeInViewport({ ratio: 1 })
  expect(await top(dialog)).toBeGreaterThanOrEqual(48)
  await page.keyboard.press("Escape")
  await page.setViewportSize({ width: 540, height: 560 })
  await page.getByRole("button", { name: "打开菜单" }).click()
  expect(await top(logo)).toBeGreaterThanOrEqual(48)
  expect(await top(toolbar)).toBe(48)

  desktop = false
  await page.reload()
  await expect(settings).toBeVisible()
  expect(await top(toolbar)).toBe(0)
  await titlebar(page, true)
  expect(await top(toolbar)).toBe(0)
  expect(await page.pageErrors()).toEqual([])
})
