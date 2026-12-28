import { Button, IconButton, Popover, Avatar, Dialog, Field, Input, Textarea } from "@openvibekit/ceraui"
import { Check, ChevronDown, ChevronsUpDown, Copy, Mail, Plus, Settings2, X } from "lucide-react"
import { useState } from "react"
import { call, getError, type Chat, type Draft, type Session } from "./api"
import { accountName, useLocale } from "./locale"

export function Sender({
  session,
  profile = false,
  disabled,
}: {
  session: Session
  profile?: boolean
  disabled?: boolean
}) {
  const { account, state, settings, select } = session
  const { t, en } = useLocale()
  return (
    <Popover
      align="start"
      className="account-menu"
      aria-label={t("选择邮箱", "Choose account")}
      triggerProps={{
        variant: "ghost",
        className: profile ? "profile" : "sender",
        "aria-label": (profile ? t("切换邮箱 ", "Switch account ") : t("发件邮箱 ", "From ")) + account.email,
        disabled,
      }}
      trigger={
        profile ? (
          <>
            <Avatar
              size={38}
              src={account.local ? "/landscape.svg" : undefined}
              alt=""
              fallback={accountName(account, en)[0]}
            />
            <span className="account-name">
              <strong>
                {account.local
                  ? account.email.startsWith("lin@")
                    ? t("林沐", "Lin Mu")
                    : t("设计工作室", "Design Studio")
                  : account.name}
              </strong>
              <small>{account.email}</small>
            </span>
            <ChevronsUpDown size={16} />
          </>
        ) : (
          <>
            <Mail size={16} />
            <span>{account.email}</span>
            <ChevronDown size={14} />
          </>
        )
      }
    >
      {(close) => (
        <>
          <h4>{profile ? t("切换邮箱", "Switch account") : t("选择发件邮箱", "Send from")}</h4>
          {state.accounts?.map((a) => (
            <button
              key={a.email}
              className="menu-option"
              onClick={() => {
                close()
                select(a.email)
              }}
            >
              <Mail size={17} />
              <span className="account-name">
                {accountName(a, en)}
                {a.local ? t(" · 示例", " · Demo") : ""}
                <small>{a.email}</small>
              </span>
              {a.email === account.email && <Check size={16} />}
            </button>
          ))}
          <hr />
          <button
            className="menu-option"
            onClick={() => {
              close()
              settings("add")
            }}
          >
            <Plus size={17} />
            {t("添加邮箱", "Add account")}
          </button>
          <button
            className="menu-option"
            onClick={() => {
              close()
              settings("accounts")
            }}
          >
            <Settings2 size={17} />
            {t("管理邮箱", "Manage accounts")}
          </button>
        </>
      )}
    </Popover>
  )
}

export function CopyButton({ draft }: { draft: Draft }) {
  const { t } = useLocale()
  const [result, setResult] = useState("")
  return (
    <Button
      variant="ghost"
      size="sm"
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(draft.subject + "\n\n" + draft.body)
          setResult("copied")
        } catch {
          setResult("manual")
        }
        setTimeout(() => setResult(""), 2000)
      }}
    >
      {result === "copied" ? <Check size={15} /> : <Copy size={15} />}
      {result === "copied"
        ? t("已复制", "Copied")
        : result === "manual"
          ? t("请手动复制", "Copy manually")
          : t("复制", "Copy")}
    </Button>
  )
}

export function DraftEditor({
  draft,
  messageId,
  chatId,
  close,
  saved,
}: {
  draft: Draft
  messageId: string
  chatId?: string
  close: () => void
  saved: (chat: Chat) => void
}) {
  const [values, setValues] = useState(draft)
  const { t } = useLocale()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  return (
    <Dialog
      title={t("编辑草稿", "Edit draft")}
      className="edit-dialog"
      closeLabel={t("关闭", "Close")}
      open
      onOpenChange={(open) => {
        if (!busy && !open) close()
      }}
    >
      <form
        className="form-stack"
        onSubmit={async (e) => {
          e.preventDefault()
          if (busy) return
          setBusy(true)
          setError("")
          try {
            const data = await call("mail.save", { draft: values, id: chatId, messageId })
            if (data.chat) saved(data.chat)
          } catch (e) {
            setError(getError(e))
          } finally {
            setBusy(false)
          }
        }}
      >
        <div className="from-line">
          <Mail size={15} />
          {values.from}
        </div>
        <Field label={t("收件人", "To")}>
          <Input required value={values.to} onValueChange={(to) => setValues({ ...values, to })} />
        </Field>
        <Field label={t("主题", "Subject")}>
          <Input
            required
            maxLength={250}
            value={values.subject}
            onValueChange={(subject) => setValues({ ...values, subject })}
          />
        </Field>
        <Field label={t("正文", "Message")}>
          <Textarea
            required
            rows={9}
            value={values.body}
            onChange={(e) => setValues({ ...values, body: e.target.value })}
          />
        </Field>
        {error && <p role="alert">{error}</p>}
        <div className="actions">
          <Button onClick={close} disabled={busy}>
            {t("取消", "Cancel")}
          </Button>
          <Button type="submit" variant="primary" loading={busy}>
            {t("保存草稿", "Save draft")}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}

export function Notice({ message, clear }: { message: string; clear: () => void }) {
  const { t } = useLocale()
  return (
    <div className="notice" role="alert">
      {message}
      <IconButton aria-label={t("关闭提示", "Dismiss")} size="sm" variant="ghost" onClick={clear}>
        <X size={15} />
      </IconButton>
    </div>
  )
}
