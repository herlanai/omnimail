import { useState } from "react"
import { Button, Field, Input, PasswordInput, Select } from "@openvibekit/ceraui"
import { ChevronDown, Download, Inbox, KeyRound, LockKeyhole, Mail, Send } from "lucide-react"
import { call, type Account } from "./api"
import { useLocale } from "./locale"
import type { SettingsActions } from "./Settings"

type Protocol = "imap" | "pop3"
type Server = { host?: string; port: string; startTLS: boolean; username?: string }
const ports = {
  imap: { tls: "993", starttls: "143" },
  pop3: { tls: "995", starttls: "110" },
  smtp: { tls: "465", starttls: "587" },
}

function presets(email: string, protocol: Protocol) {
  const domain = email.split("@")[1]?.toLowerCase()
  const provider = domain === "googlemail.com" ? "gmail.com" : domain
  if (["gmail.com", "qq.com", "163.com", "126.com"].includes(provider))
    return { incoming: (protocol === "imap" ? "imap." : "pop.") + provider, outgoing: "smtp." + provider }
  if (provider === "outlook.com") return { incoming: "outlook.office365.com", outgoing: "" }
  return { incoming: "", outgoing: "" }
}

function ServerPanel({
  protocol,
  server,
  change,
}: {
  protocol: Protocol | "smtp"
  server: Required<Server>
  change: (fields: Partial<Server>) => void
}) {
  const { t } = useLocale()
  const smtp = protocol === "smtp"
  const prefix = protocol.toUpperCase()
  const inactive = smtp && !server.host.trim()
  const standard = ports[protocol]
  return (
    <fieldset className="server-panel">
      <legend>
        {smtp ? <Send size={15} /> : <Inbox size={16} />}
        {smtp ? t("发件服务器", "Outgoing mail") : t("收件服务器", "Incoming mail")}
        <small>{prefix}</small>
      </legend>
      <div className="server-host-row">
        <Field label={t("服务器", "Server")}>
          <Input
            aria-label={prefix + t(" 服务器", " server")}
            autoComplete="off"
            spellCheck={false}
            value={server.host}
            required={!smtp}
            pattern={smtp ? undefined : ".*\\S.*"}
            placeholder={
              smtp
                ? t("留空仅收件", "Blank to receive only")
                : protocol === "imap"
                  ? "imap.example.com"
                  : "pop.example.com"
            }
            onValueChange={(host) => change({ host })}
          />
        </Field>
        <Field label={t("端口", "Port")}>
          <Input
            aria-label={prefix + t(" 端口", " port")}
            type="number"
            inputMode="numeric"
            required={!inactive}
            min={1}
            max={65535}
            value={server.port}
            disabled={inactive}
            onValueChange={(port) =>
              change({
                port,
                startTLS: port === standard.starttls || (port !== standard.tls && server.startTLS),
              })
            }
          />
        </Field>
      </div>
      <div className="server-login-row">
        <Field label={t("登录用户名", "Username")}>
          <Input
            aria-label={prefix + t(" 登录用户名", " username")}
            autoComplete="off"
            spellCheck={false}
            disabled={inactive}
            value={server.username}
            placeholder={t("默认使用邮箱地址", "Email address")}
            onValueChange={(username) => change({ username })}
          />
        </Field>
        <Field label={t("连接方式", "Security")}>
          <Select
            aria-label={prefix + t(" 连接方式", " connection security")}
            disabled={inactive}
            value={server.startTLS ? "starttls" : "tls"}
            onValueChange={(value) =>
              change({
                startTLS: value === "starttls",
                port: Object.values(standard).includes(server.port)
                  ? value === "starttls"
                    ? standard.starttls
                    : standard.tls
                  : server.port,
              })
            }
          >
            <option value="tls">SSL/TLS</option>
            <option value="starttls">STARTTLS</option>
          </Select>
        </Field>
      </div>
    </fieldset>
  )
}

function initialValues(account?: Account) {
  const saved = account?.server
  const protocol: Protocol = saved?.protocol === "pop3" ? "pop3" : "imap"
  // Undefined fields follow the address. An explicitly cleared field stays
  // blank, including SMTP on receive-only accounts.
  const incoming: Server = {
    host: saved?.host ?? (account?.google ? "imap.gmail.com" : undefined),
    port: saved?.port ? String(saved.port) : ports[protocol].tls,
    startTLS: !!saved?.incomingStartTLS,
    username: saved ? (saved.username ?? "") : undefined,
  }
  const outgoing: Server = {
    host: saved?.smtpHost ?? (account?.google ? "smtp.gmail.com" : saved ? "" : undefined),
    port: saved?.smtpPort ? String(saved.smtpPort) : ports.smtp.tls,
    startTLS: !!saved?.startTLS,
    username: saved ? (saved.smtpUsername ?? "") : undefined,
  }
  return {
    email: account?.email ?? "",
    name: account?.name ?? "",
    protocol,
    incoming,
    outgoing,
    folder: saved?.draftsFolder ?? "",
    password: "",
    smtpPassword: "",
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
  const saved = account?.server
  const [values, setValues] = useState(() => initialValues(account))
  const { protocol } = values
  const email = values.email.trim()
  const defaults = presets(email, protocol)
  const host = values.incoming.host ?? defaults.incoming
  const smtpHost = values.outgoing.host ?? defaults.outgoing
  const smtp = !!smtpHost.trim()
  const gmail =
    account?.google ||
    /@(?:gmail|googlemail)\.com$/i.test(email) ||
    [host, smtpHost].some((value) => /^(?:pop|imap|smtp)\.gmail\.com$/i.test(value.trim()))
  const recent = protocol === "pop3" && host.trim().toLowerCase() === "pop.gmail.com"
  const incoming = {
    ...values.incoming,
    host,
    username: values.incoming.username ?? (recent && email ? "recent:" + email : email),
  }
  const outgoing = {
    ...values.outgoing,
    host: smtpHost,
    username: values.outgoing.username ?? (smtp ? email : ""),
  }

  const incomingChanged =
    !!account &&
    ((saved?.protocol || "imap") !== protocol ||
      saved?.host !== host.trim() ||
      saved?.port !== Number(incoming.port) ||
      !!saved?.incomingStartTLS !== incoming.startTLS ||
      (saved?.username ?? "") !== incoming.username.trim())
  const outgoingChanged =
    !!account &&
    smtp &&
    (saved?.smtpHost !== smtpHost.trim() ||
      saved?.smtpPort !== Number(outgoing.port) ||
      !!saved?.startTLS !== outgoing.startTLS ||
      (saved?.smtpUsername ?? "") !== outgoing.username.trim())
  const needsPassword = !account || account.google || incomingChanged || outgoingChanged

  function change(patch: Partial<typeof values>) {
    clear()
    setValues({ ...values, ...patch })
  }
  function switchProtocol(value: string) {
    const next = value === "pop3" ? "pop3" : "imap"
    if (next === protocol) return
    const standardHost = /^(?:imap|pop)\.(?:gmail|qq|163|126)\.com$/i.test(host)
    change({
      protocol: next,
      incoming: {
        ...values.incoming,
        host: standardHost
          ? values.incoming.host?.replace(/^[^.]+/, next === "imap" ? "imap" : "pop")
          : values.incoming.host,
        port: ports[next].tls,
        startTLS: false,
        username: recent && incoming.username === "recent:" + email ? undefined : values.incoming.username,
      },
    })
  }
  function gmailPop() {
    change({
      protocol: "pop3",
      incoming: { host: "pop.gmail.com", port: "995", startTLS: false },
      outgoing: { host: "smtp.gmail.com", port: "587", startTLS: true },
    })
  }
  function submit(test: boolean) {
    const input = {
      name: values.name.trim(),
      password: values.password,
      edit: !!account,
      skipTest: !test,
      smtpPassword: smtp ? values.smtpPassword : undefined,
      server: {
        email,
        protocol,
        host: host.trim(),
        port: Number(incoming.port),
        username: incoming.username.trim(),
        incomingStartTLS: incoming.startTLS,
        draftsFolder: protocol === "imap" ? values.folder.trim() : undefined,
        ...(smtp
          ? {
              smtpHost: smtpHost.trim(),
              smtpPort: Number(outgoing.port),
              smtpUsername: outgoing.username.trim(),
              startTLS: outgoing.startTLS,
            }
          : {}),
      },
    }
    void run(test ? "test" : "save", () => call("account.connect", input))
  }

  return (
    <form
      className="form-stack mail-connection"
      onSubmit={(e) => {
        e.preventDefault()
        const submitter = (e.nativeEvent as SubmitEvent).submitter
        submit(submitter?.getAttribute("name") === "test")
      }}
    >
      <fieldset disabled={!!busy} className="connection-sections">
        <section>
          <h3>
            <span>01</span>
            {t("账号信息", "Account details")}
          </h3>
          <div className="account-fields">
            <Field label={t("邮箱地址", "Email address")}>
              <Input
                required
                type="email"
                readOnly={!!account}
                aria-label={t("邮箱地址", "Email address")}
                value={values.email}
                autoComplete="off"
                spellCheck={false}
                placeholder="name@example.com"
                onValueChange={(email) => change({ email })}
              />
            </Field>
            <Field label={t("发件人名称", "Sender name")}>
              <Input
                value={values.name}
                maxLength={60}
                aria-label={t("发件人名称", "Sender name")}
                placeholder={t("收件人看到的名字", "Your name as it appears to recipients")}
                onValueChange={(name) => change({ name })}
              />
            </Field>
          </div>
        </section>
        <section>
          <h3>
            <span>02</span>
            {t("收发服务器", "Mail servers")}
          </h3>
          <div className="account-fields protocol-fields">
            <Field label={t("收件协议", "Incoming protocol")}>
              <Select
                aria-label={t("收件协议", "Incoming protocol")}
                value={protocol}
                onValueChange={switchProtocol}
              >
                <option value="imap">{t("IMAP · 多设备同步", "IMAP · Sync across devices")}</option>
                <option value="pop3">{t("POP3 · 下载到本机", "POP3 · Download locally")}</option>
              </Select>
            </Field>
            <Button className="gmail-preset" onClick={gmailPop}>
              <Mail size={16} />
              {t("填入 Gmail POP 配置", "Use Gmail POP settings")}
            </Button>
          </div>
          {protocol === "pop3" && (
            <div className="settings-hint protocol-note">
              <Download size={14} />
              <span>
                {t(
                  "后台自动收取新邮件，也可打开或刷新收件箱立即收取。POP3 邮件和草稿在本机管理。",
                  "New mail downloads automatically in the background or when you open or refresh Inbox. POP3 mail and drafts stay on this device.",
                )}
                {gmail && t("请先在 Gmail 设置中启用 POP。", " Enable POP in Gmail first.")}
                {/^pop\.(?:gmail|googlemail)\.com$/i.test(host.trim()) &&
                  incoming.port === "995" &&
                  !incoming.startTLS &&
                  t(
                    "分类同步使用同一应用专用密码，通过只读 IMAP 查询 Gmail。",
                    " Category sync uses the same app password for read-only IMAP access to Gmail.",
                  )}
              </span>
            </div>
          )}
          <div className="account-fields server-pair">
            <ServerPanel
              protocol={protocol}
              server={incoming}
              change={(patch) => change({ incoming: { ...values.incoming, ...patch } })}
            />
            <ServerPanel
              protocol="smtp"
              server={outgoing}
              change={(patch) => change({ outgoing: { ...values.outgoing, ...patch } })}
            />
          </div>
        </section>
        <section>
          <h3>
            <span>03</span>
            {t("身份验证", "Authentication")}
          </h3>
          <div className="account-fields">
            <Field label={t("密码 / 应用专用授权码", "Password or app password")}>
              <PasswordInput
                aria-label={t("密码 / 应用专用授权码", "Password or app password")}
                required={needsPassword}
                autoComplete="new-password"
                placeholder={
                  needsPassword
                    ? gmail
                      ? t("输入 Gmail 应用专用密码", "Enter a Gmail app password")
                      : t("输入密码或授权码", "Enter password or app password")
                    : t("留空保留已保存密码", "Blank to keep saved password")
                }
                value={values.password}
                onValueChange={(password) => change({ password })}
                showLabel={t("显示密码", "Show password")}
                hideLabel={t("隐藏密码", "Hide password")}
              />
            </Field>
            <Field label={t("SMTP 独立密码（可选）", "SMTP password (optional)")}>
              <PasswordInput
                aria-label={t("SMTP 独立密码", "SMTP password")}
                disabled={!smtp}
                autoComplete="new-password"
                placeholder={
                  account && !account.google && !outgoingChanged
                    ? t("留空保留原设置", "Blank to keep current setting")
                    : t("留空使用收件密码", "Same as incoming password")
                }
                value={values.smtpPassword}
                onValueChange={(smtpPassword) => change({ smtpPassword })}
                showLabel={t("显示 SMTP 密码", "Show SMTP password")}
                hideLabel={t("隐藏 SMTP 密码", "Hide SMTP password")}
              />
            </Field>
          </div>
          {(gmail || incomingChanged || outgoingChanged) && (
            <div className="settings-hint auth-note">
              <KeyRound size={14} />
              <span>
                {gmail
                  ? t(
                      "Gmail 请先开启两步验证，再使用应用专用密码。",
                      "For Gmail, enable 2-Step Verification and use an app password.",
                    )
                  : t(
                      "连接信息已变更，请重新填写密码或授权码。",
                      "Connection details changed. Enter the password or app password again.",
                    )}
                {account?.google &&
                  t(
                    "编辑此账号需要填写新的应用专用密码。",
                    " Enter a new app password to update this account.",
                  )}
              </span>
            </div>
          )}
        </section>
        <details className="connection-help">
          <summary>
            <LockKeyhole size={14} />
            {t("连接与存储说明", "Connection and storage")}
            <ChevronDown size={14} />
          </summary>
          <p>
            {t(
              "请在邮箱服务商处开启所选收件协议。需要发信时，请启用 SMTP 并填写发件服务器。密码保存在系统钥匙串中。",
              "Enable the selected incoming protocol with your provider. To send mail, enable SMTP and enter the outgoing server. Passwords are stored in the system keychain.",
            )}
          </p>
          {protocol === "imap" && (
            <Field label={t("草稿箱文件夹", "Drafts folder")}>
              <Input
                value={values.folder}
                autoComplete="off"
                placeholder={t("自动识别", "Auto-detect")}
                onValueChange={(folder) => change({ folder })}
              />
            </Field>
          )}
        </details>
      </fieldset>
      <div className="connection-footer">
        <span>{t("测试连接不会发送邮件", "Connection tests send no email")}</span>
        <div className="actions">
          <Button variant="ghost" disabled={!!busy} onClick={back}>
            {t("返回", "Back")}
          </Button>
          <Button type="submit" name="test" disabled={!!busy} loading={busy === "test"}>
            {t("保存并测试连接", "Save and test connection")}
          </Button>
          <Button type="submit" name="save" variant="primary" disabled={!!busy} loading={busy === "save"}>
            {t("保存邮箱", "Save account")}
          </Button>
        </div>
      </div>
    </form>
  )
}
