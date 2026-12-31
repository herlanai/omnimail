import { readFileSync } from "node:fs"
import { expect, test, type Page } from "@playwright/test"
import type { Message } from "../src/api"

const logo = "data:image/png;base64," + readFileSync("assets/mark.png").toString("base64")
const hero = "https://cdn.example.invalid/hero.png?a=1&b=2"
const footer = "https://cdn.example.invalid/footer.png"
const email = "lin@demo.invalid"
const note: Message = {
  id: "newsletter",
  folder: "inbox",
  from: "team@example.invalid",
  fromName: "OmniMail",
  to: email,
  date: "2026-12-28T08:30:00Z",
  unread: false,
  starred: false,
  subject: "OmniMail · 十二月通讯",
  preview: "本月更新",
  body: "本月更新",
  richBody: `<div style="background-color:#edf4f1;color:#24463f;padding:24px">
    <img src="${logo}" width="32" alt="内嵌图标"> OmniMail
    <h2>本月更新</h2>
    <a href="https://example.invalid/news"><img data-reader-image="${hero.replace("&", "&amp;")}" width="112" alt="阅读本月通讯" style="display:block"></a>
    <p>阅读邮件时，可以随时显示或隐藏外部图片。</p>
    <img data-reader-image="${footer}" width="28" alt="团队头像">
    <img data-reader-image="${hero.replace("&", "&amp;")}" width="28" alt="团队标志">
    <img src="https://tracker.example.invalid/pixel"><img data-reader-image="javascript:void(0)">
    </div>`,
}
const next = {
  ...note,
  id: "second",
  headerId: "thread-second",
  subject: "第二封邮件",
  richBody: `<p>本月更新</p><img data-reader-image="${footer}" alt="另一张图片">`,
}

async function openMail(
  page: Page,
  {
    reflow = false,
    wait,
    failOnce = false,
    aiSummary,
  }: {
    reflow?: boolean
    wait?: Promise<void>
    failOnce?: boolean
    aiSummary?: Message["aiSummary"]
  } = {},
) {
  const contacts: string[] = []
  const calls: unknown[] = []
  await page.context().route(/^https?:\/\/[^/]*\.invalid\//, (route) => {
    contacts.push(route.request().url())
    return route.abort()
  })
  await page.route("**/omniweb/v1/events", (route) => route.abort())
  await page.route("**/omniweb/v1/call", async (route) => {
    const { id, method, params } = route.request().postDataJSON()
    const reply = (result: unknown) => route.fulfill({ json: { v: 1, id, result } })
    if (method === "app.state")
      return reply({
        desktop: false,
        accounts: [{ email, name: "林沐", local: true, unread: 0, drafts: 0 }],
        prefs: { email, language: "zh", glaze: "ivory", dark: reflow, reflow },
        model: { name: "", url: "", key: false },
        contacts: [],
        chats: [],
      })
    if (method === "mail.list") return reply({ messages: [note, next], error: "" })
    if (method === "mail.read") {
      const message = params.id === next.id ? next : { ...note, aiSummary }
      return reply({ messages: [message], error: "" })
    }
    if (method === "mail.image") {
      calls.push(params)
      if (wait && params.id === note.id) await wait
      if (params.url === footer && failOnce) {
        failOnce = false
        return reply({ error: "图片加载失败" })
      }
      return reply({ data: logo, error: "" })
    }
    return route.abort()
  })
  await page.goto("/")
  await page
    .getByRole("navigation")
    .getByRole("button", { name: /^收件箱/ })
    .click()
  const row = page.locator(".mail-row").filter({ hasText: note.subject })
  await expect(row).toBeVisible()
  expect(calls).toEqual([])
  await row.click()
  await expect(page.getByRole("article", { name: "邮件正文" })).toBeVisible()
  await expect(page.locator(".reader-images")).toHaveCount(0)
  await expect(page.getByText(/已显示外部图片|已隐藏外部图片|正在加载图片/)).toHaveCount(0)
  return { calls, contacts }
}

async function imageMenu(page: Page) {
  await page.getByRole("button", { name: "更多操作", exact: true }).click()
  const menu = page.getByRole("menu", { name: "邮件菜单" })
  await expect(menu).toBeInViewport({ ratio: 1 })
  return menu
}

test("formatted mail automatically loads images, deduplicates URLs and respects manual hiding", async ({
  page,
}, info) => {
  const { calls, contacts } = await openMail(page)
  const article = page.getByRole("article", { name: "邮件正文" })
  await expect(article.getByAltText("内嵌图标")).toBeVisible()
  await expect(article.locator("img")).toHaveCount(4)
  await expect(article.locator("a img")).toBeVisible()
  await expect(article.getByText("阅读本月通讯")).toBeHidden()
  const q = { email, folder: "inbox", id: note.id }
  expect(calls).toHaveLength(2)
  expect(calls).toEqual(
    expect.arrayContaining([
      { ...q, url: hero },
      { ...q, url: footer },
    ]),
  )
  await expect
    .poll(() =>
      article
        .locator("img")
        .evaluateAll(
          (imgs) =>
            imgs.filter(
              (img) =>
                img instanceof HTMLImageElement &&
                img.naturalWidth > 0 &&
                img.src.startsWith("data:image/png"),
            ).length,
        ),
    )
    .toBe(4)
  await page.screenshot({ path: info.outputPath("reader-loaded.png") })
  const menu = await imageMenu(page)
  await expect(menu.getByRole("menuitem", { name: "重试图片" })).toHaveCount(0)
  await page.screenshot({ path: info.outputPath("reader-image-menu.png"), animations: "disabled" })
  await menu.getByRole("menuitem", { name: "隐藏图片" }).click()
  await expect(menu).toBeHidden()
  await expect(article.locator("img[src]")).toHaveCount(1)
  await expect(article.getByText("阅读本月通讯")).toBeVisible()
  await page.screenshot({ path: info.outputPath("reader-hidden.png") })
  await page.getByRole("button", { name: "查看纯文本" }).click()
  await expect(page.locator(".reader-images")).toHaveCount(0)
  await expect(article.locator("img")).toHaveCount(0)
  const plainMenu = await imageMenu(page)
  await expect(plainMenu.getByRole("menuitem", { name: /^(隐藏|加载|重试)图片$/ })).toHaveCount(0)
  await page.keyboard.press("Escape")
  await page.getByRole("button", { name: "查看排版" }).click()
  await expect(article.locator("img[src]")).toHaveCount(1)
  await (await imageMenu(page)).getByRole("menuitem", { name: "加载图片" }).click()
  await expect(article.locator("img[src]")).toHaveCount(4)
  expect(calls).toHaveLength(2)
  expect(contacts).toEqual([])
})

test("only failed automatic image downloads need a retry", async ({ page }) => {
  const { calls, contacts } = await openMail(page, { failOnce: true })
  await expect(page.getByText("1 张图片加载失败")).toHaveCount(0)
  const article = page.getByRole("article", { name: "邮件正文" })
  await expect(article.getByText("团队头像")).toBeVisible()
  await expect(article.locator("img[src]")).toHaveCount(3)
  expect(calls).toHaveLength(2)
  const menu = await imageMenu(page)
  const retry = menu.getByRole("menuitem", { name: "重试图片" })
  await expect(retry).toContainText("1 张失败")
  await retry.click()
  await expect(menu).toBeHidden()
  await expect(article.locator("img[src]")).toHaveCount(4)
  expect(calls).toHaveLength(3)
  expect(calls[2]).toEqual({ email, folder: "inbox", id: note.id, url: footer })
  expect(contacts).toEqual([])
})

test("reflowed popup loads automatically without undoing a hide in the main reader", async ({
  page,
}, info) => {
  const { calls, contacts } = await openMail(page, { reflow: true })
  await expect(page.locator(".reader-reflow img[src]")).toHaveCount(4)
  await (await imageMenu(page)).getByRole("menuitem", { name: "隐藏图片" }).click()
  const popup = page.waitForEvent("popup")
  await page.getByRole("button", { name: "独立窗口" }).click()
  const view = await popup
  await view.setViewportSize({ width: 410, height: 620 })
  await expect(view.locator(".reader-reflow img[src]")).toHaveCount(4)
  await expect(page.locator(".reader-reflow img[src]")).toHaveCount(1)
  await expect(view.locator(".reader-images")).toHaveCount(0)
  const popupMenu = await imageMenu(view)
  await expect(popupMenu.getByRole("menuitem", { name: "隐藏图片" })).toBeFocused()
  await view.screenshot({ path: info.outputPath("reader-popup-menu.png") })
  await view.keyboard.press("Escape")
  await expect(popupMenu).toBeHidden()
  await (await imageMenu(view)).getByRole("menuitem", { name: "隐藏图片" }).click()
  await expect(view.locator(".reader-reflow img[src]")).toHaveCount(1)
  await (await imageMenu(view)).getByRole("menuitem", { name: "加载图片" }).click()
  await expect(view.locator(".reader-reflow img[src]")).toHaveCount(4)
  expect(calls).toHaveLength(4)
  expect(contacts).toEqual([])
  await view.close()
})

test("the source email menu changes only the linked message", async ({ page }, info) => {
  const { id, headerId, folder, from, date } = next
  await openMail(page, {
    aiSummary: {
      text: "查看通讯插图",
      count: 2,
      links: [{ phrase: "通讯插图", quote: "本月更新", source: { id, headerId, folder, from, date } }],
    },
  })
  const main = page.locator(".reading .reader-body img[src]")
  await expect(main).toHaveCount(4)
  await page.getByRole("button", { name: "通讯插图" }).click()
  const source = page.getByRole("dialog", { name: "来源邮件" })
  await expect(source.locator(".reader-body img[src]")).toHaveCount(1)
  await source.getByRole("button", { name: "更多操作" }).click()
  await source.getByRole("menuitem", { name: "隐藏图片" }).click()
  await expect(source.locator(".reader-body img[src]")).toHaveCount(0)
  await expect(main).toHaveCount(4)
  await source.getByRole("button", { name: "更多操作" }).click()
  await expect(source.getByRole("menuitem", { name: "加载图片" })).toBeInViewport()
  await page.screenshot({ path: info.outputPath("reader-source-menu.png"), animations: "disabled" })
  await page.keyboard.press("Escape")
  await expect(source.getByRole("menu")).toBeHidden()
  await expect(source).toBeVisible()
})

test("switching messages discards pending image loads, even for identical URLs", async ({ page }) => {
  let finish!: () => void
  const wait = new Promise<void>((resolve) => {
    finish = resolve
  })
  const { calls, contacts } = await openMail(page, { reflow: true, wait })
  await expect.poll(() => calls.length).toBe(2)
  await expect(page.getByText("正在加载图片…")).toHaveCount(0)
  await expect(page.getByAltText("内嵌图标")).toBeVisible()
  await page.getByRole("button", { name: "下一封" }).click()
  await expect(page.getByAltText("另一张图片")).toBeVisible()
  finish()
  await expect(page.locator(".reader-reflow img[src]")).toHaveCount(1)
  expect(calls).toHaveLength(3)
  expect(calls[2]).toEqual({ email, folder: "inbox", id: next.id, url: footer })
  expect(contacts).toEqual([])
})

test("hiding while automatic downloads are pending leaves the body and embedded image intact", async ({
  page,
}, info) => {
  let finish!: () => void
  const wait = new Promise<void>((resolve) => {
    finish = resolve
  })
  const { calls } = await openMail(page, { wait, reflow: true })
  await page.setViewportSize({ width: 380, height: 550 })
  await expect.poll(() => calls.length).toBe(2)
  const hide = (await imageMenu(page)).getByRole("menuitem", { name: "隐藏图片" })
  await expect(hide).toContainText("加载中")
  await page.screenshot({ path: info.outputPath("reader-narrow-menu.png"), animations: "disabled" })
  await hide.click()
  finish()
  await expect(page.getByAltText("内嵌图标")).toBeVisible()
  await expect(page.getByText("阅读本月通讯")).toBeVisible()
  await expect(page.locator(".reader-body img[src]")).toHaveCount(1)
})
