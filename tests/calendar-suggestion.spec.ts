import { expect, test } from "@playwright/test"
import { suggestSchedule } from "../src/calendar-suggestion"

// Use wall times so the same fixtures work in any local time zone.
const sent = new Date(2026, 11, 30, 9, 15)
const message = { date: sent.toISOString(), subject: "", preview: "", body: "" }
const suggest = (body: string, subject = "", now = sent) =>
  suggestSchedule({ ...message, subject, body }, now)

test("the demo letters distinguish exact hours from an approximate afternoon", () => {
  expect(
    suggest("周五下午三点的会议室已经预订好了，记得带上最新的交互原型。", "周五的产品评审会"),
  ).toMatchObject({
    date: "2027-01-01",
    endDate: "2027-01-01",
    start: "15:00",
    end: "16:00",
  })
  expect(suggest("明天下午方便一起过一遍吗？", "新版首页设计反馈", new Date(2026, 11, 31, 8))).toMatchObject({
    date: "2026-12-31",
    start: "14:00",
    end: "15:00",
    approximate: true,
  })
  expect(
    suggest("想邀请你参加这个周末的摄影展。展览从周六上午十点开始，下午还有一场创作者分享会。"),
  ).toMatchObject({
    date: "2027-01-02",
    start: "10:00",
    end: "11:00",
  })
  expect(suggest("想和你确认一下下周的排期。周二讨论第一版方案，周四进行内部评审。")).toMatchObject({
    date: "2027-01-05",
    start: "",
    end: "",
  })
})

test("explicit dates, locations, ranges and midday use local wall time", () => {
  expect(suggest("时间：2027年1月5日下午两点半至四点\n地点：三楼会议室", "安排面试")).toMatchObject({
    date: "2027-01-05",
    start: "14:30",
    end: "16:00",
    location: "三楼会议室",
  })
  expect(suggest("请于1月2日前提交材料。")).toMatchObject({
    date: "2027-01-02",
    endDate: "2027-01-02",
    start: "",
    end: "",
  })
  expect(suggest("Conference on January 8th, 2027 at 11:30 am – 1:00 pm\nLocation: Room 204")).toMatchObject({
    date: "2027-01-08",
    start: "11:30",
    end: "13:00",
    location: "Room 204",
  })
  expect(suggest("Meeting next Monday, 3–4 PM")).toMatchObject({
    date: "2027-01-04",
    start: "15:00",
    end: "16:00",
  })
  expect(suggest("Join the call 2026-12-31 23:30")).toMatchObject({
    date: "2026-12-31",
    endDate: "2027-01-01",
    start: "23:30",
    end: "00:30",
  })
  expect(suggest("Interview tomorrow at 12 am")).toMatchObject({ start: "00:00", end: "01:00" })
  expect(suggest("Meet at 3 pm on Friday.")).toMatchObject({ date: "2027-01-01", start: "15:00" })
  expect(suggest("日期：明日\n时间：上午十一点一刻\n地点：展厅", "培训通知")).toMatchObject({
    date: "2026-12-31",
    start: "11:15",
    end: "12:15",
    location: "展厅",
  })
  expect(suggest("14:00 至 15:00，在 B 会议室见。", "周五安排")).toMatchObject({
    date: "2027-01-01",
    start: "14:00",
    end: "15:00",
    location: "B 会议室",
  })
})

test("reschedules use the replacement date and never borrow a time from a different day", () => {
  expect(suggest("会议从周二改到周四下午四点。")).toMatchObject({
    date: "2026-12-31",
    start: "16:00",
    end: "17:00",
  })
  expect(suggest("会议从下周二上午九点调整至周四下午四点。")).toMatchObject({
    date: "2027-01-07",
    start: "16:00",
  })
  expect(suggest("明天的面试从上午九点改为下午两点。")).toMatchObject({
    date: "2026-12-31",
    start: "14:00",
  })
  expect(suggest("The meeting moved from Tuesday to Friday 10 AM - 11 AM.")).toMatchObject({
    date: "2027-01-01",
    start: "10:00",
    end: "11:00",
  })
  expect(suggest("Friday 10 AM - 11 AM")).toMatchObject({
    date: "2027-01-01",
    start: "10:00",
    end: "11:00",
  })
  expect(suggest("会议时间：2027年1月15日（周五）下午三点。")).toMatchObject({
    date: "2027-01-15",
    start: "15:00",
  })
  expect(suggest("周四提交材料，周五下午四点评审。")).toMatchObject({
    date: "2026-12-31",
    start: "",
    end: "",
  })
  expect(suggest("Submit the draft tomorrow and meet on Friday at 3 pm.")).toMatchObject({
    date: "2026-12-31",
    start: "",
    end: "",
  })
  expect(suggest("周五上午十点开会，明天提交材料。")).not.toMatchObject({
    date: "2026-12-31",
    start: "10:00",
  })
})

test("explicit zones in free text are not assumed to be local times", () => {
  const expected = (iso: string) => {
    const d = new Date(iso)
    const local = new Date(+d - d.getTimezoneOffset() * 60000).toISOString()
    return { date: local.slice(0, 10), start: local.slice(11, 16) }
  }
  expect(suggest("Review on Friday 10:00 UTC")).toMatchObject(expected("2027-01-01T10:00:00Z"))
  expect(
    suggestSchedule(
      {
        ...message,
        date: "2026-12-30T17:00:00Z",
        body: "北京时间明天下午三点召开会议",
      },
      sent,
    ),
  ).toMatchObject(expected("2027-01-01T07:00:00Z"))
  for (const text of [
    "Review on Friday 10:00 UTC-7",
    "Your appointment is tomorrow at 5 PM PST.",
    "Call 2027-01-01T00:30:00Z",
    "Meeting 2027-01-05T07:00+08:00",
  ])
    expect(suggest(text), text).toBeUndefined()
})

test("stale, canceled, quoted, unrelated and impossible schedules stay quiet", () => {
  for (const text of [
    "Your code expires tomorrow at 3 PM.",
    "你咨询的字体授权范围已确认。",
    "明天下午的会议取消了。",
    "Our meeting on 2026-12-28 11:00",
    "今天早上7点开会。",
    "上周四的会议纪要",
    "Meeting notes from last Friday",
    "2027年2月29日下午五点开会。",
    "Meeting 2027-01-05 at 24:00",
    "Thank you.\nOn Friday, Alex wrote:\nJoin our meeting tomorrow at 2 PM.",
    "收到。\n> 下周一下午开会。",
  ])
    expect(suggest(text), text).toBeUndefined()
  expect(suggest("明天下午两点开会", "", new Date(2027, 0, 1))).toBeUndefined()
})

test("small iCalendar invitations handle folded UTF-8 text, exclusive ends and cancellations", () => {
  function invitation(fields: string) {
    const content = ["BEGIN:VCALENDAR", "BEGIN:VEVENT", fields, "END:VEVENT", "END:VCALENDAR"].join("\r\n")
    const attachments = [{ name: "meeting.ics", data: Buffer.from(content).toString("base64") }]
    return suggestSchedule({ ...message, body: "Meeting tomorrow", attachments }, sent)
  }
  expect(
    invitation(
      "DTSTART:20270101T083000\r\nDTEND:20270101T094500\r\nSUMMARY:项目\r\n 评审\r\nLOCATION:Room A\\, 2F",
    ),
  ).toMatchObject({
    date: "2027-01-01",
    endDate: "2027-01-01",
    start: "08:30",
    end: "09:45",
    title: "项目评审",
    location: "Room A, 2F",
  })
  expect(invitation("DTSTART;VALUE=DATE:20270101\r\nDTEND;VALUE=DATE:20270104")).toMatchObject({
    date: "2027-01-01",
    endDate: "2027-01-03",
    start: "",
    end: "",
  })
  expect(invitation("STATUS:CANCELLED\r\nDTSTART:20270101T083000")).toBeUndefined()
  expect(invitation("DTSTART:20260230T083000")).toBeUndefined()
  expect(invitation("DTSTART;TZID=Unknown/Zone:20270101T083000")).toBeUndefined()
  const utc = new Date("2027-01-01T22:30:00Z")
  expect(invitation("DTSTART:20270101T223000Z")).toMatchObject({
    start: utc.toTimeString().slice(0, 5),
    end: new Date(+utc + 3600000).toTimeString().slice(0, 5),
  })
})
