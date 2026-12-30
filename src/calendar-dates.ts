// Events use local wall times. Use UTC only for arithmetic on date-only values,
// so changing the selected day across a DST boundary still moves one cell.
export function localDay(d = new Date()) {
  return new Date(d.getTime() - d.getTimezoneOffset() * 60000).toISOString().slice(0, 10)
}

function dayKey(d: Date) {
  if (d.getUTCFullYear() < 1) return "0001-01-01"
  if (d.getUTCFullYear() > 9999) return "9999-12-31"
  return d.toISOString().slice(0, 10)
}

export function addDays(day: string, count: number) {
  const d = new Date(day)
  d.setUTCDate(d.getUTCDate() + count)
  return dayKey(d)
}

export function addMonths(day: string, count: number) {
  const d = new Date(day)
  const number = d.getUTCDate()
  d.setUTCMonth(d.getUTCMonth() + count + 1, 0)
  d.setUTCDate(Math.min(number, d.getUTCDate()))
  return dayKey(d)
}

export function defaultTimes(date: string, now = new Date()) {
  const next = now.getHours() * 60 + now.getMinutes()
  const minutes = date === localDay(now) ? Math.floor(next / 30) * 30 + 30 : 540
  const start = Math.min(23 * 60 + 30, minutes)
  return { start: clock(start), ...oneHourLater(date, clock(start)) }
}

function clock(minutes: number) {
  return String(Math.floor(minutes / 60) % 24).padStart(2, "0") + (minutes % 60 ? ":30" : ":00")
}

export function oneHourLater(date: string, start: string) {
  const hour = Number(start.slice(0, 2)) + 1
  return {
    end: String(hour % 24).padStart(2, "0") + start.slice(2),
    endDate: hour === 24 ? addDays(date, 1) : date,
  }
}
