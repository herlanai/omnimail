import { expect, test, type Page } from "@playwright/test"

const home = "lin@example.com"
const work = "studio@example.com"

const prompt = (page: Page) => page.getByRole("textbox", { name: "写信要求" })
const profile = (page: Page) => page.getByRole("button", { name: /^切换邮箱 / })
const draftFolder = (page: Page) =>
  page.getByRole("navigation", { name: "邮箱文件夹" }).getByRole("button", { name: /^草稿箱/ })

// Wait for the real RPC so a reload cannot race optimistic preference changes.
async function rpc(page: Page, method: string, action: () => Promise<void>) {
  const [response] = await Promise.all([
    page.waitForResponse(
      (r) =>
        r.url().endsWith(method === "mail.chat" ? "/omniweb/v1/stream" : "/omniweb/v1/call") &&
        r.request().postDataJSON().method === method,
    ),
    action(),
  ])
  expect(response.ok()).toBeTruthy()
  if (method === "mail.chat") {
    // Chrome discards a consumed stream body. Wait for the client to apply
    // the final result and verify the rendered draft in each scenario.
    await expect(prompt(page)).toBeEnabled()
    await expect(page.locator("main > [role=alert]")).toHaveCount(0)
    return
  }
  const { error, result } = await response.json()
  expect(error).toBeFalsy()
  expect(result.error).toBeFalsy()
}

async function chooseMailbox(page: Page, address: string) {
  if ((await profile(page).getAttribute("aria-label")) === "切换邮箱 " + address) return
  await profile(page).click()
  const menu = page.getByRole("dialog", { name: "选择邮箱" })
  await rpc(page, "app.preferences", () => menu.getByRole("button").filter({ hasText: address }).click())
  await expect(profile(page)).toHaveAccessibleName("切换邮箱 " + address)
}

async function tell(page: Page, instruction: string) {
  await prompt(page).fill(instruction)
  await rpc(page, "mail.chat", () => prompt(page).press("Enter"))
  await expect(prompt(page)).toBeEnabled()
}

test.beforeEach(async ({ page }) => {
  await page.goto("/")
  await expect(prompt(page)).toBeVisible()
  await chooseMailbox(page, home)
})

test.afterEach(async ({ page }) => {
  expect((await page.pageErrors()).map((error) => error.message)).toEqual([])
})

test("opens in chat, composes from a preset and edits the same draft", async ({ page }, info) => {
  await expect(page.getByRole("heading", { name: "今天想给谁写信？" })).toBeInViewport()
  await expect(page.getByRole("button", { name: "发件邮箱 " + home })).toBeInViewport()
  await expect(prompt(page)).toBeInViewport({ ratio: 0.99 })
  for (const title of ["会议邀请", "项目跟进", "商务合作", "感谢邮件"]) {
    await expect(page.getByRole("button", { name: title, exact: true })).toBeInViewport({ ratio: 0.99 })
  }
  await page.locator(".mail-art img").evaluate((img: HTMLImageElement) => img.decode())
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
  await page.screenshot({ path: info.outputPath("welcome.png") })
  await page.getByRole("button", { name: "会议邀请", exact: true }).click()
  await expect(prompt(page)).toHaveValue(/给陈思远.+产品评审会/)
  await rpc(page, "mail.chat", () => page.getByRole("button", { name: /提交写信要求/ }).click())
  const letter = page.locator(".stationery")
  await expect(letter.locator("dd")).toHaveText([home, "siyuan@example.com", "产品评审会"])
  await expect(letter).toContainText("周五下午三点")
  await rpc(page, "mail.chat", () => page.getByRole("button", { name: "语气更正式一些" }).click())
  await expect(letter).toContainText("您好")
  await expect(prompt(page)).toBeInViewport({ ratio: 0.99 })
  await page.screenshot({ path: info.outputPath("draft.png") })
  const original = await letter.locator(".message-body").innerText()
  await page.getByRole("button", { name: "编辑草稿" }).click()
  const editor = page.getByRole("region", { name: "新邮件", exact: true })
  await expect(page.getByRole("radio", { name: "新邮件" })).toBeChecked()
  await expect(editor.getByRole("heading", { name: "编辑草稿" })).toBeVisible()
  await expect(editor.getByRole("button", { name: "发件邮箱 " + home })).toBeVisible()
  await expect(editor.getByLabel("收件人", { exact: true })).toHaveValue("siyuan@example.com")
  await expect(editor.getByLabel("主题", { exact: true })).toHaveValue("产品评审会")
  await expect(editor.getByRole("toolbar", { name: "正文格式" })).toBeVisible()
  const body = editor.getByRole("textbox", { name: "正文", exact: true })
  await expect(body).toHaveText(original, { useInnerText: true })
  await page.screenshot({ path: info.outputPath("edit-chat-draft.png") })
  await body.click()
  await page.keyboard.press("ControlOrMeta+a")
  await page.keyboard.insertText("周五下午三点在会议室见。")
  await expect(body).toHaveText("周五下午三点在会议室见。")
  await rpc(page, "mail.compose", () => editor.getByRole("button", { name: "保存草稿" }).click())
  await expect(editor.getByRole("status")).toHaveText("已保存")
  await editor.getByRole("button", { name: "保存并关闭" }).click()
  const row = page.getByRole("main").getByRole("button", { name: /产品评审会/ })
  await expect(row).toHaveCount(1)
  await row.click()
  await expect(page.locator(".reading .message-body")).toHaveText("周五下午三点在会议室见。")
  await chooseMailbox(page, work)
  await expect(draftFolder(page)).toHaveAttribute("aria-current", "page")
  await expect(page.getByRole("searchbox", { name: "搜索当前文件夹" })).toBeVisible()
  await chooseMailbox(page, home)
})

test("searches the inbox, opens a letter and brings its reply target to chat", async ({ page }) => {
  const inbox = page.getByRole("navigation").getByRole("button", { name: /^收件箱/ })
  await inbox.click()
  await page.getByRole("searchbox", { name: "搜索当前文件夹" }).fill("新版首页设计反馈")
  const rows = page.getByRole("main").locator(".mail-row")
  await expect(rows).toHaveCount(1)
  await rpc(page, "mail.read", () => rows.click())
  await expect(page.locator(".reading")).toContainText("导航和移动端布局")
  await page.getByRole("button", { name: "起草回复" }).click()
  await expect(prompt(page)).toHaveValue(/siyuan@example\.com.*新版首页设计反馈/)
  await expect(prompt(page)).toBeFocused()
})

test("explicit sender overrides selection, persists edits and isolates mailbox contents", async ({
  page,
}, info) => {
  const subject = "周会时间确认"
  const recipient = "abc@xyz.com"
  await tell(page, "我要给 " + recipient + " 写个邮件，主题是" + subject + "，用 " + work + " 邮箱来写")
  const letter = page.locator(".stationery")
  await expect(letter.locator("dd")).toHaveText([work, recipient, subject])
  await expect(profile(page)).toHaveAccessibleName("切换邮箱 " + work)
  await tell(page, "加一句请在本周四之前回复")
  await expect(letter).toContainText("请在本周四之前回复")

  await page.reload()
  await expect(profile(page)).toHaveAccessibleName("切换邮箱 " + work)
  await draftFolder(page).click()
  const row = page.getByRole("main").getByRole("button").filter({ hasText: subject })
  await expect(row).toHaveCount(1)
  await row.click()
  await expect(page.getByRole("heading", { name: subject })).toBeVisible()
  const reading = page.locator(".reading")
  await expect(reading).toContainText(work)
  await expect(reading).toContainText(recipient)
  await expect(reading).toContainText("请在本周四之前回复")
  await page.screenshot({ path: info.outputPath("reopened.png") })

  await chooseMailbox(page, home)
  await page.getByRole("searchbox", { name: "搜索当前文件夹" }).fill(subject)
  await expect(page.getByText("没有匹配的邮件")).toBeVisible()
  await chooseMailbox(page, work)
  await expect(row).toHaveCount(1)
  await chooseMailbox(page, home)
})

test("asks about an unknown sender and keeps the draft after chat deletion", async ({ page }) => {
  const subject = "新画册打样"
  await tell(page, "用 unknown@example.org 给林夏写邮件，主题是" + subject)
  await expect(page.locator(".answer")).toContainText("发件邮箱")
  await expect(page.getByRole("button", { name: "已保存至草稿箱" })).toHaveCount(0)
  await tell(page, "改用个人邮箱")
  await expect(page.locator(".stationery dd")).toHaveText([home, "xia@example.com", subject])

  await page.getByRole("button", { name: "新对话" }).click()
  await page.getByRole("button", { name: "搜索对话" }).click()
  const search = page.getByRole("dialog", { name: "搜索对话" })
  await search.getByRole("textbox").fill(subject)
  await search.getByRole("button", { name: subject }).click()
  await expect(page.locator(".stationery")).toContainText(subject)
  const history = page.getByRole("region", { name: "最近对话" })
  await history.getByRole("button", { name: subject, exact: true }).hover()
  await history.getByRole("button", { name: "删除对话 " + subject }).click()
  const confirm = page.getByRole("dialog", { name: "删除这段对话？" })
  await rpc(page, "chat.delete", () => confirm.getByRole("button", { name: "删除对话" }).click())
  await expect(history.getByRole("button", { name: subject, exact: true })).toHaveCount(0)
  await draftFolder(page).click()
  await expect(page.getByRole("main").getByRole("button").filter({ hasText: subject })).toHaveCount(1)
})

test("shows IMAP and model settings, persists the CeraUI glaze and theme", async ({ page }, info) => {
  const openSettings = page.getByRole("button", { name: "设置", exact: true })
  await expect(page.locator(".topbar .glazes, .topbar .right-line")).toHaveCount(0)
  await openSettings.click()
  const settings = page.getByRole("dialog")
  const colors = settings.getByRole("group", { name: "主题色" })
  await expect(colors.getByRole("button")).toHaveCount(5)
  await expect(settings).toContainText(home)
  await expect(settings).toContainText(work)
  await settings.getByRole("button", { name: "添加邮箱" }).click()
  await settings.getByLabel("邮箱地址", { exact: true }).fill("writer@demo.invalid")
  await expect(settings.getByRole("combobox", { name: "收件协议" })).toContainText("IMAP")
  await settings.getByLabel("IMAP 服务器").fill("imap.demo.invalid")
  await expect(settings.getByLabel("IMAP 端口")).toHaveValue("993")
  await expect(settings.getByRole("combobox", { name: "IMAP 连接方式" })).toContainText("SSL/TLS")
  await settings.getByText("连接与存储说明").click()
  await expect(settings.getByLabel("草稿箱文件夹")).toBeVisible()
  await settings.getByRole("button", { name: "返回" }).click()
  await settings.getByRole("radio", { name: "写作模型" }).click()
  await expect(settings).toContainText("本地写作模板")
  await settings.getByLabel("服务地址").fill("http://model.invalid/v1")
  await settings.getByLabel("模型名称").fill("invalid")
  await settings.getByRole("button", { name: "保存设置" }).click()
  await expect(settings.getByRole("alert")).toContainText("HTTPS")
  await settings.getByRole("radio", { name: "邮箱账号" }).click()
  await rpc(page, "app.preferences", () => colors.getByRole("button", { name: "青瓷" }).click())
  await expect(colors.getByRole("button", { pressed: true })).toHaveAccessibleName("青瓷")
  await page.screenshot({ path: info.outputPath("settings-theme.png"), animations: "disabled" })
  await settings.getByRole("button", { name: "关闭" }).click()
  await expect(page.locator(".swatch")).toHaveCount(0)
  await rpc(page, "app.preferences", () => page.getByRole("button", { name: "切换深色" }).click())
  await page.reload()
  await expect(page.locator('[data-cera="dark"][data-cera-glaze="celadon"]')).toBeVisible()
  await page.screenshot({ path: info.outputPath("dark-celadon.png") })
  await page.setViewportSize({ width: 360, height: 740 })
  await openSettings.click()
  await expect(colors.getByRole("button", { name: "青瓷" })).toHaveAttribute("aria-pressed", "true")
  await expect(colors).toBeInViewport({ ratio: 1 })
  await page.screenshot({ path: info.outputPath("mobile-theme.png"), animations: "disabled" })
  await rpc(page, "app.preferences", () => colors.getByRole("button", { name: "象牙白" }).click())
  await settings.getByRole("button", { name: "关闭" }).click()
  await rpc(page, "app.preferences", () => page.getByRole("button", { name: "切换浅色" }).click())
})

test("keeps writing controls in view at minimum desktop and phone sizes", async ({ page }, info) => {
  for (const size of [
    { width: 780, height: 560 },
    { width: 390, height: 844 },
    { width: 360, height: 800 },
  ]) {
    await page.setViewportSize(size)
    await expect(prompt(page)).toBeInViewport({ ratio: 0.99 })
    await expect(page.getByRole("button", { name: /提交写信要求/ })).toBeInViewport({ ratio: 0.99 })
    await expect(page.getByRole("button", { name: "感谢邮件", exact: true })).toBeInViewport({
      ratio: 0.99,
    })
    await expect(page.getByRole("button", { name: "设置", exact: true })).toBeInViewport({ ratio: 0.99 })
    await page.screenshot({ path: info.outputPath("welcome-" + size.width + ".png") })
  }
  await page.getByRole("button", { name: "打开菜单" }).click()
  await expect(profile(page)).toBeInViewport()
  await draftFolder(page).click()
  await expect(page.getByRole("searchbox", { name: "搜索当前文件夹" })).toBeInViewport()
  await expect(profile(page)).toBeHidden()
  await page
    .getByRole("main")
    .getByRole("button", { name: /设计方案反馈/ })
    .click()
  await expect(page.getByRole("button", { name: "编辑草稿" })).toBeInViewport()
  await page.screenshot({ path: info.outputPath("mobile-reading.png") })
})

test("uses saved contacts by name and creates another letter without overwriting the first", async ({
  page,
}) => {
  await page.getByRole("button", { name: "添加收件人" }).click()
  const picker = page.getByRole("dialog", { name: "添加收件人" })
  await picker.getByLabel("收件人邮箱").fill("ming@example.org")
  await picker.getByLabel("联系人姓名").fill("李明")
  await rpc(page, "contact.update", () => picker.getByRole("button", { name: "使用该地址" }).click())
  await expect(prompt(page)).toHaveValue(/ming@example.org/)
  await page.reload()
  await tell(page, "给李明写邮件，主题是新品试用，告诉他周五可以来体验")
  await expect(page.locator(".stationery")).toContainText("ming@example.org")
  await tell(page, "再给林夏写封邮件，主题是展会安排，告诉她周一见")
  await expect(page.locator(".stationery")).toContainText("周一见")
  await draftFolder(page).click()
  await expect(page.locator(".mail-row").filter({ hasText: "新品试用" })).toHaveCount(1)
  await expect(page.locator(".mail-row").filter({ hasText: "展会安排" })).toHaveCount(1)
})
