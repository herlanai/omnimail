import { expect, test, type Page } from "@playwright/test"
import type { Message } from "../src/api"

const url = "https://events.example.invalid/register?event=A%2FB&via=mail#tickets"
const tracker = "https://tracker.example.invalid/"
const message: Message = {
  id: "invitation",
  folder: "inbox",
  from: "events@example.invalid",
  fromName: "城市设计周",
  to: "lin@demo.invalid",
  date: "2026-12-28T08:30:00Z",
  unread: false,
  starred: false,
  subject: "城市设计周 · 开幕邀请",
  preview: "欢迎参加",
  body: "欢迎参加城市设计周",
  richBody: `<div style="background-color:#ecf2ef;color:#224637;padding:16px">
    <p style="margin:8px 0 14px">欢迎参加城市设计周</p>
    <table style="width:100%;table-layout:fixed;border-collapse:collapse">
      <colgroup><col style="width:25%"><col style="width:75%"></colgroup>
      <tr><td>时间</td><td>活动</td></tr>
      <tr><td style="padding:6px 12px">10:30</td><td>开幕分享</td></tr>
    </table>
    <p style="margin:16px 0">
      <a href="${url.replace("&", "&amp;")}" target="_self" download ping="${tracker}ping"
        style="display:inline-block;background-color:#235642;color:#ffffff;font-size:18px;
          padding:10px 18px;border-radius:24px;text-decoration:none"><span>立即报名</span></a>
      <a href="#agenda">查看议程</a>
    </p></div>
    <h2>本届主题</h2>
    <p>我们将沿着老街区的步行路线，了解城市公共空间如何连接不同社区。</p>
    <h2>入场须知</h2>
    <p>请在开场前十五分钟抵达入口，出示报名确认邮件。</p>
    ${Array.from({ length: 24 }, (_, i) => `<p>分会场 ${i + 1} · 城市、建筑与社区</p>`).join("")}
    <h2 data-reader-anchor="agenda">完整议程</h2>
    <img src="${tracker}pixel">
    <p style="background-image:url(${tracker}bg)">
      <a href="javascript:void(0)">无效脚本</a>
      <a href="data:text/html,blocked">无效数据</a>
      <a href="//tracker.example.invalid/">无效相对地址</a>
      <a href="https://user@tracker.example.invalid/">无效凭据</a>
    </p>`,
}

async function openInvitation(page: Page, desktop: boolean, reflow: boolean) {
  const opened: unknown[] = []
  const requests: string[] = []
  // The new tab's very first navigation must also be intercepted.
  await page.context().route(/^https?:\/\/[^/]*\.invalid\//, (route) => {
    const request = route.request()
    requests.push(request.url().split("#")[0])
    if (request.resourceType() !== "document") return route.abort()
    return route.fulfill({ contentType: "text/html", body: '<link rel="icon" href="data:,"><p>报名页面</p>' })
  })
  await page.route("**/omniweb/v1/events", (route) => route.abort())
  await page.route("**/omniweb/v1/call", (route) => {
    const { id, method, params } = route.request().postDataJSON()
    const reply = (result: unknown) => route.fulfill({ json: { v: 1, id, result } })
    if (method === "app.state")
      return reply({
        desktop,
        accounts: [{ email: message.to, name: "林沐", local: true, unread: 0, drafts: 0 }],
        prefs: { email: message.to, language: "zh", glaze: "ivory", dark: false, reflow },
        model: { name: "", url: "", key: false },
        contacts: [],
        chats: [],
      })
    if (method === "mail.list" || method === "mail.read") return reply({ messages: [message], error: "" })
    if (method === "mail.openLink") {
      opened.push(params)
      return reply({ error: "" })
    }
    return route.abort()
  })
  await page.goto("/")
  await page
    .getByRole("navigation")
    .getByRole("button", { name: /^收件箱/ })
    .click()
  await page.locator(".mail-row").filter({ hasText: message.subject }).click()
  const article = page.getByRole("article", { name: "邮件正文" })
  await expect(article).toContainText("无效凭据")
  await expect(article.locator("a").filter({ hasText: "无效" })).toHaveCount(0)
  await expect(article.locator("[download], [ping], [style*=url], img")).toHaveCount(0)
  expect(requests).toEqual([])
  expect(opened).toEqual([])
  return { requests, opened }
}

async function jumpToAgenda(view: Page) {
  const before = view.url()
  const target = view.getByText("完整议程", { exact: true })
  await expect(target).not.toBeInViewport()
  await view.getByText("查看议程", { exact: true }).click()
  await expect(target).toBeInViewport()
  expect(view.url()).toBe(before)
}

test("original invitation keeps the sender's table and button in both browser readers", async ({
  page,
}, info) => {
  const { requests, opened } = await openInvitation(page, false, false)
  const popup = page.waitForEvent("popup")
  await page.getByRole("button", { name: "独立窗口" }).click()
  const separate = await popup
  for (const view of [page, separate]) {
    const table = view.locator("table").filter({ hasText: "开幕分享" })
    const cell = table.locator("td").first()
    await expect(cell).toHaveCSS("border-left-width", "0px")
    await expect(table.getByText("10:30")).toHaveCSS("padding-left", "12px")
    expect((await cell.boundingBox())!.width / (await table.boundingBox())!.width).toBeCloseTo(0.25, 2)
    await expect(view.getByText("欢迎参加城市设计周", { exact: true })).toHaveCSS("margin-bottom", "14px")
    const button = view.getByRole("link", { name: "立即报名" })
    await expect(button).toHaveAttribute("href", url)
    await expect(button).toHaveAttribute("target", "_blank")
    await expect(button).toHaveAttribute("rel", /\bnoreferrer\b/)
    await expect(button).toHaveCSS("display", "inline-block")
    await expect(button).toHaveCSS("background-color", "rgb(35, 86, 66)")
    await expect(button).toHaveCSS("color", "rgb(255, 255, 255)")
    await expect(button).toHaveCSS("border-radius", "24px")
    await expect(button).toHaveCSS("font-size", "18px")
    await expect(button).toHaveCSS("padding-top", "10px")
  }
  await jumpToAgenda(separate)
  await separate.close()
  await page.screenshot({ path: info.outputPath("reader-original.png"), animations: "disabled" })
  expect(requests).toEqual([])
  const tab = page.context().waitForEvent("page")
  await page.getByText("立即报名", { exact: true }).click()
  const landing = await tab
  await expect(landing).toHaveURL(url)
  expect(await landing.evaluate(() => [window.opener === null, document.referrer])).toEqual([true, ""])
  await landing.close()
  expect(requests).toEqual([url.split("#")[0]])
  expect(opened).toEqual([])
})

test("reflowed desktop mail opens only the clicked external URL through the native bridge", async ({
  page,
}) => {
  const { requests, opened } = await openInvitation(page, true, true)
  const button = page.getByText("立即报名", { exact: true })
  await expect(page.getByRole("link", { name: "立即报名" })).not.toHaveAttribute("style")
  await jumpToAgenda(page)
  expect(opened).toEqual([])
  await button.click()
  await expect.poll(() => opened).toEqual([{ url }])
  expect(requests).toEqual([])
  expect(page.context().pages()).toHaveLength(1)
  expect(await page.pageErrors()).toEqual([])
})
