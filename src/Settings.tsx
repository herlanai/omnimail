import { useEffect, useRef, useState } from "react"
import {
  Button,
  Checkbox,
  Dialog,
  Field,
  IconButton,
  Input,
  PasswordInput,
  SegmentedControl,
  Surface,
} from "@openvibekit/ceraui"
import { Check, CircleCheck, Mail, Pencil, Plus, RefreshCw, Unplug } from "lucide-react"
import { call, getError, type Account, type Session, type SettingsTab } from "./api"
import { AccountForm } from "./AccountForm"
import { GoogleLogin, GoogleSetup } from "./GoogleSettings"
import { accountName, useLocale } from "./locale"
import "./settings.css"

type Action = "" | "test" | "save" | "remove" | "google" | "configure"
export type SettingsActions = {
  busy: Action
  run: (action: Action, task: () => Promise<unknown>) => Promise<void>
}

export function Settings({
  session,
  page,
  close,
}: {
  session: Session
  page: SettingsTab
  close: () => void
}) {
  const { settings, state, refresh } = session
  const { t, language, setLanguage, en } = useLocale()
  const [busy, setBusy] = useState<Action>("")
  const [error, setError] = useState("")
  const [edit, setEdit] = useState<Account>()
  const [remove, setRemove] = useState<Account>()
  const [revoke, setRevoke] = useState(false)
  const [setup, setSetup] = useState(false)
  const [cancelling, setCancelling] = useState(false)
  const attempt = useRef("")
  const feedback = useRef<HTMLParagraphElement>(null)
  useEffect(() => {
    if (error) feedback.current?.scrollIntoView({ block: "nearest" })
  }, [error])
  useEffect(
    () => () => {
      if (attempt.current) void call("google.cancel", { id: attempt.current }).catch(() => {})
    },
    [],
  )

  function switchPage(tab: SettingsTab, account?: Account) {
    if (busy) return
    setEdit(account)
    setError("")
    setRemove(undefined)
    setRevoke(false)
    setSetup(false)
    settings(tab)
  }

  async function run(action: Action, task: () => Promise<unknown>) {
    if (busy) return
    setBusy(action)
    setError("")
    try {
      await task()
      if (action === "test") return
      await refresh()
      if (action === "configure") setSetup(false)
      else close()
    } catch (e) {
      setError(getError(e))
    } finally {
      setBusy("")
    }
  }

  function configure() {
    setError("")
    setSetup(true)
  }
  function login(email?: string) {
    if (busy || attempt.current) return
    if (!state.googleClientId) return configure()
    const id = crypto.randomUUID()
    attempt.current = id
    void run("google", async () => {
      try {
        await call("google.connect", { id, email })
      } finally {
        attempt.current = ""
        setCancelling(false)
      }
    })
  }
  async function cancelLogin() {
    const id = attempt.current
    if (!id || cancelling) return
    setCancelling(true)
    try {
      await call("google.cancel", { id })
    } catch (e) {
      if (id === attempt.current) {
        setCancelling(false)
        setError(getError(e))
      }
    }
  }

  const title = setup
    ? t("配置 Google 登录", "Set up Google sign-in")
    : remove
      ? t("移除邮箱", "Remove account")
      : page === "add"
        ? edit
          ? t("编辑邮箱", "Edit account")
          : t("添加邮箱", "Add account")
        : t("设置", "Settings")
  const gmail = page !== "model" && !edit && !remove
  const actions = { busy, run }
  const isForm = page === "add" && !setup && busy !== "google"
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && (!busy || busy === "google")) close()
      }}
      title={title}
      closeLabel={t("关闭", "Close")}
      className={"settings" + (isForm ? " account-settings" : "") + (en ? " settings-en" : "")}
    >
      {!setup && !remove && page !== "add" && busy !== "google" && (
        <SegmentedControl
          value={page}
          onValueChange={(s) => switchPage(s as SettingsTab)}
          aria-label={t("设置页", "Settings sections")}
          items={[
            { label: t("邮箱账号", "Mail accounts"), value: "accounts", disabled: !!busy },
            { label: t("写作模型", "Writing model"), value: "model", disabled: !!busy },
          ]}
        />
      )}
      {setup && (
        <GoogleSetup
          {...actions}
          clientId={state.googleClientId}
          locked={state.accounts?.some((a) => a.google) ?? false}
          back={() => {
            setSetup(false)
            setError("")
          }}
        />
      )}
      {gmail && !setup && (
        <GoogleLogin
          configured={!!state.googleClientId}
          busy={busy}
          login={() => login()}
          configure={configure}
          cancel={cancelLogin}
          cancelling={cancelling}
        />
      )}
      <div hidden={setup || busy === "google"}>
        {remove ? (
          <div className="form-stack">
            <p>
              {t("从本机移除 ", "Remove the settings, credentials and chat history for ")}
              <strong>{remove.email}</strong>
              {t(
                " 的配置、授权信息和对话记录？服务器上的邮件与草稿会保留。",
                " from this device? Messages and drafts will stay on the server.",
              )}
            </p>
            {remove.google && (
              <label className="setting-choice">
                <Checkbox checked={revoke} disabled={!!busy} onCheckedChange={setRevoke} />
                {t("同时撤销 Google 对此应用的授权", "Also revoke this app’s Google access")}
              </label>
            )}
            <div className="actions">
              <Button disabled={!!busy} onClick={() => switchPage("accounts")}>
                {t("取消", "Cancel")}
              </Button>
              <Button
                variant="danger"
                loading={busy === "remove"}
                onClick={() => run("remove", () => call("account.remove", { email: remove.email, revoke }))}
              >
                {t("移除邮箱", "Remove account")}
              </Button>
            </div>
          </div>
        ) : page === "accounts" ? (
          <div className="form-stack">
            <Surface className="account-list" finish="inset">
              {state.accounts?.map((a) => (
                <div className="account-row" key={a.email}>
                  <button
                    className="menu-option"
                    disabled={!!busy}
                    onClick={() => {
                      session.select(a.email)
                      close()
                    }}
                  >
                    <Mail size={18} />
                    <span className="account-name">
                      {accountName(a, en)} ·{" "}
                      {a.local
                        ? t("本机示例", "Demo")
                        : a.google
                          ? "Google"
                          : a.server?.smtpHost
                            ? "IMAP + SMTP"
                            : "IMAP"}
                      <small>{a.email}</small>
                    </span>
                    {session.account.email === a.email && <Check size={16} />}
                  </button>
                  {!a.local && (
                    <>
                      <IconButton
                        aria-label={
                          (a.google
                            ? t("重新授权 Google ", "Reconnect Google ")
                            : t("编辑邮箱 ", "Edit account ")) + a.email
                        }
                        title={
                          a.google ? t("重新授权 Google", "Reconnect Google") : t("编辑邮箱", "Edit account")
                        }
                        variant="ghost"
                        size="sm"
                        disabled={!!busy}
                        onClick={() => (a.google ? login(a.email) : switchPage("add", a))}
                      >
                        {a.google ? <RefreshCw size={16} /> : <Pencil size={16} />}
                      </IconButton>
                      <IconButton
                        aria-label={t("移除 ", "Remove ") + a.email}
                        title={t("移除邮箱", "Remove account")}
                        variant="ghost"
                        size="sm"
                        disabled={!!busy}
                        onClick={() => {
                          setError("")
                          setRemove(a)
                        }}
                      >
                        <Unplug size={16} />
                      </IconButton>
                    </>
                  )}
                </div>
              ))}
            </Surface>
            <Button disabled={!!busy} onClick={() => switchPage("add")}>
              <Plus size={16} />
              {t("添加邮箱", "Add account")}
            </Button>
            <div className="language-setting">
              <span>{t("界面语言", "Language")}</span>
              <SegmentedControl
                aria-label={t("界面语言", "Language")}
                value={language}
                onValueChange={(v) => {
                  if (v === "system" || v === "en" || v === "zh") setLanguage(v)
                }}
                items={[
                  { label: t("跟随系统", "System"), value: "system" },
                  { label: "English", value: "en" },
                  { label: "简体中文", value: "zh" },
                ]}
              />
            </div>
          </div>
        ) : page === "add" ? (
          <AccountForm
            {...actions}
            account={edit}
            back={() => switchPage("accounts")}
            clear={() => setError("")}
          />
        ) : (
          <WritingModel {...actions} model={state.model} />
        )}
      </div>
      {error && (
        <p ref={feedback} role="alert">
          {error}
        </p>
      )}
    </Dialog>
  )
}

function WritingModel({ model, busy, run }: SettingsActions & { model: Session["state"]["model"] }) {
  const { t } = useLocale()
  const [url, setUrl] = useState(model.url)
  const [name, setName] = useState(model.name)
  const [secret, setSecret] = useState("")
  return (
    <form
      className="form-stack"
      onSubmit={(e) => {
        e.preventDefault()
        void run("save", () => call("model.configure", { url, name, secret }))
      }}
    >
      <div className="from-line">
        <CircleCheck size={16} />
        {model.name || t("本地写作模板", "Local templates")}
      </div>
      <p>
        {t(
          "默认使用本地规则和模板。配置兼容 OpenAI 的模型后，写信要求和当前草稿文本会提交给你指定的服务。",
          "Writing uses local rules and templates by default. If you connect an OpenAI-compatible model, your instructions and current draft text will go to that service.",
        )}
      </p>
      <Field label={t("服务地址", "Service URL")}>
        <Input
          type="url"
          required
          placeholder="https://api.openai.com/v1"
          value={url}
          onValueChange={setUrl}
        />
      </Field>
      <Field label={t("模型名称", "Model name")}>
        <Input
          required
          placeholder={t("服务提供的模型 ID", "Model ID from your provider")}
          value={name}
          onValueChange={setName}
        />
      </Field>
      <Field label={t("API 密钥", "API key")}>
        <PasswordInput
          autoComplete="new-password"
          showLabel={t("显示", "Show")}
          hideLabel={t("隐藏", "Hide")}
          value={secret}
          onValueChange={setSecret}
          placeholder={
            model.key && url === model.url
              ? t("已存入钥匙串，留空沿用", "Blank to keep the saved key")
              : t("本地模型可留空", "Optional for local models")
          }
        />
      </Field>
      <div className="actions">
        {model.url && (
          <Button
            disabled={!!busy}
            onClick={() => run("save", () => call("model.configure", { url: "", name: "", secret: "" }))}
          >
            {t("切回本地模板", "Use local templates")}
          </Button>
        )}
        <Button type="submit" loading={busy === "save"} variant="primary">
          {t("保存设置", "Save settings")}
        </Button>
      </div>
    </form>
  )
}
