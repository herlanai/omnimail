import { expect, test } from "@playwright/test"
import type { Message } from "../src/api"

const intro =
  "December 21, 2026 — Opus leads on intelligence and cost efficiency as developers push back on Anthropic’s pretraining safeguards."
const headline =
  "[AINews] Claude Opus 5.6 and Sonnet 5.6 deliver SOTA LLM and –10x drop in cost of intelligence, amid #DeClaude controversy"

for (const dark of [false, true]) {
  test(`newsletter separates layout and data tables in ${dark ? "narrow dark mode" : "split view with legacy cache"}`, async ({
    page,
  }, info) => {
    const blocked: string[] = []
    const tracker = "https://tracker.example.invalid/"
    await page.route(tracker + "**", (route) => {
      blocked.push(route.request().url())
      return route.abort()
    })
    // The old cache kept preheader text, but discarded role and display:none.
    const role = dark ? 'role="presentation"' : ""
    const preview = dark
      ? '<div style="display:none!important">Hidden text</div>'
      : `<div>${intro}&nbsp;&zwnj;</div>`
    const message: Message = {
      id: "newsletter",
      folder: "inbox",
      from: "daily@example.org",
      fromName: "AI News",
      to: "lin@example.com",
      subject: "The daily briefing · December 21",
      date: "2026-12-21T08:30:00.000Z",
      preview: intro,
      body: intro,
      unread: false,
      starred: false,
      richBody: `${preview}
        <table ${role} width="880"><tr><td align="center" style="padding:24px">
        <table ${role} style="background-color:white;padding:36px"><tr><td style="padding:30px">
        <table ${role}><tr><td style="padding:12px 24px;font-size:12px">December 21, 2026　|　<u>Read online</u></td></tr>
        <tr><td style="padding:24px"><table ${role}><tr><td style="padding:24px">
        <h1 style="font-size:42px;color:#222">${headline}</h1>
        <p style="font-size:19px;color:#777">${intro}</p>
        <h2>Inside this issue</h2>
        <p>We look at how the latest releases compare and what changed for developers.</p>
        <table><thead><tr><th>Model</th><th>Edition</th></tr></thead><tbody><tr><td>Opus</td><td>5.6</td></tr></tbody></table>
        <img src="${tracker}pixel"><span hidden>Hidden text</span>
        </td></tr></table></td></tr></table></td></tr></table></td></tr></table>`,
    }
    await page.route("**/omniweb/v1/call", async (route) => {
      const { method, id } = route.request().postDataJSON()
      if (method === "app.state") {
        const response = await route.fetch()
        const json = await response.json()
        Object.assign(json.result.prefs, { email: message.to, language: "zh", dark })
        return route.fulfill({ response, json })
      }
      if (method === "mail.list" || method === "mail.read")
        return route.fulfill({ json: { v: 1, id, result: { messages: [message], error: "" } } })
      return route.continue()
    })
    await page.setViewportSize({ width: dark ? 360 : 1280, height: 900 })
    await page.goto("/")
    if (dark) await page.getByRole("button", { name: "打开菜单" }).click()
    await page
      .getByRole("navigation")
      .getByRole("button", { name: /^收件箱/ })
      .click()
    await page.locator(".mail-row").first().click()
    const article = page.getByRole("article", { name: "邮件正文" })
    const heading = article.locator("h1")
    await expect(heading).toHaveText(headline)
    await expect(heading).toHaveCSS("text-indent", "0px")
    expect((await article.textContent())?.split(intro)).toHaveLength(2)
    await expect(article).not.toContainText("Hidden text")
    await expect(article.locator("table.reader-layout")).toHaveCount(4)
    await expect(article.locator(".reader-table > table")).toHaveCount(1)
    await expect(article.locator(".reader-table")).toHaveCount(1)
    await expect(article.getByRole("columnheader", { name: "Model" })).toBeVisible()
    expect(await article.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
    expect(await heading.evaluate((el) => parseFloat(getComputedStyle(el).fontSize))).toBeLessThanOrEqual(
      dark ? 24 : 42,
    )
    const width = await article.evaluate((el) => el.clientWidth)
    expect(await heading.evaluate((el) => el.clientWidth)).toBeGreaterThan(width * 0.85)
    await expect(heading).toHaveCSS("color", "rgb(34, 34, 34)")
    await expect(article.locator(".reader-layout").nth(1)).toHaveCSS("background-color", "rgb(255, 255, 255)")
    expect(blocked).toEqual([])
    await page.screenshot({
      path: info.outputPath(dark ? "newsletter-dark.png" : "newsletter.png"),
      animations: "disabled",
    })
  })
}
