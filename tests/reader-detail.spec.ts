import { expect, test, type Page } from "@playwright/test"
import { readFileSync } from "node:fs"
import { readFile } from "node:fs/promises"
import type { Message } from "../src/api"

const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+cCisAAAAASUVORK5CYII="
const icon = readFileSync(new URL("../assets/mark.png", import.meta.url), "base64")
const tracker = "https://tracker.example.invalid/"
const plain = "请在周四前确认。\n\n参考 https://example.invalid/plan。\n\n> 收到，我会及时回复。"
const notes = '明天的议程\n<img src="' + tracker + 'notes">'
const formatted = `
  <p>小林，你好！</p>
  <p style="color:#42685f; font-weight:600">新版首页已准备好，请在周四前确认以下两项。</p>
  <table>
    <thead><tr><th>事项</th><th>负责人</th></tr></thead>
    <tbody><tr><td>导航交互</td><td>林夏</td></tr><tr><td>移动端布局</td><td>陈思远</td></tr></tbody>
  </table>
  <blockquote>评审时请带上最新原型。<img src="data:image/png;base64,${png}" alt="mark"></blockquote>
`

// Exercise the view independently of the server-side sanitizer, including a
// malformed response that should never be produced by an actual account.
async function openMessage(page: Page, overrides: Partial<Message> = {}, en = false) {
  const remote: string[] = []
  let reflow = false
  const message: Message = {
    id: "reader-test",
    folder: "inbox",
    from: "siyuan@example.com",
    fromName: "陈思远",
    to: "lin@example.com",
    cc: "xia@example.com",
    bcc: "secret@example.com",
    subject: "新版首页 · 设计评审",
    body: plain,
    richBody: formatted,
    html: "<h1>Private editor content</h1>",
    date: "2026-12-08T08:30:00.000Z",
    preview: "Review",
    unread: false,
    starred: true,
    attachments: [
      { name: "议程.txt", data: Buffer.from(notes).toString("base64") },
      { name: "mark.png", data: icon },
    ],
    ...overrides,
  }
  await page.context().route(tracker + "**", (route) => {
    remote.push(route.request().url())
    return route.abort()
  })
  await page.route("**/omniweb/v1/call", async (route) => {
    const { method, id, params } = route.request().postDataJSON()
    if (method === "app.state") {
      const response = await route.fetch()
      const json = await response.json()
      expect(json.result.accounts.every((a: { local: boolean }) => a.local)).toBe(true)
      Object.assign(json.result.prefs, {
        email: "lin@example.com",
        language: en ? "en" : "zh",
        dark: en,
        reflow,
      })
      return route.fulfill({ response, json })
    }
    if (method === "app.preferences") {
      reflow = !!params.reflow
      return route.fulfill({ json: { v: 1, id, result: { error: "" } } })
    }
    if (method === "mail.list" || method === "mail.read") {
      const rows = [message, { ...message, id: "reader-second", subject: "Agenda" }]
      const messages = method === "mail.read" ? rows.filter((m) => m.id === params.id) : rows
      return route.fulfill({ json: { v: 1, id, result: { messages, error: "" } } })
    }
    return route.continue()
  })
  await page.goto("/")
  await page
    .getByRole("navigation")
    .getByRole("button", { name: /^(收件箱|Inbox)/ })
    .click()
  await page.locator(".mail-row").filter({ hasText: message.subject }).click()
  const article = page.getByRole("article", { name: en ? "Message body" : "邮件正文" })
  await expect(article).toBeVisible()
  return { article, remote }
}

test("newsletter gutters leave the full reading width available in reflow", async ({ page }, info) => {
  await page.setViewportSize({ width: 1220, height: 890 })
  const { article } = await openMessage(page, {
    subject: "A Different Kind of New Year",
    fromName: "The Sunday Letter",
    attachments: [],
    cc: undefined,
    richBody: `<table role="presentation" style="width:100%;background:#fff">
      <tr><td>&nbsp;</td><td><br></td><td>&zwnj;</td></tr>
      <tr><td style="width:5%"></td><td>
        <table role="presentation"><tr><td>Forwarded this email? Subscribe here for more</td></tr></table>
        <h1>A Different Kind of New Year</h1>
        <h3>Join me for a 30-day experiment in creative surrender</h3>
        <p>Suleika Jaouad</p><p>Dec 28</p>
        <hr><p>READ IN APP</p>
      </td><td style="width:5%"><table role="presentation"><tr><td>&nbsp;</td></tr></table></td></tr>
    </table>
    <table role="presentation">
      <tr><td></td><td><h2>Notes for January</h2></td><td></td></tr>
      <tr><td></td><td><p>Here is our schedule.</p></td><td></td></tr>
    </table>
    <table role="presentation">
      <tr><td></td><td>Morning</td><td>Evening</td><td></td></tr>
      <tr><td></td><td></td><td>18:00</td><td></td></tr>
    </table>
    <table>
      <tr><td>&nbsp;</td><td><p>See you in January.</p></td><td></td></tr>
      <tr><td></td><td>Bring a notebook and a pen.</td><td></td></tr>
    </table>
    <table role="table"><tr><td></td><td>Room</td><td></td></tr><tr><td></td><td>East</td><td></td></tr></table>`,
  })
  const layout = page.getByRole("radiogroup", { name: "邮件排版" })
  const toggle = async (name: string) => {
    await page.getByRole("button", { name: "设置", exact: true }).click()
    await layout.getByRole("radio", { name }).click()
    await page.keyboard.press("Escape")
  }
  await toggle("重新排版")
  const paper = article.locator(".reader-reflow")
  await expect(paper).toBeVisible()
  await page.screenshot({ path: info.outputPath("newsletter-reflow.png"), animations: "disabled" })
  const checkWidth = async (view: Page) => {
    const body = view.locator(".reader-reflow")
    const width = (await body.boundingBox())!.width
    for (const block of [
      body.locator("h1"),
      body.locator("h2"),
      body.locator("h3"),
      body.getByText("See you in January."),
    ]) {
      expect((await block.boundingBox())!.width).toBeGreaterThan(width * 0.96)
    }
    expect((await body.getByText("Morning").boundingBox())!.width).toBeCloseTo(width / 2, 0)
    expect(await body.evaluate((node) => node.scrollWidth <= node.clientWidth)).toBe(true)
  }
  await checkWidth(page)
  await expect(paper.locator("hr")).toHaveCount(1)
  await expect(paper.locator(".reader-table td")).toHaveCount(6)
  const times = paper.locator(".reader-columns")
  await expect(times.locator("td")).toHaveCount(4)
  expect((await times.getByText("18:00").boundingBox())!.x).toBeCloseTo(
    (await times.getByText("Evening").boundingBox())!.x,
  )
  const popup = page.waitForEvent("popup")
  await page.getByRole("button", { name: "独立窗口" }).click()
  const separate = await popup
  await expect(separate.locator(".reader-reflow h1")).toBeVisible()
  await checkWidth(separate)
  await separate.close()
  await page.setViewportSize({ width: 390, height: 844 })
  // ResizeObserver switches the reader from split to single-pane asynchronously.
  await expect(page.locator(".mail-divider")).toHaveCount(0)
  await expect(paper).toBeVisible()
  await checkWidth(page)
  await page.screenshot({ path: info.outputPath("newsletter-reflow-narrow.png"), animations: "disabled" })
  await page.setViewportSize({ width: 1220, height: 890 })
  await expect(page.locator(".mail-divider")).toBeVisible()
  await toggle("保留原版式")
  await expect(paper).toHaveCount(0)
  const original = article.locator("table").first()
  await expect(original.locator(":scope > tbody > tr > td")).toHaveCount(6)
  await expect(original).toHaveCSS("background-color", "rgb(255, 255, 255)")
})

test("switch layout on an open message, keep data tables and restore the sender's columns", async ({
  page,
}, info) => {
  await page.setViewportSize({ width: 1280, height: 940 })
  const { article } = await openMessage(page, {
    subject: "行程确认 · 上海至杭州",
    fromName: "南风旅行",
    from: "trips@example.org",
    preview: "你的车票已确认。出发前请携带有效身份证件。",
    cc: undefined,
    attachments: [],
    richBody: `<div style="background:#e8f0ed;color:#24473f;padding:22px">
      <table role="presentation" style="width:100%;max-width:540px;margin:0 auto;table-layout:fixed;border-spacing:0;background-color:white;border-radius:12px">
        <tr><td colspan="2" style="background:#224d44;color:#fff;padding:22px 24px;border-radius:12px 12px 0 0">
          <div style="color:#cde1cd;font-size:12px;letter-spacing:2px">南风旅行　/　行程单</div>
          <h1 style="font-size:26px;margin:12px 0 0">上海虹桥　→　杭州东</h1>
        </td></tr>
        <tr><td style="width:50%;padding:20px 24px 0;color:#64827b;font-size:13px">出发 · 12 月 18 日</td>
          <td style="padding:20px 24px 0;color:#64827b;font-size:13px">到达 · 当日</td></tr>
        <tr><td style="font-size:30px;font-weight:600;padding:0 24px 20px">09:15</td>
          <td style="font-size:30px;font-weight:600;padding:0 24px 20px">10:07</td></tr>
        <tr><td colspan="2" style="padding:16px 24px;border-top:1px dashed #b6cdc6">
          <table style="width:100%"><thead><tr><th>车次</th><th>车厢</th><th>座位</th></tr></thead>
          <tbody><tr><td>G 7311</td><td>06 车</td><td>08 A</td></tr></tbody></table>
        </td></tr>
        <tr><td colspan="2" style="background-color:#d4e6dd;color:#315b51;padding:14px 24px;font-size:13px;border-radius:0 0 12px 12px">
          出发前请携带有效身份证件，提前到站检票。</td></tr>
      </table></div>`,
  })
  const header = article.locator(".reader-layout-cell").first()
  const row = article.locator(".reader-layout-row")
  const cells = row.nth(2).locator("td")
  const original = async () => {
    await expect(header).toHaveAttribute("colspan", "2")
    await expect(header).toHaveCSS("background-color", "rgb(34, 77, 68)")
    await expect(header).toHaveCSS("color", "rgb(255, 255, 255)")
    await expect(row.nth(3).locator(".reader-layout-cell")).toHaveCSS("border-top-style", "dashed")
    await expect(cells.first()).toHaveCSS("display", "table-cell")
    const left = (await cells.first().boundingBox())!
    const right = (await cells.last().boundingBox())!
    expect(left.y).toEqual(right.y)
    expect(left.x + left.width).toBeCloseTo(right.x)
    expect((await row.nth(1).locator("td").last().boundingBox())!.x).toBeCloseTo(right.x)
    expect(await article.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  }
  const settings = page.getByRole("button", { name: "设置", exact: true })
  const layout = page.getByRole("radiogroup", { name: "邮件排版" })
  const keep = layout.getByRole("radio", { name: "保留原版式" })
  const reflow = layout.getByRole("radio", { name: "重新排版" })
  await original()
  await page.screenshot({ path: info.outputPath("original-layout.png"), animations: "disabled" })
  await settings.click()
  await expect(keep).toBeChecked()
  await page.screenshot({ path: info.outputPath("layout-settings.png"), animations: "disabled" })
  await reflow.click()
  await expect(reflow).toBeChecked()
  await page.keyboard.press("Escape")
  await expect(article.locator(".reader-reflow")).toBeVisible()
  await expect(header).toHaveCSS("background-color", "rgba(0, 0, 0, 0)")
  await expect(article.locator("[style]")).toHaveCount(0)
  await expect(cells.first()).toHaveCSS("display", "table-cell")
  expect((await row.nth(1).locator("td").last().boundingBox())!.x).toBeCloseTo(
    (await cells.last().boundingBox())!.x,
  )
  await expect(article.getByRole("columnheader", { name: "车次" })).toBeVisible()
  await expect(article.locator(".reader-table table")).toHaveCSS("display", "table")
  await page.screenshot({ path: info.outputPath("reflow-layout.png"), animations: "disabled" })
  const popup = page.waitForEvent("popup")
  await page.getByRole("button", { name: "独立窗口" }).click()
  const separate = await popup
  await expect(separate.locator(".reader-reflow .reader-layout-cell").first()).toHaveCSS(
    "display",
    "table-cell",
  )
  await separate.close()
  await page.getByRole("button", { name: "查看纯文本" }).click()
  await expect(article).toContainText("请在周四前确认")
  await page.getByRole("button", { name: "查看排版" }).click()
  await expect(article.locator(".reader-reflow")).toBeVisible()
  await page.reload()
  await page
    .getByRole("navigation")
    .getByRole("button", { name: /^收件箱/ })
    .click()
  await page.locator(".mail-row").first().click()
  await expect(article.locator(".reader-reflow")).toBeVisible()
  await settings.click()
  await expect(reflow).toBeChecked()
  await keep.click()
  await page.keyboard.press("Escape")
  await original()
  await page.setViewportSize({ width: 360, height: 820 })
  await expect(page.locator(".mail-divider")).toHaveCount(0)
  await original()
})

for (const dark of [false, true]) {
  test(`newsletter keeps the original foreground, background and spacing in ${dark ? "dark" : "light"} mode`, async ({
    page,
  }, info) => {
    const headline = "23 predictions for AI in 2027"
    const message = {
      subject: headline,
      fromName: "Think Newsletter",
      from: "newsletter@example.org",
      cc: undefined,
      attachments: [],
      preview: "The top news stories in enterprise tech",
      richBody: `<div style="background:white;padding:36px">
        <table role="presentation" style="background-color:#fff"><tr>
          <td style="font-size:12px;text-align:center;background:#e1e1e1;color:#555;padding:12px 8px">View this email within a webpage</td>
        </tr><tr><td bgcolor="white" style="padding:32px">
          <div><b>think</b> newsletter</div>
          <div style="color:#555">The top news stories in enterprise tech</div>
          <h1>${headline}</h1>
          <div style="font-size:12px">Tuesday, December 22, 2026</div>
        </td></tr>
        <tr><td style="background-color:navy;color:white;padding:20px;text-align:center">
          <span style="color:#fafafa">See what’s next</span>
        </td></tr>
        <tr><td>Today’s top story, from reporter Sascha Brodsky:</td></tr>
        <tr><td style="padding:42px"><div>&nbsp;&zwnj;</div><br><img src="${tracker}banner"></td></tr>
        <tr><td><p>From AI agents auditioning for work to robots searching for disaster survivors,
          <mark>2027</mark> could bring unexpected developments.</p></td></tr></table></div>`,
    }
    const { article, remote } = await openMessage(page, message, dark)
    await expect(article.locator("table.reader-layout")).toHaveCount(1)
    await expect(article.locator("tr.reader-layout-row")).toHaveCount(6)
    await expect(article.locator("mark")).toHaveText("2027")
    const cells = article.locator("td.reader-layout-cell")
    const banner = cells.first()
    await expect(banner).toHaveCSS("background-color", "rgb(225, 225, 225)")
    await expect(banner).toHaveCSS("color", "rgb(85, 85, 85)")
    await expect(cells.nth(1)).toHaveCSS("background-color", "rgb(255, 255, 255)")
    await expect(cells.nth(2)).toHaveCSS("background-color", "rgb(0, 0, 128)")
    await expect(cells.nth(2).locator("span")).toHaveCSS("color", "rgb(250, 250, 250)")
    await expect(cells.nth(2)).toHaveCSS("border-top-width", "0px")
    await expect(banner).toHaveCSS("padding-top", "12px")
    await expect(banner).toHaveCSS("padding-left", "8px")
    await expect(banner).toHaveCSS("text-align", "center")
    await expect(article.getByRole("heading", { name: headline })).toBeVisible()
    expect(remote).toEqual([])
    await page.screenshot({ path: info.outputPath("newsletter-paper.png"), animations: "disabled" })
    if (!dark) {
      const popup = page.waitForEvent("popup")
      await page.getByRole("button", { name: "独立窗口" }).click()
      const separate = await popup
      const popupBanner = separate.locator(".reader-formatted td").nth(2)
      await expect(popupBanner).toHaveCSS("background-color", "rgb(0, 0, 128)")
      await expect(popupBanner).toHaveCSS("border-top-width", "0px")
      await separate.close()
    } else {
      await page.getByRole("button", { name: "Settings", exact: true }).click()
      const layout = page.getByRole("radiogroup", { name: "Message layout" })
      await expect(layout.getByRole("radio", { name: "Original" })).toBeChecked()
      await layout.getByRole("radio", { name: "Reflow" }).click()
      await page.keyboard.press("Escape")
      await expect(article.locator(".reader-paper")).toHaveCount(0)
      await expect(article.locator("tr.reader-layout-row")).toHaveCount(5)
      await expect(banner).toHaveCSS("display", "block")
      await expect(banner).toHaveCSS("background-color", "rgba(0, 0, 0, 0)")
      await expect(banner).toHaveCSS("color", await article.evaluate((el) => getComputedStyle(el).color))
      await expect(article.locator("mark")).toHaveText("2027")
      expect(remote).toEqual([])
    }
  })
}

test("inspect headers, switch between formatted and plain mail and isolate sender markup", async ({
  page,
}, info) => {
  const untrusted = `
    <style>@import url('${tracker}sheet');body {display:none}</style>
    <link rel="preload" as="image" href="${tracker}preload">
    <script>document.body.dataset.sender = 'executed'</script>
    <form action="${tracker}submit"><button>Submit</button></form>
    <iframe src="${tracker}frame"></iframe>
    <img src="${tracker}pixel" srcset="${tracker}set" onerror="document.body.dataset.sender='executed'">
    <svg onload="document.body.dataset.sender='executed'"><image href="${tracker}svg"></image></svg>
    <a href="javascript:alert(1)"><span id="spoof" style="position:fixed;background:url('${tracker}css')"> </span></a>
  `
  const { article, remote } = await openMessage(page, { richBody: formatted + untrusted })
  const details = page.getByRole("button", { name: "发给 lin@example.com" })
  await expect(details).toHaveAttribute("aria-expanded", "false")
  await details.click()
  await expect(details).toHaveAttribute("aria-expanded", "true")
  await expect(page.locator(".reader-details")).toContainText("siyuan@example.com")
  await expect(page.locator(".reading")).toContainText("xia@example.com")
  await expect(page.locator(".reading")).not.toContainText("secret@example.com")
  await details.click()
  await expect(page.locator(".reader-details")).toBeHidden()
  await expect(article.locator("tbody tr")).toHaveCount(2)
  await expect(article.locator("p").nth(1)).toHaveCSS("color", "rgb(66, 104, 95)")
  await expect(article.locator("blockquote")).toContainText("最新原型")
  await expect(article.locator("img")).toHaveAttribute("src", "data:image/png;base64," + png)
  await expect(
    article.locator("iframe,script,link,svg,style,form,a,[id],[onerror],[style*=url]"),
  ).toHaveCount(0)
  await expect(article).not.toContainText("Private editor content")
  await page.screenshot({ path: info.outputPath("reader-detail.png"), animations: "disabled" })
  const popup = page.waitForEvent("popup")
  await page.getByRole("button", { name: "独立窗口" }).click()
  const separate = await popup
  await expect(separate.locator("tbody tr")).toHaveCount(2)
  await expect(separate.locator("body script, iframe, [onerror]")).toHaveCount(0)
  await separate.close()
  await page.getByRole("button", { name: "查看纯文本" }).click()
  await expect(article.getByRole("table")).toHaveCount(0)
  await expect(article.locator("blockquote")).toHaveText("收到，我会及时回复。")
  const link = article.getByRole("link", { name: "https://example.invalid/plan", exact: true })
  await expect(link).toHaveAttribute("rel", /noopener noreferrer/)
  await page.getByRole("button", { name: "查看排版" }).click()
  await expect(article.getByRole("table")).toBeVisible()
  const prev = page.getByRole("button", { name: "上一封" })
  const next = page.getByRole("button", { name: "下一封" })
  await expect(prev).toBeDisabled()
  await next.click()
  await expect(page.getByRole("heading", { name: "Agenda" })).toBeVisible()
  await expect(next).toBeDisabled()
  await prev.click()
  await expect(page.getByRole("heading", { name: "新版首页 · 设计评审" })).toBeVisible()
  expect(await page.locator("body").getAttribute("data-sender")).toBeNull()
  expect(remote).toEqual([])
})

for (const width of [1280, 360]) {
  test(`message controls stay in place while a long email scrolls at ${width}px`, async ({ page }, info) => {
    const sections = ["导航交互", "移动端布局", "深色模式", "多语言适配", "无障碍", "上线检查"]
    const checklist = sections.map(
      (title) => `<h3>${title}</h3><p>请在评审前核对最新原型，并在对应的设计稿上标注修改意见。</p>
        <ul><li>确认本周的修改范围</li><li>记录需要跟进的问题和负责人</li></ul>`,
    )
    const { article } = await openMessage(page, { richBody: formatted + checklist.join("") })
    await page.setViewportSize({ width, height: 800 })
    const toolbar = page.locator(".reader-top")
    const subject = page.getByRole("heading", { name: "新版首页 · 设计评审" })
    await expect(subject).toBeInViewport()
    await article.locator("p").first().hover()
    const before = await toolbar.boundingBox()
    await page.mouse.wheel(0, 500)
    await expect(subject).not.toBeInViewport()
    await expect(toolbar).toBeInViewport({ ratio: 1 })
    expect(await toolbar.boundingBox()).toEqual(before)
    await page.screenshot({ path: info.outputPath(`reader-scrolled-${width}.png`), animations: "disabled" })
    await page.getByRole("button", { name: "下一封" }).click()
    await expect(page.getByRole("heading", { name: "Agenda" })).toBeInViewport()
  })
}

test("preview local text and raster attachments and download the original bytes", async ({ page }) => {
  const { article, remote } = await openMessage(page, { richBody: "<script>ignored</script>" })
  await expect(article).toContainText("请在周四前确认。")
  await expect(page.getByRole("button", { name: "查看纯文本" })).toHaveCount(0)
  const files = page.getByRole("region", { name: "邮件附件" })
  await files.getByRole("button", { name: "预览附件 议程.txt" }).click()
  const preview = page.getByRole("dialog", { name: "附件预览" })
  await expect(preview.locator("pre")).toHaveText(notes)
  await expect(preview.locator("img")).toHaveCount(0)
  await page.keyboard.press("Escape")
  await expect(preview).toHaveCount(0)
  await files.getByRole("button", { name: "预览附件 mark.png" }).click()
  await expect(preview.getByRole("img", { name: "mark.png" })).toHaveAttribute(
    "src",
    "data:image/png;base64," + icon,
  )
  await preview.getByRole("button", { name: "关闭" }).click()
  const pending = page.waitForEvent("download")
  await files.getByRole("link", { name: "议程.txt" }).click()
  const download = await pending
  expect(download.suggestedFilename()).toBe("议程.txt")
  expect(await readFile(await download.path(), "utf8")).toBe(notes)
  expect(remote).toEqual([])
})

test("English dark reading layout wraps long headers and wide tables on a narrow screen", async ({
  page,
}, info) => {
  const name = "launch-".repeat(10) + "plan.pdf"
  const { article } = await openMessage(
    page,
    {
      subject: "Release notes and rollout checklist",
      fromName: "Design Studio",
      to: "lin@example.com, delivery@example.com",
      cc: undefined,
      richBody:
        '<p style="color:black;background-color:white">Please check the release plan.</p><table><tr>' +
        ["Milestone", "Target date", "Owner", "Details", "Tickets", "Status"]
          .map((label) => "<th>" + label + "</th>")
          .join("") +
        "</tr></table>",
      attachments: [{ name, data: "cGRm" }],
    },
    true,
  )
  await page.setViewportSize({ width: 360, height: 800 })
  await page.getByRole("button", { name: /^To lin@example.com/ }).click()
  await expect(article.locator("p")).toHaveCSS("background-color", "rgb(255, 255, 255)")
  await expect(article.locator("p")).toHaveCSS("color", "rgb(0, 0, 0)")
  await expect(page.getByRole("button", { name: "Show plain text" })).toBeInViewport()
  await expect(page.getByRole("link", { name })).toBeVisible()
  const table = article.locator(".reader-table")
  expect(await table.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true)
  expect(
    await table
      .locator("th")
      .first()
      .evaluate((el) => {
        // The adjacent two-word heading may wrap. "Milestone" itself must not.
        const range = document.createRange()
        range.selectNodeContents(el)
        return range.getClientRects().length
      }),
  ).toBe(1)
  for (const selector of [".mail-pane", ".reader-top", ".reading"]) {
    expect(await page.locator(selector).evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  }
  await page.screenshot({ path: info.outputPath("reader-detail-mobile.png"), animations: "disabled" })
})
