import { useState } from "react"
import { Button, Field, Input, PasswordInput, Select } from "@openvibekit/ceraui"
import { CircleCheck, Inbox, KeyRound, LockKeyhole, Send } from "lucide-react"
import { call, type Account } from "./api"
import { useLocale } from "./locale"
import type { SettingsActions } from "./Settings"

const presets = ["gmail.com", "qq.com", "163.com", "126.com"]

function defaults(provider: string, email: string) {
  const domain = provider === "auto" ? email.split("@")[1]?.trim().toLowerCase() : provider
  const known = presets.includes(domain)
  return {
    host: known ? "imap." + domain : "",
    port: "993",
    smtpHost: known ? "smtp." + domain : "",
    smtpPort: "465",
    startTLS: false,
  }
}

export function AccountForm({
  account,
  busy,
  run,
  back,
  clear,
}: SettingsActions & { account?: Account; back: () => void; clear: () => void }) {
  const { t } = useLocale()
  const original = account?.server
  const [values, setValues] = useState({
    email: account?.email ?? "",
    name: account?.name ?? "",
    preset: account ? "manual" : "auto",
    host: original?.host ?? "",
    port: String(original?.port || 993),
    username: original?.username ?? "",
    folder: original?.draftsFolder ?? "",
    smtpHost: original?.smtpHost ?? "",
    smtpPort: String(original?.smtpPort || 465),
    smtpUsername: original?.smtpUsername ?? "",
    startTLS: original?.startTLS ?? false,
    password: "",
    smtpPassword: "",
  })
  const [tested, setTested] = useState(false)
  const email = values.email.trim()
  const domain = email.split("@")[1]?.toLowerCase()
  const guess = domain ? (domain === "outlook.com" ? "outlook.office365.com" : "imap." + domain) : ""
  const host = values.host.trim() || (values.preset === "auto" ? guess : "")
  const smtp = values.smtpHost.trim()
  const imapChanged =
    !!account &&
    (original?.host !== host ||
      original?.port !== Number(values.port) ||
      (original?.username || "") !== values.username.trim())
  const smtpChanged =
    !!account &&
    !!smtp &&
    (original?.smtpHost !== smtp ||
      original?.smtpPort !== Number(values.smtpPort) ||
      (original?.smtpUsername || "") !== values.smtpUsername.trim() ||
      Boolean(original?.startTLS) !== values.startTLS)
  const needsPassword = !account || imapChanged || smtpChanged

  function change(patch: Partial<typeof values>) {
    setTested(false)
    clear()
    setValues({ ...values, ...patch })
  }
  function setPreset(preset: string) {
    change({ preset, ...(preset === "manual" ? {} : defaults(preset, email)) })
  }
  function setEmail(next: string) {
    const domainChanged = next.split("@")[1]?.toLowerCase() !== domain
    change({ email: next, ...(values.preset === "auto" && domainChanged ? defaults("auto", next) : {}) })
  }
  function submit(test: boolean) {
    setTested(false)
    const input = {
      name: values.name.trim(),
      password: values.password,
      edit: !!account,
      smtpPassword: smtp ? values.smtpPassword : undefined,
      server: {
        email,
        host,
        port: Number(values.port),
        username: values.username.trim(),
        draftsFolder: values.folder.trim(),
        ...(smtp
          ? {
              smtpHost: smtp,
              smtpPort: Number(values.smtpPort),
              smtpUsername: values.smtpUsername.trim(),
              startTLS: values.startTLS,
            }
          : {}),
      },
    }
    void run(test ? "test" : "save", async () => {
      await call(test ? "account.test" : "account.connect", input)
      if (test) setTested(true)
    })
  }

  return (
    <form
      className="form-stack mail-connection"
      onSubmit={(e) => {
        e.preventDefault()
        submit(false)
      }}
    >
      <fieldset disabled={!!busy}>
        <div className="account-fields identity-fields">
          <Field label={t("邮箱地址", "Email address")}>
            <Input
              required
              type="email"
              readOnly={!!account}
              value={values.email}
              autoComplete="off"
              spellCheck={false}
              placeholder="name@company.com"
              onValueChange={setEmail}
            />
          </Field>
          <Field label={t("邮箱别名（可选）", "Alias (optional)")}>
            <Input
              maxLength={36}
              value={values.name}
              placeholder={t("例如，工作邮箱", "e.g. Work")}
              onValueChange={(name) => change({ name })}
            />
          </Field>
          <Field label={t("服务商预设", "Provider")}>
            <Select value={values.preset} aria-label={t("服务商预设", "Provider")} onValueChange={setPreset}>
              <option value="auto">{t("自动识别", "Auto-detect")}</option>
              <option value="gmail.com">Gmail</option>
              <option value="qq.com">{t("QQ 邮箱", "QQ Mail")}</option>
              <option value="163.com">{t("网易 163", "NetEase 163")}</option>
              <option value="126.com">{t("网易 126", "NetEase 126")}</option>
              <option value="manual">{t("手动配置", "Manual")}</option>
            </Select>
          </Field>
        </div>

        <div className="account-fields">
          <section className="server-panel">
            <h3>
              <Inbox size={15} />
              {t("收件服务器", "Incoming mail")}
              <small>IMAP</small>
            </h3>
            <div className="server-fields">
              <Field label={t("IMAP 服务器", "IMAP server")}>
                <Input
                  value={values.host}
                  required={!host}
                  autoComplete="off"
                  spellCheck={false}
                  placeholder={guess || "imap.company.com"}
                  onValueChange={(host) => change({ host, preset: "manual" })}
                />
              </Field>
              <Field label={t("TLS 端口", "TLS port")}>
                <Input
                  type="number"
                  min="1"
                  max="65535"
                  required
                  value={values.port}
                  onValueChange={(port) => change({ port })}
                />
              </Field>
            </div>
          </section>
          <section className="server-panel">
            <h3>
              <Send size={15} />
              {t("发件服务器", "Outgoing mail")}
              <small>SMTP</small>
            </h3>
            <div className="server-fields">
              <Field label={t("SMTP 服务器", "SMTP server")}>
                <Input
                  value={values.smtpHost}
                  autoComplete="off"
                  spellCheck={false}
                  placeholder={t("留空仅用 IMAP", "Blank for IMAP only")}
                  onValueChange={(smtpHost) => change({ smtpHost, preset: "manual", host })}
                />
              </Field>
              <Field label={t("SMTP 端口", "SMTP port")}>
                <Input
                  type="number"
                  min="1"
                  max="65535"
                  required={!!smtp}
                  disabled={!smtp}
                  value={values.smtpPort}
                  onValueChange={(smtpPort) =>
                    change({
                      smtpPort,
                      startTLS: smtpPort === "587" || (smtpPort !== "465" && values.startTLS),
                    })
                  }
                />
              </Field>
            </div>
          </section>
        </div>

        <div className="account-fields">
          <Field label={t("客户端授权码", "App password")}>
            <PasswordInput
              aria-label={t("客户端授权码", "App password")}
              required={needsPassword}
              autoComplete="new-password"
              placeholder={
                needsPassword
                  ? t("授权码或应用专用密码", "Enter app password")
                  : t("留空沿用原授权码", "Blank to keep saved password")
              }
              value={values.password}
              onValueChange={(password) => change({ password })}
              showLabel={t("显示授权码", "Show password")}
              hideLabel={t("隐藏授权码", "Hide password")}
            />
          </Field>
          <Field label={t("SMTP 独立密码（可选）", "SMTP password (optional)")}>
            <PasswordInput
              aria-label={t("SMTP 独立密码", "SMTP password")}
              disabled={!smtp}
              autoComplete="new-password"
              placeholder={
                account && !smtpChanged
                  ? t("留空保留原设置", "Blank to keep current setting")
                  : t("默认使用收件授权码", "Same as app password")
              }
              value={values.smtpPassword}
              onValueChange={(smtpPassword) => change({ smtpPassword })}
              showLabel={t("显示 SMTP 密码", "Show SMTP password")}
              hideLabel={t("隐藏 SMTP 密码", "Hide SMTP password")}
            />
          </Field>
        </div>
        <details>
          <summary>{t("高级设置", "Advanced settings")}</summary>
          <div className="account-fields">
            <Field label={t("IMAP 登录用户名", "IMAP username")}>
              <Input
                value={values.username}
                onValueChange={(username) => change({ username })}
                placeholder={email || t("默认为邮箱地址", "Email address")}
              />
            </Field>
            <Field label={t("SMTP 登录用户名", "SMTP username")}>
              <Input
                disabled={!smtp}
                value={values.smtpUsername}
                onValueChange={(smtpUsername) => change({ smtpUsername })}
                placeholder={email || t("默认为邮箱地址", "Email address")}
              />
            </Field>
            <Field label={t("草稿箱文件夹", "Drafts folder")}>
              <Input
                value={values.folder}
                onValueChange={(folder) => change({ folder })}
                placeholder={t("自动识别", "Auto-detect")}
              />
            </Field>
            <Field label={t("SMTP 加密方式", "SMTP encryption")}>
              <Select
                aria-label={t("SMTP 加密方式", "SMTP encryption")}
                disabled={!smtp}
                value={values.startTLS ? "starttls" : "tls"}
                onValueChange={(v) =>
                  change({
                    startTLS: v === "starttls",
                    smtpPort: ["465", "587"].includes(values.smtpPort)
                      ? v === "starttls"
                        ? "587"
                        : "465"
                      : values.smtpPort,
                  })
                }
              >
                <option value="tls">SSL / TLS</option>
                <option value="starttls">STARTTLS</option>
              </Select>
            </Field>
          </div>
        </details>
      </fieldset>
      {tested ? (
        <div role="status" className="settings-hint verified">
          <CircleCheck size={15} />
          {smtp
            ? t("IMAP 和 SMTP 验证通过，尚未保存。", "IMAP and SMTP verified. Changes are not saved yet.")
            : t("IMAP 验证通过，尚未保存。", "IMAP verified. Changes are not saved yet.")}
        </div>
      ) : (
        <div className="settings-hint">
          {imapChanged || smtpChanged ? <KeyRound size={15} /> : <LockKeyhole size={15} />}
          <span>
            {imapChanged || smtpChanged
              ? t(
                  "服务器、端口或用户名已变更，请重新输入对应的授权码。",
                  "Re-enter the password for each server whose connection details changed.",
                )
              : t(
                  "请先在邮箱开启 IMAP。授权码保存在系统钥匙串，测试连接不会发送邮件。",
                  "Enable IMAP first. Passwords are stored in the system keychain. Connection tests send no email.",
                )}
          </span>
        </div>
      )}
      <div className="actions">
        <Button disabled={!!busy} onClick={back}>
          {t("返回", "Back")}
        </Button>
        <Button
          disabled={!!busy}
          loading={busy === "test"}
          onClick={(e) => {
            if (e.currentTarget.form?.reportValidity()) submit(true)
          }}
        >
          {t("测试连接", "Test connection")}
        </Button>
        <Button type="submit" disabled={!!busy} variant="primary" loading={busy === "save"}>
          {account ? t("保存更改", "Save changes") : t("验证并添加", "Verify and add")}
        </Button>
      </div>
    </form>
  )
}
