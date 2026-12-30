import { useEffect, useMemo, useRef, useState } from "react"
import {
  Calendar,
  Button,
  IconButton,
  Spinner,
  type CalendarEvent,
  type CalendarView,
} from "@openvibekit/ceraui"
import { ChevronLeft, ChevronRight, Mail, MailX, Plus } from "lucide-react"
import { call, getError, type Schedule } from "./api"
import { addDays, addMonths, localDay } from "./calendar-dates"
import { useLocale } from "./locale"
import EventEditor, { newEvent } from "./EventEditor"
import "./calendar.css"

type Props = {
  email: string
  day: string
  selectedId?: string
  select: (date: string, id?: string) => void
  revision: number
  changed: () => void
  openMail: (folder: string, id: string) => void
}

// CeraUI uses one record per dot. Expand spans only within the visible
// month plus its partial weeks, including when the user starts on Sunday.
function calendarDots(events: Schedule[], from: string, to: string) {
  const dots: CalendarEvent[] = []
  for (const e of events) {
    const last = e.endDate < to ? e.endDate : to
    for (let date = e.date > from ? e.date : from; date <= last; date = addDays(date, 1)) {
      dots.push({ date, time: e.start, title: e.title })
      if (date === last) break
    }
  }
  return dots
}

export default function CalendarPane({ email, day, selectedId, select, revision, changed, openMail }: Props) {
  const { en, t } = useLocale()
  const [view, setView] = useState<CalendarView>("month")
  const [editing, setEditing] = useState<Schedule>()
  const [result, setResult] = useState<{ month: string; events: Schedule[]; error?: string }>()
  const [attempt, retry] = useState(0)
  const month = day.slice(0, 7) + "-01"
  const from = addDays(month, -6)
  const to = addDays(addMonths(month, 1), 5)
  useEffect(() => {
    let current = true
    async function load() {
      const events: Schedule[] = []
      while (current) {
        const page = await call("calendar.list", { email, from, to, offset: events.length })
        if (!current) return
        events.push(...(page.events ?? []))
        if (!page.more || !page.events?.length) break
      }
      if (current) setResult({ month, events })
    }
    void load().catch((e) => {
      if (current) setResult({ month, events: [], error: getError(e) })
    })
    return () => {
      current = false
    }
  }, [email, month, from, to, revision, attempt])

  const data = result?.month === month ? result : undefined
  const selectedEvent = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    selectedEvent.current?.scrollIntoView({ block: "nearest" })
  }, [data, selectedId])
  const dots = useMemo(() => calendarDots(data?.events ?? [], from, to), [data, from, to])
  const agenda = data?.events.filter((item) => item.date <= day && day <= item.endDate)
  const step = (amount: number) =>
    select(view === "month" ? addMonths(day, amount) : addDays(day, amount * 7))
  const prev = view === "month" ? t("上月", "Previous month") : t("上周", "Previous week")
  const next = view === "month" ? t("下月", "Next month") : t("下周", "Next week")
  const add = t("添加日程", "Add event")
  const original = t("打开原邮件", "Open email")
  const source = (event: Schedule) => {
    const { folder, messageId } = event
    return folder && messageId && !event.missing ? () => openMail(folder, messageId) : undefined
  }

  return (
    <div className="calendar-page">
      <div className="calendar-stack">
        <div className="calendar-card">
          <Calendar
            value={day}
            onValueChange={select}
            locale={en ? "en-US" : "zh-CN"}
            events={dots}
            view={view}
            onViewChange={setView}
          />
          {/* The built-in footer only supports quick inserts. Keep the same
              surface, with the shared editor and a direct link to each original. */}
          <div className="ce-cal-body calendar-bottom">
            <div className="ce-cal-footer">
              <div className="agenda-list" aria-live="polite" key={day}>
                {!data ? (
                  <div className="agenda-well">
                    <Spinner />
                  </div>
                ) : data.error ? (
                  <div className="agenda-well" role="alert">
                    {data.error}
                    <button onClick={() => retry(attempt + 1)}>{t("重试", "Retry")}</button>
                  </div>
                ) : !agenda?.length ? (
                  <button className="agenda-well" onClick={() => setEditing(newEvent(day))}>
                    {t("暂无日程", "Nothing planned")}
                  </button>
                ) : (
                  agenda.map((event) => {
                    const open = source(event)
                    const time = !event.start
                      ? t("全天", "All day")
                      : event.date === day
                        ? event.start
                        : event.endDate === day
                          ? t("至 ", "Until ") + event.end
                          : t("全天", "All day")
                    return (
                      <div className="agenda-well" key={event.id}>
                        <button
                          className="agenda-event"
                          ref={selectedId && event.id === selectedId ? selectedEvent : undefined}
                          aria-current={selectedId && event.id === selectedId ? "true" : undefined}
                          title={[event.title, event.start && event.start + "–" + event.end, event.location]
                            .filter(Boolean)
                            .join(" · ")}
                          onClick={() => setEditing(event)}
                        >
                          <time>{time}</time>
                          <b dir="auto">{event.title}</b>
                          {event.location && <small dir="auto">{event.location}</small>}
                        </button>
                        {open ? (
                          <button
                            className="agenda-source"
                            aria-label={original}
                            title={original + " · " + (event.subject || t("无主题", "No subject"))}
                            onClick={open}
                          >
                            <Mail size={16} />
                          </button>
                        ) : (
                          event.missing && (
                            <span
                              className="agenda-source"
                              title={t("原邮件已不可用", "Original email unavailable")}
                            >
                              <MailX size={16} />
                            </span>
                          )
                        )}
                      </div>
                    )
                  })
                )}
              </div>
              <button
                className="ce-cal-round"
                aria-label={add}
                title={add}
                onClick={() => setEditing(newEvent(day))}
              >
                <Plus />
              </button>
            </div>
          </div>
        </div>
        <div className="calendar-nav" role="group" aria-label={t("日期导航", "Date navigation")}>
          <IconButton size="sm" variant="ghost" aria-label={prev} title={prev} onClick={() => step(-1)}>
            <ChevronLeft size={18} />
          </IconButton>
          <Button size="sm" variant="ghost" onClick={() => select(localDay())}>
            {t("今天", "Today")}
          </Button>
          <IconButton size="sm" variant="ghost" aria-label={next} title={next} onClick={() => step(1)}>
            <ChevronRight size={18} />
          </IconButton>
        </div>
      </div>
      {editing && (
        <EventEditor
          email={email}
          initial={editing}
          close={() => setEditing(undefined)}
          openMail={source(editing)}
          changed={(saved) => {
            setEditing(undefined)
            select(saved?.date ?? day, saved?.id)
            changed()
          }}
        />
      )}
    </div>
  )
}
