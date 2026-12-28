import { expect, test, type Page } from "@playwright/test"

const split = (page: Page) => page.locator('[role="separator"][aria-orientation="vertical"]')
const inbox = (page: Page) => page.getByRole("navigation").getByRole("button", { name: /^收件箱/ })
const first = "新版首页设计反馈"
const second = "周五的产品评审会"

test.beforeEach(async ({ page }) => {
  // Use the actual demo mailbox independent of preferences left by other tests.
  await page.route("**/omniweb/v1/call", async (route) => {
    if (route.request().postDataJSON().method !== "app.state") return route.continue()
    const response = await route.fetch()
    const json = await response.json()
    // Width changes persist the full preferences, including the language.
    // The browser locale already supplies Chinese for this test.
    json.result.prefs.email = "lin@example.com"
    await route.fulfill({ response, json })
  })
  await page.goto("/")
  await inbox(page).click()
  await expect(page.locator(".mail-row").first()).toBeVisible()
})

test("the inbox stays beside the reader and remembers the resized divider", async ({ page }, info) => {
  const divider = split(page)
  const panel = page.locator(".reader-panel")
  const rows = page.locator(".mail-row")
  const selected = page.locator('.mail-row[aria-current="true"]')
  const x = () => divider.evaluate((el) => el.getBoundingClientRect().x)
  const capture = (name: string) =>
    page.screenshot({ path: info.outputPath(name + ".png"), animations: "disabled" })
  await expect(divider).toBeVisible()
  await expect(panel).toBeInViewport()
  await expect(panel.locator(".reading")).toHaveCount(0)
  await capture("split-empty")

  for (const subject of [first, second]) {
    await rows.filter({ hasText: subject }).click()
    await expect(panel.locator(".reading").getByRole("heading", { name: subject })).toBeVisible()
    await expect(selected).toContainText(subject)
    await expect(rows.first()).toBeInViewport()
    const row = (await rows.first().boundingBox())!
    expect(row.x + row.width).toBeLessThanOrEqual((await panel.boundingBox())!.x)
    if (subject === first) await capture("split-selected")
  }

  const start = (await divider.boundingBox())!
  const y = start.y + start.height / 2
  await page.mouse.move(start.x + start.width / 2, y)
  await page.mouse.down()
  await page.mouse.move(start.x + start.width / 2 + 80, y, { steps: 8 })
  await page.mouse.up()
  await expect.poll(x).toBeGreaterThan(start.x + 20)
  const resized = await x()
  await expect(selected).toContainText(second)
  await capture("split-resized")

  await page.reload()
  await inbox(page).click()
  await expect.poll(x).toBeCloseTo(resized, 0)
  await divider.press("ArrowLeft")
  await expect.poll(x).toBeLessThan(resized)
  await divider.press("ArrowRight")
  await expect.poll(x).toBeCloseTo(resized, 0)
  await divider.dblclick()
  await expect.poll(x).toBeCloseTo(start.x, 0)
})

test("a narrow inbox switches between the list and the selected message", async ({ page }) => {
  await page.setViewportSize({ width: 520, height: 800 })
  const row = page.locator(".mail-row").filter({ hasText: first })
  await expect(split(page)).toBeHidden()
  await row.click()
  await expect(page.locator(".reading")).toContainText(first)
  await expect(row).not.toBeInViewport()
  await page.getByRole("button", { name: "返回列表" }).click()
  await expect(row).toBeInViewport()
  await expect(page.locator(".reading")).toBeHidden()
})
