import { useEffect, useEffectEvent, useMemo, useState } from "react"
import { OmniWebEvents } from "@omnigo/client"
import { IconButton, Surface } from "@openvibekit/ceraui"
import { ArrowRight, MailPlus, X } from "lucide-react"
import type { Account } from "./api"
import { inboxSummary } from "./folders"
import type { Events } from "./services.gen"
import { useLocale } from "./locale"
import "./mail-updates.css"

type Arrival = Events["mail.updated"]
type Changed = (emails?: ReadonlySet<string>) => void
type Props = {
  accounts: Account[] | null
  busy: boolean
  changed: Changed
  arrived: (email: string) => void
  outgoing: Changed
  open: (email: string, latestId?: string) => void
}

function useMailEvents<K extends "mail.updated" | "mail.outgoing">(
  topic: K,
  enabled: boolean,
  changed: Changed,
  accept: (event: Events[K]) => boolean,
) {
  const notify = useEffectEvent(accept)
  const update = useEffectEvent(changed)
  useEffect(() => {
    if (!enabled) return
    const events = new OmniWebEvents<Events>()
    let disposed = false
    let retry: number | undefined
    let flush: number | undefined
    let delay = 1000
    let changedEmails: Set<string> | undefined = new Set()
    function schedule(email?: string) {
      if (email) changedEmails?.add(email)
      else changedEmails = undefined
      if (flush !== undefined) return
      flush = window.setTimeout(() => {
        flush = undefined
        update(changedEmails)
        changedEmails = new Set()
      }, 80)
    }
    function connect() {
      const subscription = events.on(topic, (event) => {
        if (event && notify(event)) schedule(event.email)
      })
      // There is no replay. Reconcile counts between the boot snapshot and
      // subscribing, then refresh open lists as well on later reconnections.
      void subscription.ready.then(
        () => {
          if (disposed) return
          if (retry !== undefined) schedule()
          else if (topic === "mail.updated") update(new Set())
          delay = 1000
        },
        () => {},
      )
      void subscription.done.catch(() => {
        if (disposed) return
        retry = window.setTimeout(connect, delay)
        delay = Math.min(30000, delay * 2)
      })
    }
    connect()
    return () => {
      disposed = true
      window.clearTimeout(retry)
      window.clearTimeout(flush)
      events.close()
    }
  }, [topic, enabled])
}

// An arrival stays highlighted after the toast expires. The unread totals always
// come from the mailbox snapshot, including on first sync and reconnection.
export function useInboxActivity(
  accounts: Account[] | null | undefined,
  visibleInbox: string | undefined,
  en: boolean,
) {
  const [fresh, setFresh] = useState<string[]>([])
  useEffect(() => {
    setFresh((emails) => {
      const remaining = emails.filter(
        (email) => email !== visibleInbox && accounts?.some((a) => a.email === email && a.unread > 0),
      )
      return remaining.length === emails.length ? emails : remaining
    })
  }, [accounts, visibleInbox])
  const inboxes = useMemo(
    () => (accounts ?? []).map((a) => inboxSummary(a, en, fresh.includes(a.email))),
    [accounts, en, fresh],
  )
  function arrived(email: string) {
    if (email !== visibleInbox) setFresh((emails) => (emails.includes(email) ? emails : [...emails, email]))
  }
  return { inboxes, arrived }
}

export function MailUpdates({ accounts, busy, changed, arrived, outgoing, open }: Props) {
  const [arrivals, setArrivals] = useState<Arrival[]>([])
  const live = (email: string) => accounts?.some((a) => !a.local && a.email === email)
  useEffect(() => {
    if (arrivals.some((item) => !live(item.email))) setArrivals(arrivals.filter((item) => live(item.email)))
  }, [accounts, arrivals])
  useMailEvents("mail.updated", !!accounts?.some((a) => !a.local), changed, (event) => {
    if (!live(event.email)) return false
    if (Number.isSafeInteger(event.newCount) && event.newCount > 0) {
      arrived(event.email)
      setArrivals((list) => {
        const previous = list.find((item) => item.email === event.email)
        const newCount = event.newCount + (previous?.newCount ?? 0)
        return [{ ...event, newCount }, ...list.filter((item) => item !== previous)].slice(0, 3)
      })
    }
    return true
  })
  useMailEvents(
    "mail.outgoing",
    !!accounts?.length,
    outgoing,
    ({ email, folder }) =>
      (folder === "drafts" || folder === "sent") && !!accounts?.some((a) => a.email === email),
  )
  if (!arrivals.length) return null
  return (
    <div className="mail-alerts" role="status">
      {arrivals
        .filter((item) => live(item.email))
        .map((item) => (
          <NewMail
            key={item.email}
            item={item}
            busy={busy}
            open={open}
            dismiss={() => setArrivals((list) => list.filter((entry) => entry !== item))}
          />
        ))}
    </div>
  )
}

function NewMail({
  item,
  busy,
  open,
  dismiss,
}: Pick<Props, "busy" | "open"> & { item: Arrival; dismiss: () => void }) {
  const { t } = useLocale()
  const { email, newCount, latestId } = item
  const close = useEffectEvent(dismiss)
  useEffect(() => {
    const timer = window.setTimeout(() => close(), 10000)
    return () => window.clearTimeout(timer)
  }, [item])
  return (
    <Surface className="mail-alert">
      <button
        className="mail-alert-open"
        disabled={busy}
        title={latestId ? t("查看最新邮件", "Open latest message") : t("查看收件箱", "Open inbox")}
        onClick={() => {
          open(email, latestId)
          dismiss()
        }}
      >
        <MailPlus size={19} aria-hidden />
        <span>
          <strong>
            {t(`收到 ${newCount} 封新邮件`, newCount === 1 ? "1 new email" : `${newCount} new emails`)}
            <ArrowRight size={14} aria-hidden />
          </strong>
          <small dir="ltr">{email}</small>
        </span>
      </button>
      <IconButton
        size="sm"
        variant="ghost"
        aria-label={t("关闭新邮件提醒", "Dismiss new mail")}
        onClick={dismiss}
      >
        <X size={15} />
      </IconButton>
    </Surface>
  )
}
