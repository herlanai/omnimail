import { expect, test, type Page } from "@playwright/test"
import type { Account } from "../src/api"

const googleId = "12345-example.apps.googleusercontent.com"
const user = "writer@demo.invalid"
const gmail = "oauth@demo.invalid"

// These UI tests intercept credential and OAuth calls. They must never open a
// real sign-in page, touch the system keychain or contact a mail provider.
async function settings(page: Page, accounts: Account[] = []) {
  const calls: { method: string; params: Record<string, unknown> }[] = []
  let cancel: (() => void) | undefined
  let googleClientId = accounts.some((a) => a.google) ? googleId : ""
  await page.route("**/omniweb/v1/call", async (route) => {
    const { id, method, params } = route.request().postDataJSON()
    if (method === "app.state") {
      const response = await route.fetch()
      const data = await response.json()
      data.result.googleClientId = googleClientId
      data.result.accounts.push(...accounts)
      return route.fulfill({ response, json: data })
    }
    if (!/^(account|google)\./.test(method)) return route.continue()
    calls.push({ method, params })
    let error = ""
    if (method === "google.configure") googleClientId = params.clientId
    if (method === "google.connect") {
      await new Promise<void>((resolve) => {
        cancel = resolve
      })
      error = "Google 授权已取消"
    }
    if (method === "google.cancel") cancel?.()
    await route.fulfill({ json: { v: 1, id, result: { error } } })
  })
  await page.goto("/")
  await page.getByRole("button", { name: "设置", exact: true }).click()
  const dialog = page.getByRole("dialog")
  await expect(dialog).toBeVisible()
  return { dialog, calls }
}

test("server presets, STARTTLS and IMAP-only payloads", async ({ page }, info) => {
  const { dialog, calls } = await settings(page)
  await page.screenshot({ path: info.outputPath("settings.png") })
  await dialog.getByRole("button", { name: "添加邮箱" }).click()
  await dialog.getByLabel("邮箱地址", { exact: true }).fill("writer@qq.com")
  const imap = dialog.getByLabel("IMAP 服务器")
  const smtp = dialog.getByLabel("SMTP 服务器")
  await expect(imap).toHaveValue("imap.qq.com")
  await expect(smtp).toHaveValue("smtp.qq.com")
  await dialog.getByRole("combobox", { name: "服务商预设" }).click()
  await dialog.getByRole("option", { name: "网易 163" }).click()
  await expect(imap).toHaveValue("imap.163.com")
  await expect(smtp).toHaveValue("smtp.163.com")
  await dialog.getByLabel("邮箱地址", { exact: true }).fill(user)
  await imap.fill("imap.demo.invalid")
  await smtp.fill("smtp.demo.invalid")
  await dialog.getByLabel("客户端授权码", { exact: true }).fill("fixture-only")
  await page.screenshot({ path: info.outputPath("add-account.png") })
  await dialog.getByText("高级设置").click()
  await dialog.getByRole("combobox", { name: "SMTP 加密方式" }).click()
  await dialog.getByRole("option", { name: "STARTTLS" }).click()
  await expect(dialog.getByLabel("SMTP 端口")).toHaveValue("587")
  await dialog.getByLabel("草稿箱文件夹").fill("Drafts")
  await dialog.getByRole("button", { name: "测试连接" }).click()
  await expect(dialog.getByRole("status")).toContainText("SMTP")
  expect(calls).toMatchObject([
    {
      method: "account.test",
      params: {
        edit: false,
        server: {
          email: user,
          host: "imap.demo.invalid",
          port: 993,
          draftsFolder: "Drafts",
          smtpHost: "smtp.demo.invalid",
          smtpPort: 587,
          startTLS: true,
        },
      },
    },
  ])
  await smtp.clear()
  await expect(dialog.getByRole("status")).toHaveCount(0)
  await dialog.getByRole("button", { name: "验证并添加" }).click()
  await expect(dialog).toBeHidden()
  expect(calls.at(-1)?.method).toBe("account.connect")
  expect(calls.at(-1)?.params.server).not.toHaveProperty("smtpHost")
})

test("editing preserves identity and requires credentials after a server change", async ({ page }) => {
  const account = {
    name: "工作",
    email: user,
    local: false,
    google: false,
    unread: 0,
    drafts: 0,
    server: { email: user, host: "imap.demo.invalid", port: 993 },
  }
  const { dialog, calls } = await settings(page, [account])
  await dialog.getByRole("button", { name: "编辑邮箱 " + user }).click()
  await expect(dialog.getByLabel("邮箱地址", { exact: true })).not.toBeEditable()
  const password = dialog.getByLabel("客户端授权码", { exact: true })
  await expect(password).toHaveJSProperty("required", false)
  await dialog.getByLabel("IMAP 服务器").fill("replacement.invalid")
  await expect(password).toHaveJSProperty("required", true)
  await password.fill("fixture-only")
  await dialog.getByRole("button", { name: "保存更改" }).click()
  await expect(dialog).toBeHidden()
  expect(calls).toMatchObject([
    {
      method: "account.connect",
      params: { edit: true, server: { email: user, host: "replacement.invalid" } },
    },
  ])
})

test("imports only installed clients and cancels the matching simulated OAuth flow", async ({
  page,
}, info) => {
  const { dialog, calls } = await settings(page)
  await dialog.getByRole("button", { name: "配置 Google 登录" }).click()
  const file = dialog.getByLabel("导入 Google 桌面应用 JSON")
  const app = { client_id: googleId, client_secret: "dummy-secret" }
  await file.setInputFiles({
    name: "web.json",
    mimeType: "application/json",
    buffer: Buffer.from(JSON.stringify({ web: app })),
  })
  await expect(dialog.getByRole("alert")).toContainText("installed")
  await file.setInputFiles({
    name: "desktop.json",
    mimeType: "application/json",
    buffer: Buffer.from(JSON.stringify({ installed: app })),
  })
  await expect(dialog.getByLabel("Google Client ID")).toHaveValue(googleId)
  await expect(dialog.getByLabel("Google Client Secret")).toHaveAttribute("type", "password")
  expect(calls).toHaveLength(0)
  await page.screenshot({ path: info.outputPath("google-client.png") })
  await dialog.getByRole("button", { name: "保存配置" }).click()
  await expect(dialog.getByText("浏览器授权，无需填写密码")).toBeVisible()
  expect(calls[0]).toMatchObject({
    method: "google.configure",
    params: { clientId: googleId, clientSecret: app.client_secret },
  })
  await dialog.getByRole("button", { name: "使用 Google 登录" }).click()
  await expect(dialog.getByRole("status")).toContainText("系统浏览器")
  await expect.poll(() => calls[1]?.method).toBe("google.connect")
  await dialog.getByRole("button", { name: "取消授权" }).click()
  await expect(dialog.getByRole("alert")).toContainText("取消")
  expect(calls[2]).toEqual({ method: "google.cancel", params: { id: calls[1].params.id } })
})

test("simulated Google reauthorization and optional revocation target the selected address", async ({
  page,
}) => {
  const { dialog, calls } = await settings(page, [
    { name: "Gmail", email: gmail, local: false, google: true, unread: 0, drafts: 0 },
  ])
  await dialog.getByRole("button", { name: "重新授权 Google " + gmail }).click()
  await expect.poll(() => calls[0]?.params.email).toBe(gmail)
  await dialog.getByRole("button", { name: "取消授权" }).click()
  await dialog.getByRole("button", { name: "移除 " + gmail }).click()
  await dialog.getByText("同时撤销 Google 对此应用的授权").click()
  await dialog.getByRole("button", { name: "移除邮箱" }).click()
  await expect(dialog).toBeHidden()
  expect(calls.at(-1)).toMatchObject({ method: "account.remove", params: { email: gmail, revoke: true } })
})

test("language controls translate the mail and OAuth forms", async ({ page }, info) => {
  const { dialog } = await settings(page)
  await dialog.getByRole("radio", { name: "English" }).click()
  await dialog.getByRole("button", { name: "Add account" }).click()
  await expect(dialog.getByLabel("Email address", { exact: true })).toBeVisible()
  await expect(dialog.getByLabel("SMTP server")).toBeVisible()
  await page.screenshot({ path: info.outputPath("add-account-en.png") })
  await dialog.getByRole("button", { name: "Set up Google sign-in" }).click()
  await expect(dialog.getByRole("form", { name: "Google OAuth settings" })).toBeVisible()
  await dialog.getByRole("button", { name: "Back" }).click()
  await dialog.getByRole("button", { name: "Back" }).click()
  await dialog.getByRole("radio", { name: "System" }).click()
  await expect(dialog.getByRole("button", { name: "添加邮箱" })).toBeVisible()
})
