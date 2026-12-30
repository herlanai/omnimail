import { useEffect, useRef, useState } from "react"
import {
  Button,
  Dialog,
  Field,
  IconButton,
  Input,
  PasswordInput,
  SegmentedControl,
  Surface,
  Switch,
} from "@openvibekit/ceraui"
import { Check, Mail, Pencil, Plus, ShieldCheck, Sparkles, Unplug } from "lucide-react"
import { call, getError, type Account, type Session, type SettingsTab } from "./api"
import { AccountForm } from "./AccountForm"
import { accountName, useLocale } from "./locale"
import "./settings.css"

const glazes = [
  ["ivory", "象牙白", "Ivory"],
  ["celadon", "青瓷", "Celadon"],
  ["mist", "雾蓝", "Mist"],
  ["rose", "胭脂", "Rose"],
  ["lilac", "丁香", "Lilac"],
] as const

type Action = "" | "test" | "save" | "remove"
export type SettingsActions = {
  busy: Action
  run: (action: Action, task: () => Promise<unknown>) => Promise<void>
}

export function Settings({
  session,
  page,
  close,
  notify,
  notifications,
  setGlaze,
  setReflow,
}: {
  session: Session
  page: SettingsTab
  close: () => void
  notify: (message: string) => void
  notifications: (enabled: boolean) => void
  setGlaze: (glaze: string) => void
  setReflow: (enabled: boolean) => void
}) {
  const { settings, state, refresh } = session
  const { t, language, setLanguage, en } = useLocale()
  const [busy, setBusy] = useState<Action>("")
  const [error, setError] = useState("")
  const [edit, setEdit] = useState<Account>()
  const [remove, setRemove] = useState<Account>()
  const feedback = useRef<HTMLParagraphElement>(null)
  useEffect(() => {
    if (error) feedback.current?.scrollIntoView({ block: "nearest" })
  }, [error])
  function switchPage(tab: SettingsTab, account?: Account) {
    if (busy) return
    setEdit(account)
    setError("")
    setRemove(undefined)
    settings(tab)
  }

  async function run(action: Action, task: () => Promise<unknown>) {
    if (busy) return
    setBusy(action)
    setError("")
    try {
      await task()
      await refresh()
      if (page === "add" && !remove) {
        notify(
          action === "test"
            ? t("邮箱已保存，连接测试通过。", "Account saved and connection verified.")
            : t("邮箱已保存。", "Account saved."),
        )
      }
      close()
    } catch (e) {
      setError(getError(e))
    } finally {
      setBusy("")
    }
  }

  const title = remove
    ? t("移除邮箱", "Remove account")
    : page === "add"
      ? edit
        ? t("编辑邮箱", "Edit account")
        : t("添加邮箱", "Add account")
      : t("设置", "Settings")
  const actions = { busy, run }
  const isForm = page === "add"
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open && !busy) close()
      }}
      title={title}
      closeLabel={t("关闭", "Close")}
      className={"settings" + (isForm ? " account-settings" : "") + (en ? " settings-en" : "")}
    >
      {!remove && page !== "add" && (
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
      <div>
        {remove ? (
          <div className="form-stack">
            <p>
              {t("从本机移除 ", "Remove ")}
              <strong>{remove.email}</strong>
              {t(
                " 的账号配置、密码、对话、本机邮件和日程？服务器上的邮件不受影响。",
                " and its credentials, chats, local mail and calendar events from this device? Mail on the server will be kept.",
              )}
            </p>
            <div className="actions">
              <Button disabled={!!busy} onClick={() => switchPage("accounts")}>
                {t("取消", "Cancel")}
              </Button>
              <Button
                variant="danger"
                loading={busy === "remove"}
                onClick={() => run("remove", () => call("account.remove", { email: remove.email }))}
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
                          ? t("请填写应用专用密码", "App password required")
                          : (a.server?.protocol === "pop3" ? "POP3" : "IMAP") +
                            (a.server?.smtpHost ? " + SMTP" : "")}
                      <small>{a.email}</small>
                    </span>
                    {session.account.email === a.email && <Check size={16} />}
                  </button>
                  {!a.local && (
                    <>
                      <IconButton
                        aria-label={t("编辑邮箱 ", "Edit account ") + a.email}
                        title={t("编辑邮箱", "Edit account")}
                        variant="ghost"
                        size="sm"
                        disabled={!!busy}
                        onClick={() => switchPage("add", a)}
                      >
                        <Pencil size={16} />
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
            <div className="choice-setting language-setting">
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
            <div className="choice-setting">
              <span id="theme-color-label">{t("主题色", "Theme color")}</span>
              <div className="glazes" role="group" aria-labelledby="theme-color-label">
                {glazes.map(([key, label, english]) => (
                  <button
                    type="button"
                    key={key}
                    className={"swatch " + key}
                    title={t(label, english)}
                    aria-label={t(label, english)}
                    aria-pressed={state.prefs.glaze === key}
                    onClick={() => setGlaze(key)}
                  >
                    {state.prefs.glaze === key && <Check size={13} strokeWidth={2.4} />}
                  </button>
                ))}
              </div>
            </div>
            <div className="layout-setting">
              <div className="choice-setting">
                <span>{t("邮件排版", "Message layout")}</span>
                <SegmentedControl
                  aria-label={t("邮件排版", "Message layout")}
                  aria-describedby="message-layout-hint"
                  value={state.prefs.reflow ? "reflow" : "original"}
                  onValueChange={(value) => setReflow(value === "reflow")}
                  items={[
                    { label: t("保留原版式", "Original"), value: "original" },
                    { label: t("重新排版", "Reflow"), value: "reflow" },
                  ]}
                />
              </div>
              <small id="message-layout-hint">
                {t(
                  "重新排版会移除背景色，让正文适应阅读区宽度。",
                  "Reflow removes background colors and fits text to the reading pane.",
                )}
              </small>
            </div>
            <label className="notification-setting">
              {t("新邮件桌面通知", "Desktop notifications for new mail")}
              <Switch size="sm" checked={!state.prefs.muteNotifications} onCheckedChange={notifications} />
            </label>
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

const defaultModel = { url: "https://api.deepseek.com", name: "deepseek-flash" }

function WritingModel({ model, busy, run }: SettingsActions & { model: Session["state"]["model"] }) {
  const { t } = useLocale()
  const [url, setUrl] = useState(model.url || defaultModel.url)
  const [name, setName] = useState(model.name || defaultModel.name)
  const [secret, setSecret] = useState("")
  const savedKey = model.key && url.trim() === model.url
  const deepseek = url.trim().replace(/\/+$/, "") === defaultModel.url
  return (
    <form
      className="form-stack"
      onSubmit={(e) => {
        e.preventDefault()
        void run("save", () => call("model.configure", { url, name, secret }))
      }}
    >
      <Surface className="model-summary">
        <div className="provider-summary">
          <span className="provider-mark" aria-hidden="true">
            <Sparkles size={19} />
          </span>
          <div>
            <strong>OmniX</strong>
            <small>{model.name || t("本地写作模板", "Local templates")}</small>
          </div>
        </div>
        <p>
          {t(
            "使用 DeepSeek 或其他兼容 OpenAI 的模型起草、润色和翻译邮件。",
            "Draft, polish and translate email with DeepSeek or another OpenAI-compatible model.",
          )}
        </p>
      </Surface>
      <div className="settings-hint">
        <ShieldCheck size={16} aria-hidden="true" />
        {t(
          "模型会收到你的要求和草稿主题、正文，或你选择处理的文本，其中可能含邮箱地址。不会附带其他对话、通讯录、账号配置或附件。",
          "Your model receives your request and draft (subject and body) or selected text, including any addresses in it. Other chats, address books, account settings and attachments are excluded.",
        )}
      </div>
      <Field label={t("服务地址", "Service URL")}>
        <Input type="url" required placeholder={defaultModel.url} value={url} onValueChange={setUrl} />
      </Field>
      <Field label={t("模型名称", "Model name")}>
        <Input
          required
          placeholder={deepseek ? defaultModel.name : t("服务提供的模型 ID", "Model ID from your provider")}
          value={name}
          onValueChange={setName}
        />
      </Field>
      <Field label={t("API 密钥", "API key")}>
        <PasswordInput
          autoComplete="new-password"
          required={deepseek && !savedKey}
          showLabel={t("显示", "Show")}
          hideLabel={t("隐藏", "Hide")}
          value={secret}
          onValueChange={setSecret}
          placeholder={
            savedKey
              ? t("已存入钥匙串，留空沿用", "Blank to keep the saved key")
              : deepseek
                ? t("输入 DeepSeek API 密钥", "Enter your DeepSeek API key")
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
