import { expect, test } from "@playwright/test"

test("POP3 offline Inbox pages through cached messages and updates the unread count", async ({ page }) => {
  const email = "writer@demo.invalid"
  const offsets: number[] = []
  const messages = Array.from({ length: 51 }, (_, i) => ({
    id: "pop-" + i,
    folder: "inbox",
    from: "sender@demo.invalid",
    fromName: "林沐",
    to: email,
    cc: "",
    bcc: "",
    date: "2026-10-10T12:00:00Z",
    subject: "本机邮件 " + (i + 1),
    preview: "会议纪要",
    body: "",
    unread: i === 50,
    starred: false,
  }))
  const last = messages[50]
  await page.route("**/omniweb/v1/call", async (route) => {
    const { method, id, params } = route.request().postDataJSON()
    const respond = (result: unknown) => route.fulfill({ json: { v: 1, id, result } })
    if (method === "app.state")
      return respond({
        accounts: [
          {
            email,
            name: "林沐",
            local: false,
            unread: last.unread ? 1 : 0,
            drafts: 0,
            server: { email, protocol: "pop3", host: "pop.demo.invalid", port: 995 },
          },
        ],
        prefs: { email, language: "zh-CN", glaze: "ivory", dark: false },
        chats: [],
        contacts: [],
        model: { name: "", url: "", key: false },
        desktop: false,
      })
    if (method === "mail.list") {
      const offset = params.offset ?? 0
      if (!params.cached) offsets.push(offset)
      return respond({
        messages: messages.slice(offset, offset + 50),
        more: offset === 0,
        warning: offset === 0 ? "POP3 收取失败，正在显示本机邮件" : "",
        error: "",
      })
    }
    if (method === "mail.read" && params.id === last.id) {
      last.unread = false
      return respond({ messages: [{ ...last, body: "缓存中的完整正文" }], error: "" })
    }
    return route.abort()
  })
  await page.goto("/")
  const inbox = page.getByRole("navigation").getByRole("button", { name: /^收件箱/ })
  await inbox.click()
  await expect(inbox).toContainText("1")
  await expect(page.getByRole("status")).toContainText("正在显示本机邮件")
  await expect(page.locator(".mail-row")).toHaveCount(50)
  await page.getByRole("button", { name: "加载更多邮件" }).click()
  await expect(page.locator(".mail-row")).toHaveCount(51)
  await expect(page.getByRole("button", { name: "加载更多邮件" })).toHaveCount(0)
  await page.getByRole("searchbox").fill("本机邮件 51")
  await page.locator(".mail-row").click()
  await expect(page.getByText("缓存中的完整正文")).toBeVisible()
  await expect(inbox).not.toContainText("1")
  expect(offsets).toEqual([0, 50])
})

test("cached IMAP rows and adjacent messages are usable while the refresh is pending", async ({ page }) => {
  const email = "cached@demo.invalid"
  const messages = ["产品回访", "上周会议"].map((subject, i) => ({
    id: "imap-" + i,
    folder: "inbox",
    from: "author@demo.invalid",
    fromName: "林沐",
    to: email,
    date: "2026-10-10T12:00:00Z",
    subject,
    preview: "摘要",
    unread: false,
    starred: false,
  }))
  let finish!: () => void
  const pending = new Promise<void>((resolve) => (finish = resolve))
  let syncing = false
  await page.route("**/omniweb/v1/call", async (route) => {
    const { method, id, params } = route.request().postDataJSON()
    const respond = (result: unknown) => route.fulfill({ json: { v: 1, id, result } })
    if (method === "app.state")
      return respond({
        accounts: [
          {
            email,
            name: "林沐",
            local: false,
            unread: 0,
            drafts: 0,
            server: { email, protocol: "imap", host: "imap.demo.invalid", port: 993 },
          },
        ],
        prefs: { email, language: "zh", glaze: "ivory", dark: false },
        contacts: [],
        chats: [],
        model: { name: "", url: "", key: false },
        desktop: false,
      })
    if (method === "mail.list") {
      if (params.cached) return respond({ messages, error: "" })
      syncing = true
      await pending
      return respond({ messages, error: "", warning: "IMAP 同步失败，正在显示本机邮件" })
    }
    if (method === "mail.read") {
      const m = messages.find((x) => x.id === params.id)!
      return respond({ messages: [{ ...m, body: m.subject + "的缓存正文" }], error: "" })
    }
    return route.abort()
  })
  try {
    await page.goto("/")
    await page
      .getByRole("navigation")
      .getByRole("button", { name: /^收件箱/ })
      .click()
    await expect.poll(() => syncing).toBeTruthy()
    await page.locator(".mail-row").first().click()
    await expect(page.getByText("产品回访的缓存正文")).toBeVisible()
    await page.getByRole("button", { name: "下一封", exact: true }).click()
    await expect(page.getByText("上周会议的缓存正文")).toBeVisible()
    await expect(page.getByRole("button", { name: "下一封", exact: true })).toBeDisabled()
    await page.getByRole("button", { name: "上一封", exact: true }).click()
    await expect(page.getByText("产品回访的缓存正文")).toBeVisible()
    finish()
    await page.getByRole("button", { name: "返回列表" }).click()
    await expect(page.getByRole("status")).toContainText("IMAP 同步失败")
  } finally {
    finish()
  }
})
