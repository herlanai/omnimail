import { useState } from "react"
import { Button, Field, FileInput, Input, PasswordInput, Surface } from "@openvibekit/ceraui"
import { ExternalLink, KeyRound, LockKeyhole } from "lucide-react"
import { call } from "./api"
import { useLocale } from "./locale"
import type { SettingsActions } from "./Settings"

export function GoogleLogin({
  configured,
  busy,
  login,
  configure,
  cancel,
  cancelling,
}: {
  configured: boolean
  busy: SettingsActions["busy"]
  login: () => void
  configure: () => void
  cancel: () => void
  cancelling: boolean
}) {
  const pending = busy === "google"
  const { t } = useLocale()
  return (
    <Surface className="google-login" role="region" aria-label={t("Google 邮箱授权", "Google sign-in")}>
      <div className="provider-summary">
        <span className="provider-mark" aria-hidden="true">
          G
        </span>
        <div>
          <strong>Gmail</strong>
          <small>{t("Google Workspace 也可用", "Also for Google Workspace")}</small>
        </div>
        {pending ? (
          <Button size="sm" onClick={cancel} loading={cancelling}>
            {t("取消授权", "Cancel sign-in")}
          </Button>
        ) : (
          <Button size="sm" disabled={!!busy} onClick={login}>
            {t("使用 Google 登录", "Sign in with Google")}
            <ExternalLink size={14} />
          </Button>
        )}
      </div>
      {pending ? (
        <p role="status">
          {t(
            "请在系统浏览器中完成 Google 授权。最多等待 5 分钟，关闭设置将取消本次登录。",
            "Finish signing in with Google in your browser within five minutes. Closing settings cancels this attempt.",
          )}
        </p>
      ) : (
        <div className="google-details">
          <span>
            {configured
              ? t("浏览器授权，无需填写密码", "Authorize in your browser")
              : t("首次登录请先配置桌面应用", "Set up your desktop app first")}
          </span>
          <button className="setup-link" disabled={!!busy} onClick={configure}>
            {t("配置 Google 登录", "Set up Google sign-in")}
          </button>
        </div>
      )}
    </Surface>
  )
}

export function GoogleSetup({
  clientId,
  locked,
  back,
  busy,
  run,
}: SettingsActions & { clientId: string; locked: boolean; back: () => void }) {
  const { t } = useLocale()
  const [id, setId] = useState(clientId)
  const [secret, setSecret] = useState("")
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState("")
  const reuse = !!clientId && clientId === id.trim()

  // Only import the desktop client's ID and secret. Endpoints are selected by Go.
  async function importDesktop(file?: File) {
    if (!file) return
    setError("")
    setLoading(true)
    try {
      if (file.size > 64 * 1024) {
        setError(
          t(
            "请使用不超过 64 KB 的 Google OAuth 客户端 JSON。",
            "Choose a Google OAuth client JSON file up to 64 KB.",
          ),
        )
        return
      }
      const { installed } = JSON.parse(await file.text())
      if (
        typeof installed?.client_id !== "string" ||
        !installed.client_id.trim() ||
        typeof installed?.client_secret !== "string" ||
        !installed.client_secret.trim()
      ) {
        setError(
          t(
            "请选择 Google 桌面应用的 JSON，需包含 installed 中的客户端 ID 和密钥。",
            "Choose a Google desktop app JSON file with a client ID and secret under installed.",
          ),
        )
        return
      }
      if (locked && installed.client_id.trim() !== clientId) {
        setError(
          t(
            "此应用仍有关联的 Google 账号，不能更换客户端 ID。",
            "The client ID cannot change while Google accounts are connected.",
          ),
        )
        return
      }
      setId(installed.client_id.trim())
      setSecret(installed.client_secret.trim())
    } catch {
      setError(
        t(
          "无法读取配置。请检查文件是否为有效的 JSON。",
          "Unable to read this file. Check that it contains valid JSON.",
        ),
      )
    } finally {
      setLoading(false)
    }
  }

  return (
    <form
      className="form-stack"
      aria-label={t("Google OAuth 配置", "Google OAuth settings")}
      onSubmit={(e) => {
        e.preventDefault()
        if (loading || error) return
        void run("configure", () =>
          call("google.configure", { clientId: id.trim(), clientSecret: secret.trim() }),
        )
      }}
    >
      <div className="from-line">
        <KeyRound size={17} />
        {t("Google OAuth 桌面应用", "Google OAuth desktop app")}
      </div>
      <p>
        {t(
          "在 Google Cloud 中创建「桌面应用」类型的 OAuth 客户端。可导入下载的 JSON，或手动填写下面两项。",
          "Create a Desktop app OAuth client in Google Cloud. Import the downloaded JSON file or enter the two values below.",
        )}
      </p>
      <FileInput
        aria-label={t("导入 Google 桌面应用 JSON", "Import Google desktop app JSON")}
        accept=".json,application/json"
        lang={t("zh-CN", "en")}
        buttonLabel={t("导入 JSON", "Import JSON")}
        emptyLabel={t("从本机选择配置文件", "Choose a local file")}
        disabled={loading || !!busy}
        onChange={(e) => void importDesktop(e.currentTarget.files?.[0])}
      />
      {error && <p role="alert">{error}</p>}
      <Field label={t("客户端 ID", "Client ID")}>
        <Input
          aria-label="Google Client ID"
          required
          autoComplete="off"
          spellCheck={false}
          readOnly={locked}
          disabled={loading || !!busy}
          value={id}
          placeholder="…apps.googleusercontent.com"
          onValueChange={(v) => {
            setError("")
            setId(v)
          }}
        />
      </Field>
      <Field label={t("客户端密钥", "Client secret")}>
        <PasswordInput
          aria-label="Google Client Secret"
          required={!reuse}
          autoComplete="new-password"
          showLabel={t("显示密钥", "Show secret")}
          hideLabel={t("隐藏密钥", "Hide secret")}
          disabled={loading || !!busy}
          value={secret}
          placeholder={
            reuse
              ? t("已保存，留空沿用", "Blank to keep the saved secret")
              : t("填写桌面应用的 Client Secret", "Your desktop app’s client secret")
          }
          onValueChange={(v) => {
            setError("")
            setSecret(v)
          }}
        />
      </Field>
      <div className="settings-hint">
        <LockKeyhole size={14} />
        <span>
          {locked
            ? t(
                "现有 Google 邮箱共用此配置，移除关联账号后才能更换客户端 ID。",
                "Disconnect all Google accounts before changing the client ID.",
              )
            : t(
                "所有 Google 邮箱共用此配置。保存后，返回邮箱设置即可登录。",
                "All Google accounts share this configuration. Save it to enable sign-in.",
              )}
        </span>
      </div>
      <div className="actions">
        <Button disabled={!!busy} onClick={back}>
          {t("返回", "Back")}
        </Button>
        <Button type="submit" loading={busy === "configure"} disabled={loading || !!error} variant="primary">
          {t("保存配置", "Save configuration")}
        </Button>
      </div>
    </form>
  )
}
