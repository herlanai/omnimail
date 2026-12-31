import { Button, IconButton, Popover, Avatar } from "@openvibekit/ceraui"
import {
  Check,
  ChevronDown,
  ChevronRight,
  ChevronsUpDown,
  Copy,
  Mail,
  MailPlus,
  Plus,
  Settings2,
  X,
} from "lucide-react"
import { useState, type ReactNode } from "react"
import type { Draft, Session } from "./api"
import { accountName, useLocale } from "./locale"

type MailHint = { fresh: boolean; label: string }

export function mailHint({ account, inboxes }: Session, en: boolean): MailHint | undefined {
  const pending = inboxes.filter((i) => i.fresh || (i.account.email !== account.email && i.unread))
  if (!pending.length) return
  return {
    fresh: pending.some((i) => i.fresh),
    label: pending
      .map(({ account, unread, fresh }) => {
        const status = fresh ? (en ? "New mail" : "有新邮件") : en ? `${unread} unread` : `${unread} 封未读`
        return `${account.email} · ${status}`
      })
      .join("\n"),
  }
}

export function MailIcon({ hint, children }: { hint?: MailHint; children: ReactNode }) {
  return (
    <span className="mail-icon" aria-hidden="true">
      {children}
      {hint && <span className="mail-signal" data-fresh={hint.fresh} />}
    </span>
  )
}

export function Sender({
  session,
  profile = false,
  disabled,
}: {
  session: Session
  profile?: boolean
  disabled?: boolean
}) {
  const { account, inboxes, settings, select, openIncoming } = session
  const { t, en } = useLocale()
  const hint = mailHint(session, en)
  return (
    <Popover
      align="start"
      className="account-menu"
      aria-label={t("选择邮箱", "Choose account")}
      triggerProps={{
        variant: "ghost",
        className: profile ? "profile" : "sender",
        "aria-label": (profile ? t("切换邮箱 ", "Switch account ") : t("发件邮箱 ", "From ")) + account.email,
        title: hint?.label,
        disabled,
      }}
      trigger={
        profile ? (
          <>
            <MailIcon hint={hint}>
              <Avatar
                size={38}
                src={account.local ? "/landscape.svg" : undefined}
                alt=""
                fallback={accountName(account, en)[0]}
              />
            </MailIcon>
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
            <MailIcon hint={hint}>
              <Mail size={16} />
            </MailIcon>
            <span className="sender-email">{account.email}</span>
            <ChevronDown size={14} />
          </>
        )
      }
    >
      {(close) => (
        <>
          <h4 className="account-menu-heading">
            {profile ? t("切换邮箱", "Switch account") : t("选择发件邮箱", "Send from")}
            {inboxes.some((i) => i.unread) && <span>{t("未读", "Unread")}</span>}
          </h4>
          {inboxes.map(({ account: a, unread, target, fresh }) => {
            const shortcut =
              target &&
              t(
                `${fresh ? "有新邮件，" : ""}共 ${unread} 封未读，查看「${target.name}」`,
                `${fresh ? "New mail, " : ""}${unread} unread, open ${target.name}`,
              )
            return (
              <div className="account-row" key={a.email}>
                <button
                  className="menu-option"
                  title={a.email}
                  onClick={() => {
                    close()
                    select(a.email)
                  }}
                >
                  {fresh ? <MailPlus size={17} /> : <Mail size={17} />}
                  <span className="account-name">
                    {accountName(a, en)}
                    {a.local ? t(" · 示例", " · Demo") : ""}
                    <small>{a.email}</small>
                  </span>
                  {a.email === account.email && <Check size={16} />}
                </button>
                {target && (
                  <button
                    className="account-unread"
                    data-fresh={fresh}
                    title={shortcut}
                    aria-label={`${a.email} · ${shortcut}`}
                    onClick={() => {
                      close()
                      openIncoming(a.email, target.key)
                    }}
                  >
                    {unread > 99 ? "99+" : unread}
                    <ChevronRight size={13} aria-hidden />
                  </button>
                )}
              </div>
            )
          })}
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
