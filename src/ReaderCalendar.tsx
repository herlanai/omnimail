import { lazy, Suspense, useEffect, useMemo, useState } from "react"
import { Button, IconButton } from "@openvibekit/ceraui"
import { CalendarCheck, CalendarPlus, X } from "lucide-react"
import { call, type Message, type Schedule, type Session } from "./api"
import { useLocale } from "./locale"
import { defaultTimes, localDay } from "./calendar-dates"
import { suggestSchedule } from "./calendar-suggestion"
import type { Folder } from "./folders"

const EventEditor = lazy(() => import("./EventEditor"))

function when(event: Pick<Schedule, "date" | "endDate" | "start" | "end">, en: boolean) {
  const format = new Intl.DateTimeFormat(en ? "en" : "zh-CN", {
    timeZone: "UTC",
    month: "short",
    day: "numeric",
    weekday: "short",
    year: event.date.slice(0, 4) !== localDay().slice(0, 4) ? "numeric" : undefined,
  }).format
  const first = format(new Date(event.date))
  const last = event.date !== event.endDate ? format(new Date(event.endDate)) : ""
  if (!event.start) return (last ? first + " – " + last : first) + (en ? " · All day" : " · 全天")
  return first + " · " + event.start + (last ? " – " + last + " · " : "–") + event.end
}

// Reader is keyed by mailbox and message. A preview may paint first, but
// only the actual, opened message can trigger a suggestion or create a link.
export function useMessageEvent(
  session: Session,
  folder: Folder,
  message: Message | undefined,
  busy: boolean,
) {
  const { t, en } = useLocale()
  const {
    account: { email },
    calendar,
  } = session
  const id = message?.id
  const key = JSON.stringify([email, id, message?.date])
  const [dismissed, setDismissed] = useState(false)
  const [editing, setEditing] = useState<Schedule>()
  const [linked, setLinked] = useState<Schedule | null>()
  useEffect(() => {
    if (!id) return
    let active = true
    void call("calendar.list", { email, messageId: id }).then(
      ({ events }) => {
        if (active) setLinked(events?.[0] ?? null)
      },
      // Keep reading and manual creation available on a transient error.
      () => {
        if (active) setLinked(null)
      },
    )
    return () => {
      active = false
    }
  }, [email, id, calendar.revision])
  const suggestion = useMemo(() => message && suggestSchedule(message), [message])
  const offer =
    suggestion && !dismissed && !calendar.dismissed.has(key) && !["drafts", "junk", "trash"].includes(folder)
  const item = linked || (linked === null && offer ? suggestion : undefined)
  const label = linked ? t("在日历中查看", "Show in calendar") : t("添加到日历", "Add to calendar")
  const Icon = linked ? CalendarCheck : CalendarPlus
  function choose() {
    if (linked) return calendar.show(linked)
    if (!message) return
    const date = suggestion?.date || localDay()
    setEditing({
      title: (suggestion?.title || message.subject || t("无主题", "No subject"))
        .replace(/[\r\n]+/g, " ")
        .slice(0, 200),
      location: suggestion?.location.slice(0, 300) || "",
      notes: "",
      date,
      ...(suggestion
        ? { start: suggestion.start, end: suggestion.end, endDate: suggestion.endDate }
        : defaultTimes(date)),
      messageId: message.id,
      folder,
      subject: message.subject?.slice(0, 420),
    })
  }
  const disabled = busy || !message || linked === undefined
  return {
    action: (
      <IconButton
        size="sm"
        variant="ghost"
        aria-label={label}
        title={label}
        disabled={disabled}
        onClick={choose}
      >
        <Icon size={18} />
      </IconButton>
    ),
    banner: item && (
      <div className="reader-calendar" data-linked={!!linked}>
        <Icon size={19} />
        <div className="reader-calendar-info">
          <strong>{linked ? t("已加入日程", "On your calendar") : t("发现日程", "Suggested event")}</strong>
          <span>
            {!linked && suggestion?.approximate && t("建议 ", "Suggested ")}
            {when(item, en)}
          </span>
        </div>
        <Button size="sm" onClick={choose} disabled={disabled}>
          {linked ? t("查看日程", "View event") : t("加入日程", "Add event")}
        </Button>
        {!linked && (
          <IconButton
            size="sm"
            variant="ghost"
            aria-label={t("忽略建议", "Dismiss suggestion")}
            title={t("忽略建议", "Dismiss suggestion")}
            onClick={() => {
              calendar.dismissed.add(key)
              setDismissed(true)
            }}
          >
            <X size={15} />
          </IconButton>
        )}
      </div>
    ),
    editor: editing && (
      <Suspense fallback={null}>
        <EventEditor
          email={email}
          initial={editing}
          approximate={suggestion?.approximate}
          close={() => setEditing(undefined)}
          changed={(saved) => {
            setEditing(undefined)
            if (saved) {
              setLinked(saved)
              calendar.select(saved.date, saved.id)
            }
          }}
        />
      </Suspense>
    ),
  }
}
