import type { Message } from "./api"
import { localDay } from "./calendar-dates"

type Source = Pick<Message, "subject" | "date" | "body" | "preview" | "attachments">
type Suggestion = {
  date: string
  endDate: string
  start: string
  end: string
  location: string
  title?: string
  approximate?: boolean
}

function dayAfter(date: Date, days: number) {
  return new Date(date.getFullYear(), date.getMonth(), date.getDate() + days)
}

function exactDate(year: number, month: number, day: number) {
  const date = new Date(year, month - 1, day)
  if (date.getFullYear() === year && date.getMonth() === month - 1 && date.getDate() === day) return date
}

const months = "jan feb mar apr may jun jul aug sep oct nov dec".split(" ")
const weekdays = "mon tue wed thu fri sat sun".split(" ")

// Anchor relative dates to the letter, never the day the reader reopens it.
function findDay(text: string, sent: Date) {
  const numeric =
    /(?:^|\D)(\d{4})[-/.](\d{1,2})[-/.](\d{1,2})(?!\d)/.exec(text) ||
    /(?:^|\D)(?:(\d{4})年)?(\d{1,2})月(\d{1,2})(?!\d)[日号]?/.exec(text)
  const english =
    /\b(jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|jun(?:e)?|jul(?:y)?|aug(?:ust)?|sep(?:t(?:ember)?)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)\.?\s+(\d{1,2})(?:st|nd|rd|th)?\b(?:,?\s+(\d{4}))?/i.exec(
      text,
    )
  const explicit = numeric || english
  if (explicit) {
    const year = numeric?.[1] || english?.[3]
    const month = numeric ? +numeric[2] : months.indexOf(explicit[1].slice(0, 3).toLowerCase()) + 1
    const day = +(numeric ? numeric[3] : explicit[2])
    const rollover = month < sent.getMonth() + 1 || (month === sent.getMonth() + 1 && day < sent.getDate())
    return {
      match: explicit,
      date: exactDate(year ? +year : sent.getFullYear() + Number(rollover), month, day),
    }
  }
  const relative = /[今明后][天日]|[今明](?=早|晚|晨)|\b(day after tomorrow|tomorrow|today)\b/i.exec(text)
  if (relative) {
    const days = /^后|^day/i.test(relative[0]) ? 2 : /^明|^tomorrow/i.test(relative[0]) ? 1 : 0
    return { match: relative, date: dayAfter(sent, days) }
  }
  const weekday =
    /([本这下]个?)?(?:周|星期|礼拜)([一二三四五六日天])|\b(?:(next|this)\s+)?(mon(?:day)?|tue(?:sday)?|wed(?:nesday)?|thu(?:rsday)?|fri(?:day)?|sat(?:urday)?|sun(?:day)?)\b/i.exec(
      text,
    )
  if (!weekday) return
  const target = weekday[2]
    ? "一二三四五六日".indexOf(weekday[2].replace("天", "日"))
    : weekdays.indexOf(weekday[4].slice(0, 3).toLowerCase())
  const delta = target - ((sent.getDay() + 6) % 7)
  const before = text.slice(0, weekday.index)
  if (/(?:上个?|last\s+)$/i.test(before)) return
  const week = weekday[1] || weekday[3] || /下周|下个?星期/.exec(before)?.[0]
  const next = week ? /^下|^next/i.test(week) : delta < 0
  return { match: weekday, date: dayAfter(sent, delta + (next ? 7 : 0)) }
}

const periods = /早上|上午|早晨?|凌晨|中午|下午|傍晚|晚上?|\b(?:morning|noon|afternoon|evening)\b/i
const clock =
  /(?:^|\D)(\d{1,2}|十[一二]?|[一二两三四五六七八九])(?:[:：](\d{2})(?!\d)|[点时](半|一刻|三刻|\d{1,2}分?)?|(?=\s*[ap]\.?m\b)|(?=\s*[-–]\s*\d{1,2}\s*[ap]m\b))(?:\s*([ap])\.?m\b\.?)?/i
const hours = "零 一 二 三 四 五 六 七 八 九 十 十一 十二".split(" ")

// A reschedule supersedes the old slot even when it only changes the time.
// Keep "next week" for messages like "下周二改到周四".
function revised(text: string, sent: Date) {
  const change =
    /(?:改|调整|推迟|延后|延期|提前)[到为至]|\b(?:moved?|rescheduled?|postponed?|changed?)\b[^\n.!?]{0,70}?\bto\b/i.exec(
      text,
    )
  if (!change) return text
  const old = text.slice(0, change.index)
  const update = text.slice(change.index + change[0].length)
  const day = findDay(update, sent)
  if (day) {
    if (/下周|下个?星期/.test(old) && /^(周|星期)/.test(day.match[0])) return "下周 " + update
    return update
  }
  if (!clock.test(update) && !periods.test(update)) return text
  const prior = findDay(old + change[0], sent)
  return prior ? prior.match[0] + " " + update : update
}

function minutes(match: RegExpExecArray, period = "") {
  const number = match[1].replace("两", "二")
  let hour = /^\d/.test(number) ? +number : hours.indexOf(number)
  const part = match[3]
  const minute =
    part === "半" ? 30 : part === "一刻" ? 15 : part === "三刻" ? 45 : parseInt(match[2] || part || "0", 10)
  if (hour < 0 || hour > 23 || minute > 59 || (match[4] && (hour < 1 || hour > 12))) return
  const when = match[4] || period
  if (hour < 12 && (/p|下午|晚|afternoon|evening/i.test(when) || (when === "中午" && hour < 6))) hour += 12
  if (hour === 12 && /^(?:a|凌晨)$/i.test(when)) hour = 0
  return hour * 60 + minute
}

function findTime(text: string) {
  const first = clock.exec(text)
  const period = periods.exec(first ? text.slice(0, first.index + 1) : text)?.[0]
  if (!first) {
    if (!period) return { allDay: true }
    let hour = 9
    if (/下午|afternoon/i.test(period)) hour = 14
    if (/中午|noon/i.test(period)) hour = 12
    if (/晚|evening/i.test(period)) hour = 19
    if (period === "凌晨") hour = 2
    return { start: hour * 60, approximate: true }
  }
  const rest = text.slice(first.index + first[0].length)
  const range = /^\s*(?:-|–|—|~|～|至|到|to)\s*/i.exec(rest)
  const second = range && clock.exec(rest.slice(range[0].length))
  const start = minutes(first, period || second?.[4])
  if (start === undefined) return
  if (!second || second.index > 3) return { start }
  const end = minutes(second, periods.exec(second.input)?.[0] || first[4] || period)
  if (end !== undefined && end > start) return { start, end }
}

function span(start: Date, end: Date, allDay: boolean, now: Date) {
  if (!(end > start && end > now) || end.getFullYear() > 9999) return
  return {
    date: localDay(start),
    endDate: localDay(allDay ? dayAfter(end, -1) : end),
    start: allDay ? "" : start.toTimeString().slice(0, 5),
    end: allDay ? "" : end.toTimeString().slice(0, 5),
  }
}

// Only consume event data already attached to this letter. Never open URLs,
// run alarms, send a response or infer a time zone we can't represent.
function invitation(data: string, now: Date): Suggestion | undefined {
  const raw = Uint8Array.from(atob(data), (c) => c.charCodeAt(0))
  const calendar = new TextDecoder("utf-8", { fatal: true }).decode(raw).replace(/\r?\n[ \t]/g, "")
  const parts = calendar.split(/^BEGIN:VEVENT$/im, 2)[1]?.split(/^END:VEVENT$/im, 2)
  if (parts?.length !== 2 || /^METHOD:CANCEL$/im.test(calendar) || /^STATUS:CANCELLED$/im.test(parts[0]))
    return
  const event = parts[0]
  function stamp(key: string) {
    const field = new RegExp(
      "^" + key + "((?:;[^:\\r\\n]+)?):(\\d{4})(\\d{2})(\\d{2})(?:T(\\d{2})(\\d{2})[0-5]\\d(Z)?)?$",
      "im",
    ).exec(event)
    if (!field) return
    const [, params, year, month, day, hour, minute, z] = field
    const date = exactDate(+year, +month, +day)
    if (!date || +hour > 23 || +minute > 59) return
    const zone = /;TZID=([^;]+)/i.exec(params)?.[1]
    if (hour && (z || zone === "UTC")) return new Date(Date.UTC(+year, +month - 1, +day, +hour, +minute))
    if (zone && zone !== Intl.DateTimeFormat().resolvedOptions().timeZone) return
    if (hour) date.setHours(+hour, +minute)
    return date
  }
  const start = stamp("DTSTART")
  const end = stamp("DTEND")
  if (!start || (!end && /^DTEND[:;]/im.test(event))) return
  const allDay = /^DTSTART(?:;[^:\r\n]+)?:\d{8}$/im.test(event)
  const times = span(start, end || (allDay ? dayAfter(start, 1) : new Date(+start + 3600000)), allDay, now)
  const value = (key: string, limit: number) =>
    new RegExp("^" + key + "(?:;[^:\\r\\n]+)?:(.*)$", "im")
      .exec(event)?.[1]
      .slice(0, limit)
      .replace(/[\0]|\\[nN]/g, " ")
      .replace(/\\([,;\\])/g, "$1")
      .trim()
  if (times) return { ...times, title: value("SUMMARY", 200), location: value("LOCATION", 300) || "" }
}

export function suggestSchedule(message: Source, now = new Date()): Suggestion | undefined {
  const file = message.attachments?.find((f) => /\.ics$/i.test(f.name) && f.data.length <= 96 * 1024)
  if (file) {
    try {
      return invitation(file.data, now)
    } catch {
      // A broken attachment must never prevent reading the message.
    }
  }
  const body = (message.body || message.preview || "")
    .slice(0, 8192)
    .split(
      /^[ \t]*(?:>|On .{1,300} wrote:|在.{1,300}写道[:：]|-+ *(?:原始?邮件|original message)|(?:发件人|From)[:：])/im,
      1,
    )[0]
  const subject = (message.subject || "").slice(0, 300)
  const text = body + "\n" + subject
  if (/已取消|取消(?:了|会议|预约|日程|通知|[。！\n]|$)|已作废|\bcancel(?:ed|led|lation)\b/i.test(text))
    return
  const chinese =
    /会议|开会|评审|讨论|邀请|预约|安排|日程|面试|活动|出发|航班|聚餐|晚餐|截止|提交|同步|见面|方便|一起|参加|地点[:：]|见[。！]|培训|讲座|签到|报到|预订|提醒/
  const english =
    /\b(?:meet(?:ing)?|invited?|invitation|appointment|review|interview|scheduled?|reservation|flight|lunch|dinner|event|conference|webinar|join|call|deadline|due|submit|available|reminder|training|workshop|see you)\b/i
  const intent = chinese.test(text) || english.test(text)
  if (!intent && !clock.test(text)) return
  let sent = new Date(message.date)
  if (!Number.isFinite(+sent)) return
  // Resolve relative days in the named zone, then show the suggested
  // appointment in local time. Leave ambiguous zone abbreviations alone.
  if (
    /\b(?:[ECMP][DS]?T|CEST|CET|BST|JST|AEST|Pacific Time|Eastern Time)\b|美[东西]时间|\d:\d{2}(?::\d{2})?Z\b|T\d{2}:\d{2}(?::\d{2})?[+-]\d{2}:?\d{2}/i.test(
      text,
    )
  )
    return
  const china = /北京时间|中国标准时间/.test(text)
  const utc = /\b(?:UTC|GMT)\b/i.test(text)
  if ((china && utc) || /\b(?:UTC|GMT)\s*[+-]/i.test(text)) return
  const zone = china ? 480 : utc ? 0 : undefined
  if (zone !== undefined) {
    const wall = new Date(+sent + zone * 60000)
    sent = new Date(wall.getUTCFullYear(), wall.getUTCMonth(), wall.getUTCDate())
  }
  const details = revised(body, sent)
  const found = findDay(details, sent) || findDay(revised(subject, sent), sent)
  if (!found?.date) return
  const { date, match } = found
  const offset = match.index + match[0].length
  const tail = match.input
    .slice(offset, offset + 80)
    .split(/[。！？]|\n(?!\s*(?:时间|time)[:：])/i, 1)[0]
    .replace(/^\s*[(（](?:周|星期)[一二三四五六日天][)）]/, "")
  // Keep the chosen day separate from a later appointment in the same sentence.
  const next = findDay(tail, sent)
  const after = next ? tail.slice(0, next.match.index).split(/[；;]|\b(?:and|or)\b/i, 1)[0] : tail
  const before = match.input.slice(Math.max(0, match.index - 40), match.index)
  // "Meet at 3 pm on Friday" and "Friday review" with the time in the body.
  const context = match.input !== details ? details.slice(0, 100) : findDay(before, sent) ? "" : before
  const time = findTime(clock.test(after) || periods.test(after) ? after : context)
  // A complete dated interval (e.g. "Friday 10 AM - 11 AM") can stand alone.
  if (!time || (!intent && time.end === undefined)) return
  const at = (minute: number) => {
    if (zone !== undefined && !time.allDay)
      return new Date(Date.UTC(date.getFullYear(), date.getMonth(), date.getDate(), 0, minute - zone))
    return new Date(date.getFullYear(), date.getMonth(), date.getDate(), 0, minute)
  }
  const end = time.end ?? (time.start === undefined ? 1440 : time.start + 60)
  const times = span(at(time.start ?? 0), at(end), !!time.allDay, now)
  if (!times) return
  const location =
    /(?:地点|地址|会场|\bwhere|\blocation|\bvenue)\s*[:：][ \t]*([^\r\n。；;]{1,120})/i
      .exec(body)?.[1]
      .trim() ||
    /在\s*([^\n，。！？]{1,24}会议室)/.exec(body)?.[1].trim() ||
    ""
  return { ...times, location, approximate: time.approximate }
}
