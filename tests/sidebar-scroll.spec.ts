import { expect, test } from "@playwright/test"

test("sidebar scrolls by wheel and thumb without shifting navigation, then hides the rail", async ({
  page,
}, info) => {
  await page.setViewportSize({ width: 1100, height: 560 })
  await page.goto("/")
  const view = page.locator(".sidebar-scroll .ce-scroll-viewport")
  const rail = view.locator('.ce-scroll-rail[data-axis="y"]')
  const thumb = rail.locator(".ce-scroll-thumb")
  const scrollTop = () => view.evaluate((el) => el.scrollTop)
  const navWidth = () => view.getByRole("navigation").evaluate((el) => el.getBoundingClientRect().width)
  const shown = () => expect(rail).toHaveCSS("opacity", "1", { timeout: 1000 })
  const hidden = () => expect(rail).toHaveCSS("opacity", "0", { timeout: 2500 })

  await expect(rail).toHaveAttribute("data-overflow")
  await view.focus()
  await expect(view).toBeFocused()
  await expect(view).toHaveCSS("outline-style", "none")
  await view.hover()
  await hidden()
  const width = await navWidth()
  const start = await scrollTop()
  const initialY = (await thumb.boundingBox())!.y

  const wheelAt = Date.now()
  await page.mouse.wheel(0, 150)
  await expect.poll(scrollTop).toBeGreaterThan(start)
  await shown()
  expect((await thumb.boundingBox())!.y).toBeGreaterThan(initialY)
  expect(await navWidth()).toBe(width)
  await page.screenshot({ path: info.outputPath("sidebar-scrolling.png") })
  // The pointer stays inside the sidebar, away from the rail.
  await hidden()
  expect(Date.now() - wheelAt).toBeGreaterThan(600)
  expect(await navWidth()).toBe(width)
  await page.screenshot({ path: info.outputPath("sidebar-idle.png") })

  const box = (await thumb.boundingBox())!
  const x = box.x + box.width / 2
  await page.mouse.move(x, box.y + box.height / 2)
  await shown()
  await page.mouse.down()
  await page.mouse.move(x, initialY + box.height / 2 - 3, { steps: 8 })
  await page.mouse.up()
  await expect(view).toHaveCSS("outline-style", "none")
  await expect.poll(scrollTop).toBe(0)
  await view.hover()
  await hidden()
  expect(await navWidth()).toBe(width)

  await page.setViewportSize({ width: 1100, height: 1400 })
  await expect(rail).not.toHaveAttribute("data-overflow")
  expect(await view.evaluate((el) => el.scrollHeight <= el.clientHeight)).toBe(true)
  await expect(rail).toBeHidden()
  await expect(thumb).toBeHidden()
  expect(await navWidth()).toBe(width)
})
