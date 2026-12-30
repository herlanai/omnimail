import { useRef, useState } from "react"
import {
  Button,
  DatePicker,
  Dialog,
  Field,
  IconButton,
  Input,
  Switch,
  Textarea,
  TimePicker,
} from "@openvibekit/ceraui"
import { Mail, MailX, MapPin, Trash2 } from "lucide-react"
import { call, getError, type Schedule } from "./api"
import { defaultTimes, oneHourLater } from "./calendar-dates"
import { useLocale } from "./locale"
import "./event-editor.css"

export function newEvent(date: string): Schedule {
  return { date, ...defaultTimes(date), title: "", location: "", notes: "" }
}

export default function EventEditor({
  email,
  initial,
  approximate,
  close,
  changed,
  openMail,
}: {
  email: string
  initial: Schedule
  approximate?: boolean
  close: () => void
  changed: (saved?: Schedule) => void
  openMail?: () => void
}) {
  const { t, en } = useLocale()
  const locale = en ? "en-US" : "zh-CN"
  const dates = useRef<HTMLDivElement>(null)
  const [event, setEvent] = useState(initial)
  const [allDay, setAllDay] = useState(!initial.start)
  const [deleting, setDeleting] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const { title, date, endDate, start, end } = event
  const invalidRange = date > endDate || (!allDay && date === endDate && start >= end)
  function update(fields: Partial<Schedule>) {
    setEvent({ ...event, ...fields })
    setError("")
  }
  function moveStart(value: string) {
    const adjust = date && value && date === endDate && (start === "" || end <= value)
    update({ start: value, ...(adjust ? oneHourLater(date, value) : {}) })
  }
  function timeField(label: string, value: string, change: (value: string) => void) {
    return (
      <div className="ce-field">
        <span>{label}</span>
        <TimePicker label={label} locale={locale} value={value} onValueChange={change} />
      </div>
    )
  }
  async function submit() {
    if (busy) return
    setBusy(true)
    setError("")
    try {
      if (deleting && event.id) {
        await call("calendar.delete", { email, id: event.id })
        changed()
      } else {
        const result = await call("calendar.save", {
          email,
          event: {
            ...event,
            start: allDay ? "" : start,
            end: allDay ? "" : end,
            subject: undefined,
            missing: undefined,
          },
        })
        if (!result.event) throw new Error(t("未能保存日程，请重试。", "Couldn’t save the event. Try again."))
        changed(result.event)
      }
    } catch (e) {
      setError(getError(e))
      setBusy(false)
    }
  }
  return (
    <Dialog
      open
      className="event-editor"
      title={
        deleting
          ? t("删除日程？", "Delete event?")
          : initial.id
            ? t("编辑日程", "Edit event")
            : t("新建日程", "New event")
      }
      closeLabel={t("关闭", "Close")}
      onOpenChange={(open) => {
        if (open || busy) return
        const picker = dates.current?.querySelector<HTMLButtonElement>('button[aria-expanded="true"]')
        if (picker) {
          picker.click()
          picker.focus()
          return
        }
        close()
      }}
    >
      {deleting ? (
        <>
          <p>
            {t(
              `将删除「${initial.title}」。关联的邮件会保留。`,
              `“${initial.title}” will be deleted. Any linked email will be kept.`,
            )}
          </p>
          {error && <div role="alert">{error}</div>}
          <div className="actions">
            <Button
              disabled={busy}
              onClick={() => {
                setDeleting(false)
                setError("")
              }}
            >
              {t("取消", "Cancel")}
            </Button>
            <Button variant="danger" loading={busy} onClick={() => void submit()}>
              {t("确认删除", "Confirm deletion")}
            </Button>
          </div>
        </>
      ) : (
        <form
          className="form-stack event-fields"
          onSubmit={(e) => {
            e.preventDefault()
            if (title.trim() && !invalidRange) void submit()
          }}
        >
          <Field label={t("标题", "Title")}>
            <Input
              data-ce-autofocus=""
              autoComplete="off"
              required
              maxLength={200}
              value={title}
              onValueChange={(title) => update({ title })}
            />
          </Field>
          <div className="event-options">
            <label>
              <Switch
                checked={allDay}
                onChange={(e) => {
                  setAllDay(e.target.checked)
                  if (!e.target.checked && !start) update({ start: "09:00", end: "10:00" })
                }}
              />
              {t("全天", "All day")}
            </label>
            <small>{t("本地时间", "Local time")}</small>
          </div>
          <div ref={dates} className="event-dates ce-cal-settings" data-all-day={allDay}>
            <Field label={t("开始日期", "Start date")}>
              <DatePicker
                panelContainer={dates}
                lang={locale}
                aria-label={t("开始日期", "Start date")}
                required
                min="0001-01-01"
                max="9999-12-31"
                value={date}
                onValueChange={(value) =>
                  update({
                    date: value,
                    endDate: value && (date === endDate || endDate < value) ? value : endDate,
                  })
                }
              />
            </Field>
            {!allDay && timeField(t("开始时间", "Start time"), start, moveStart)}
            <Field label={t("结束日期", "End date")}>
              <DatePicker
                panelContainer={dates}
                lang={locale}
                aria-label={t("结束日期", "End date")}
                required
                min={date}
                max="9999-12-31"
                value={endDate}
                onValueChange={(endDate) => update({ endDate })}
              />
            </Field>
            {!allDay && timeField(t("结束时间", "End time"), end, (end) => update({ end }))}
          </div>
          {invalidRange ? (
            <div role="alert">{t("结束时间须晚于开始时间。", "End must be after start.")}</div>
          ) : (
            approximate &&
            !allDay &&
            start === initial.start && (
              <p>
                {t(
                  "邮件没有写明具体时间，请核对建议的时段。",
                  "The email gives no exact time. Check the suggested time.",
                )}
              </p>
            )
          )}
          <Field label={t("地点", "Location")}>
            <Input
              leading={<MapPin size={16} />}
              maxLength={300}
              value={event.location}
              onValueChange={(location) => update({ location })}
            />
          </Field>
          <Field label={t("备注", "Notes")}>
            <Textarea
              rows={2}
              maxLength={4000}
              value={event.notes}
              onChange={(e) => update({ notes: e.target.value })}
            />
          </Field>
          {event.messageId && (
            <div className="event-source">
              {event.missing ? <MailX size={16} /> : <Mail size={16} />}
              <bdi title={event.subject}>
                {event.missing
                  ? t("原邮件已不可用", "Original email unavailable")
                  : event.subject || t("无主题", "No subject")}
              </bdi>
              {openMail && !event.missing && (
                <button type="button" onClick={openMail} disabled={busy}>
                  {t("打开原邮件", "Open email")}
                </button>
              )}
            </div>
          )}
          {error && <div role="alert">{error}</div>}
          <div className="actions">
            {initial.id && (
              <IconButton
                variant="ghost"
                aria-label={t("删除日程", "Delete event")}
                title={t("删除日程", "Delete event")}
                disabled={busy}
                onClick={() => {
                  setDeleting(true)
                  setError("")
                }}
              >
                <Trash2 size={17} />
              </IconButton>
            )}
            <div className="spacer" />
            <Button onClick={close} disabled={busy}>
              {t("取消", "Cancel")}
            </Button>
            <Button variant="primary" type="submit" loading={busy} disabled={!title.trim() || invalidRange}>
              {t("保存", "Save")}
            </Button>
          </div>
        </form>
      )}
    </Dialog>
  )
}
