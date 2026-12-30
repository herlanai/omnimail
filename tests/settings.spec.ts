import { expect, test, type Page } from "@playwright/test"
import type { Account, State } from "../src/api"
import type { Services } from "../src/services.gen"

const user = "writer@demo.invalid"
const gmail = "writer@gmail.com"
const appPassword = "密码 / 应用专用授权码"
const secret = "fixture-only"

// Simulate all account operations. No connection test can reach a mail
// provider or write credentials to the system keychain.
async function settings(page: Page, accounts: Account[] = [], firstError = "") {
  const calls: { method: string; params: Services["account.connect"]["input"] }[] = []
  const state: State = {
    accounts: [{ email: "lin@example.com", name: "示例", local: true, unread: 0, drafts: 0 }, ...accounts],
    prefs: { email: "lin@example.com", language: "system", glaze: "ivory", dark: false },
    model: { name: "", url: "", key: false },
    contacts: [],
    chats: [],
    desktop: false,
  }
  await page.route("**/omniweb/v1/call", async (route) => {
    const { method, id, params } = route.request().postDataJSON()
    const respond = (result: unknown) => route.fulfill({ json: { v: 1, id, result } })
    if (method === "app.state") return respond(state)
    if (method === "app.preferences") {
      state.prefs = params
      return respond({ error: "" })
    }
    if (!method.startsWith("account.")) return route.abort()
    calls.push({ method, params })
    return respond({ error: calls.length === 1 ? firstError : "" })
  })
  await page.goto("/")
  await page.getByRole("button", { name: "设置", exact: true }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toBeVisible()
  await expect(dialog.getByRole("button", { name: /Google/ })).toHaveCount(0)
  return { dialog, calls }
}

test("automatic hosts, IMAP and SMTP security, custom Drafts folder and tested save", async ({
  page,
}, info) => {
  const { dialog, calls } = await settings(page)
  await page.screenshot({ path: info.outputPath("settings.png"), animations: "disabled" })
  await dialog.getByRole("button", { name: "添加邮箱" }).click()
  const address = dialog.getByLabel("邮箱地址", { exact: true })
  for (const domain of ["qq.com", "163.com", "126.com", "gmail.com"]) {
    await address.fill("writer@" + domain)
    await expect(dialog.getByLabel("IMAP 服务器")).toHaveValue("imap." + domain)
    await expect(dialog.getByLabel("SMTP 服务器")).toHaveValue("smtp." + domain)
  }
  await expect(dialog.getByLabel("IMAP 端口")).toHaveValue("993")
  await expect(dialog.getByLabel("SMTP 端口")).toHaveValue("465")
  await expect(dialog).toContainText("两步验证")
  await dialog.getByLabel("发件人名称").fill("林沐")
  await dialog.getByLabel(appPassword, { exact: true }).fill(secret)
  await dialog.getByLabel("SMTP 独立密码", { exact: true }).fill("outgoing-only")
  await page.screenshot({ path: info.outputPath("add-account.png"), animations: "disabled" })
  for (const [prefix, port] of [
    ["IMAP", "143"],
    ["SMTP", "587"],
  ]) {
    await dialog.getByRole("combobox", { name: prefix + " 连接方式" }).click()
    await dialog.getByRole("option", { name: "STARTTLS", exact: true }).click()
    await expect(dialog.getByLabel(prefix + " 端口")).toHaveValue(port)
  }
  await dialog.getByText("连接与存储说明").click()
  await dialog.getByLabel("草稿箱文件夹").fill("Drafts")
  await dialog.getByRole("button", { name: "保存并测试连接" }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByRole("status")).toContainText("连接测试通过")
  expect(calls).toMatchObject([
    {
      method: "account.connect",
      params: {
        edit: false,
        skipTest: false,
        name: "林沐",
        password: secret,
        smtpPassword: "outgoing-only",
        server: {
          email: gmail,
          protocol: "imap",
          host: "imap.gmail.com",
          port: 143,
          incomingStartTLS: true,
          draftsFolder: "Drafts",
          smtpHost: "smtp.gmail.com",
          smtpPort: 587,
          startTLS: true,
        },
      },
    },
  ])
})

test("Gmail POP preset follows a later address and saves locally without testing", async ({ page }, info) => {
  const { dialog, calls } = await settings(page)
  await dialog.getByRole("button", { name: "添加邮箱" }).click()
  await dialog.getByRole("button", { name: "填入 Gmail POP 配置" }).click()
  await expect(dialog.getByRole("combobox", { name: "收件协议" })).toContainText("POP3")
  const address = dialog.getByLabel("邮箱地址", { exact: true })
  await address.fill("first@gmail.com")
  await expect(dialog.getByLabel("POP3 登录用户名")).toHaveValue("recent:first@gmail.com")
  await address.fill(gmail)
  await dialog.getByLabel("发件人名称").fill("林沐")
  await expect(dialog.getByLabel("POP3 登录用户名")).toHaveValue("recent:" + gmail)
  await expect(dialog.getByLabel("SMTP 登录用户名")).toHaveValue(gmail)
  await expect(dialog.getByRole("combobox", { name: "POP3 连接方式" })).toContainText("SSL/TLS")
  await expect(dialog.getByRole("combobox", { name: "SMTP 连接方式" })).toContainText("STARTTLS")
  await expect(dialog).toContainText("打开或刷新收件箱")
  await expect(dialog).toContainText("启用 POP")
  await expect(dialog).toContainText("只读 IMAP")
  await expect(dialog.getByLabel("草稿箱文件夹")).toHaveCount(0)
  await dialog.getByLabel(appPassword, { exact: true }).fill(secret)
  await page.mouse.move(8, 8)
  await page.screenshot({ path: info.outputPath("gmail-pop.png"), animations: "disabled" })
  expect(calls).toHaveLength(0)
  await dialog.getByRole("button", { name: "保存邮箱", exact: true }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByRole("status")).toContainText("邮箱已保存。")
  expect(calls).toMatchObject([
    {
      method: "account.connect",
      params: {
        edit: false,
        skipTest: true,
        password: secret,
        server: {
          email: gmail,
          protocol: "pop3",
          host: "pop.gmail.com",
          port: 995,
          incomingStartTLS: false,
          username: "recent:" + gmail,
          smtpHost: "smtp.gmail.com",
          smtpPort: 587,
          startTLS: true,
          smtpUsername: gmail,
        },
      },
    },
  ])
  expect(calls[0].params.server).not.toHaveProperty("draftsFolder")
})

test("protocol switching updates ports, retains custom ports and allows incoming-only mail", async ({
  page,
}) => {
  const { dialog, calls } = await settings(page, [], "收件服务器连接失败")
  await dialog.getByRole("button", { name: "添加邮箱" }).click()
  await dialog.getByLabel("邮箱地址", { exact: true }).fill(user)
  const protocol = dialog.getByRole("combobox", { name: "收件协议" })
  await protocol.click()
  await dialog.getByRole("option", { name: /^POP3/ }).click()
  await expect(dialog.getByLabel("POP3 端口")).toHaveValue("995")
  await dialog.getByRole("combobox", { name: "POP3 连接方式" }).click()
  await dialog.getByRole("option", { name: "STARTTLS" }).click()
  await expect(dialog.getByLabel("POP3 端口")).toHaveValue("110")
  await protocol.click()
  await dialog.getByRole("option", { name: /^IMAP/ }).click()
  await expect(dialog.getByLabel("IMAP 端口")).toHaveValue("993")
  await dialog.getByLabel("IMAP 服务器").fill("imap.demo.invalid")
  await dialog.getByLabel("IMAP 端口").fill("2993")
  await dialog.getByRole("combobox", { name: "IMAP 连接方式" }).click()
  await dialog.getByRole("option", { name: "STARTTLS" }).click()
  await expect(dialog.getByLabel("IMAP 端口")).toHaveValue("2993")
  await dialog.getByLabel("SMTP 服务器").fill("smtp.demo.invalid")
  await dialog.getByLabel("SMTP 独立密码", { exact: true }).fill("omit-this")
  await dialog.getByLabel("SMTP 服务器").clear()
  await expect(dialog.getByLabel("SMTP 端口")).toBeDisabled()
  await expect(dialog.getByLabel("SMTP 独立密码", { exact: true })).toBeDisabled()
  await dialog.getByLabel(appPassword, { exact: true }).fill(secret)
  const save = dialog.getByRole("button", { name: "保存并测试连接" })
  await save.click()
  await expect(dialog.getByRole("alert")).toContainText("收件服务器连接失败")
  await expect(dialog.getByLabel(appPassword, { exact: true })).toHaveValue(secret)
  await save.click()
  await expect(dialog).toBeHidden()
  expect(calls).toHaveLength(2)
  for (const { method, params } of calls) {
    expect(method).toBe("account.connect")
    expect(params.skipTest).toBe(false)
    expect(params.server).toMatchObject({
      protocol: "imap",
      host: "imap.demo.invalid",
      port: 2993,
      incomingStartTLS: true,
    })
    expect(params.server).not.toHaveProperty("smtpHost")
    expect(params).not.toHaveProperty("smtpPassword")
  }
})

test("editing preserves identity and requires credentials after a server change", async ({ page }) => {
  const { dialog, calls } = await settings(page, [
    {
      name: "工作",
      email: user,
      local: false,
      unread: 0,
      drafts: 0,
      server: { email: user, host: "imap.demo.invalid", port: 993 },
    },
  ])
  await dialog.getByRole("button", { name: "编辑邮箱 " + user }).click()
  await expect(dialog.getByLabel("邮箱地址", { exact: true })).not.toBeEditable()
  const password = dialog.getByLabel(appPassword, { exact: true })
  await expect(password).toHaveJSProperty("required", false)
  await dialog.getByLabel("IMAP 服务器").fill("replacement.invalid")
  await expect(password).toHaveJSProperty("required", true)
  await password.fill(secret)
  await dialog.getByRole("button", { name: "保存邮箱", exact: true }).click()
  await expect(dialog).toBeHidden()
  expect(calls).toMatchObject([
    {
      method: "account.connect",
      params: { edit: true, skipTest: true, server: { email: user, host: "replacement.invalid" } },
    },
  ])
})

test("legacy Google accounts must enter an app password before conversion", async ({ page }) => {
  const { dialog, calls } = await settings(page, [
    {
      name: "林沐",
      email: gmail,
      local: false,
      google: true,
      unread: 0,
      drafts: 0,
      server: { email: gmail, host: "imap.gmail.com", port: 993, smtpHost: "smtp.gmail.com", smtpPort: 465 },
    },
  ])
  await dialog.getByRole("button", { name: "编辑邮箱 " + gmail }).click()
  const password = dialog.getByLabel(appPassword, { exact: true })
  await expect(password).toHaveJSProperty("required", true)
  await expect(password).toHaveValue("")
  await expect(dialog).toContainText("新的应用专用密码")
  const save = dialog.getByRole("button", { name: "保存并测试连接" })
  await save.click()
  await expect(password).toBeFocused()
  expect(calls).toEqual([])
  await password.fill(secret)
  await save.click()
  await expect(dialog).toBeHidden()
  expect(calls).toMatchObject([
    {
      method: "account.connect",
      params: { password: secret, edit: true, skipTest: false, server: { email: gmail } },
    },
  ])
})

test("English Gmail POP form works on desktop and narrow screens", async ({ page }, info) => {
  const { dialog, calls } = await settings(page)
  await dialog.getByRole("radio", { name: "English" }).click()
  await dialog.getByRole("button", { name: "Add account" }).click()
  await dialog.getByLabel("Email address", { exact: true }).fill(gmail)
  await dialog.getByLabel("Sender name", { exact: true }).fill("Lin Mu")
  await dialog.getByRole("button", { name: "Use Gmail POP settings" }).click()
  await expect(dialog).toContainText("read-only IMAP")
  await expect(dialog.getByLabel("POP3 server")).toHaveValue("pop.gmail.com")
  await expect(dialog.getByLabel("POP3 username")).toHaveValue("recent:" + gmail)
  await expect(dialog.getByLabel("SMTP username")).toHaveValue(gmail)
  await expect(dialog.getByRole("combobox", { name: "Incoming protocol" })).toContainText("Download locally")
  await expect(dialog).toContainText("2-Step Verification")
  await dialog.getByLabel("Password or app password", { exact: true }).fill(secret)
  await page.mouse.move(8, 8)
  await page.screenshot({ path: info.outputPath("gmail-pop-en.png"), animations: "disabled" })
  await page.setViewportSize({ width: 360, height: 740 })
  const panel = dialog.locator(".ce-modal-body")
  await expect.poll(() => panel.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  await expect
    .poll(() => dialog.getByLabel("POP3 username").evaluate((el) => el.scrollWidth <= el.clientWidth))
    .toBe(true)
  await panel.evaluate((el) => (el.scrollTop = 0))
  await page.screenshot({ path: info.outputPath("gmail-pop-en-small.png"), animations: "disabled" })
  await dialog.getByText("Connection and storage").click()
  await expect(dialog.getByRole("button", { name: "Save and test connection" })).toBeEnabled()
  const save = dialog.getByRole("button", { name: "Save account", exact: true })
  await save.scrollIntoViewIfNeeded()
  await expect(save).toBeInViewport()
  await dialog.getByRole("button", { name: "Back", exact: true }).click()
  await dialog.getByRole("radio", { name: "System" }).click()
  await expect(dialog.getByRole("button", { name: "添加邮箱" })).toBeVisible()
  expect(calls).toEqual([])
})

test("DeepSeek defaults are submitted as values and saved custom models take precedence", async ({
  page,
}) => {
  const defaults = { url: "https://api.deepseek.com", name: "deepseek-flash" }
  const secret = "fixture-only"
  const calls: unknown[] = []
  let model = { url: "", name: "", key: false }
  await page.route("https://**", (route) => route.abort())
  await page.route("**/omniweb/v1/call", async (route) => {
    const { id, method, params } = route.request().postDataJSON()
    if (method === "model.configure") {
      calls.push(params)
      return route.fulfill({ json: { v: 1, id, result: { error: "" } } })
    }
    if (method !== "app.state") return route.abort()
    const result = {
      accounts: [{ email: user, name: "示例", local: true, google: false, unread: 0, drafts: 0 }],
      prefs: { email: user, language: "zh", glaze: "ivory", dark: false },
      contacts: [],
      chats: [],
      desktop: false,
      model,
    }
    return route.fulfill({ json: { v: 1, id, result } })
  })
  const dialog = page.getByRole("dialog", { name: "设置", exact: true })
  async function openModel() {
    await page.goto("/")
    await page.getByRole("button", { name: "设置", exact: true }).click()
    await dialog.getByRole("radio", { name: "写作模型" }).click()
  }
  await openModel()
  await expect(dialog.getByLabel("服务地址")).toHaveValue(defaults.url)
  await expect(dialog.getByLabel("模型名称")).toHaveValue(defaults.name)
  await dialog.getByLabel("API 密钥").fill(secret)
  await dialog.getByRole("button", { name: "保存设置" }).click()
  await expect(dialog).toBeHidden()
  expect(calls).toEqual([{ ...defaults, secret }])

  model = { url: "https://custom.invalid/v1", name: "custom-model", key: true }
  await openModel()
  await expect(dialog.getByLabel("服务地址")).toHaveValue(model.url)
  await expect(dialog.getByLabel("模型名称")).toHaveValue(model.name)
  await expect(dialog.getByLabel("API 密钥")).toHaveValue("")
})
