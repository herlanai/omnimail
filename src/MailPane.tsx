import { useState, useEffect } from "react"
import { Button, IconButton, Input, Surface, Spinner, Avatar } from "@openvibekit/ceraui"
import {
  Megaphone,
  Rss,
  ShieldAlert,
  FilePenLine,
  Inbox,
  MailOpen,
  RefreshCw,
  Search,
  Send,
  Star,
  Trash2,
} from "lucide-react"
import { call, getError, readMessage, type Letter, type Message, type Session } from "./api"
import { useLocale } from "./locale"
import { Reader } from "./Reader"
import { Sender } from "./shared"

export const folders = [
  { key: "inbox", label: "收件箱", english: "Inbox", icon: Inbox },
  { key: "starred", label: "星标邮件", english: "Starred", icon: Star },
  { key: "drafts", label: "草稿箱", english: "Drafts", icon: FilePenLine },
  { key: "sent", label: "已发送", english: "Sent", icon: Send },
  { key: "subscriptions", label: "订阅", english: "Subscriptions", icon: Rss },
  { key: "promotions", label: "广告邮件", english: "Promotions", icon: Megaphone },
  { key: "junk", label: "垃圾邮件", english: "Spam", icon: ShieldAlert },
  { key: "trash", label: "已删除", english: "Trash", icon: Trash2 },
] as const
export type Folder = (typeof folders)[number]["key"]
function dateLabel(iso: string, en: boolean) {
  const date = new Date(iso)
  return date.toDateString() === new Date().toDateString()
    ? date.toLocaleTimeString(en ? "en" : "zh-CN", { hour: "2-digit", minute: "2-digit" })
    : date.toLocaleDateString(en ? "en" : "zh-CN", { month: "short", day: "numeric" })
}

export function MailPane({
  session,
  folder,
  compose,
  reply,
}: {
  session: Session
  folder: Folder
  compose: (letter: Letter) => void
  reply: (s: string) => void
}) {
  const { t, en } = useLocale()
  const { email, local } = session.account
  const [rows, setRows] = useState<Message[]>([])
  const [error, setError] = useState("")
  const [filter, setFilter] = useState("")
  const [details, setDetails] = useState<Message>()
  const [version, bump] = useState(0)
  const [notice, setNotice] = useState("")
  useEffect(() => {
    if (notice) {
      const timer = setTimeout(() => setNotice(""), 3300)
      return () => clearTimeout(timer)
    }
  }, [notice])
  const [loading, setLoading] = useState(true)
  const [reading, setReading] = useState(false)
  useEffect(() => {
    let current = true
    setError("")
    setLoading(true)
    setRows([])
    setDetails(undefined)
    call("mail.list", { email, folder })
      .then((r) => {
        if (current) setRows(r.messages ?? [])
      })
      .catch((e) => {
        if (current) setError(getError(e))
      })
      .finally(() => {
        if (current) setLoading(false)
      })
    return () => {
      current = false
    }
  }, [email, folder, version])
  const visible = rows.filter((m) =>
    [m.from, m.fromName, m.to, m.subject, m.preview]
      .join(" ")
      .toLowerCase()
      .includes(filter.trim().toLowerCase()),
  )
  const outgoing = folder === "drafts" || folder === "sent"
  async function read(m: Message) {
    setReading(true)
    setError("")
    try {
      const message = await readMessage({ email, folder, id: m.id })
      if (message) {
        setDetails(message)
        setRows((list) =>
          list.map((row) => (row.id === message.id ? { ...row, unread: message.unread } : row)),
        )
        if (local && m.unread) await session.refresh()
      }
    } catch (e) {
      setError(getError(e))
    } finally {
      setReading(false)
    }
  }
  return (
    <section className="mail-pane">
      {notice && (
        <div role="status" className="notice">
          {notice}
        </div>
      )}
      {details ? (
        <Reader
          key={details.id}
          m={details}
          session={session}
          folder={folder}
          compose={compose}
          reply={reply}
          back={() => setDetails(undefined)}
          update={(message, note) => {
            setDetails(message)
            if (note) setNotice(note)
            if (message)
              setRows((list) =>
                list.map((row) =>
                  row.id === message.id ? { ...row, unread: message.unread, starred: message.starred } : row,
                ),
              )
            else bump((n) => n + 1)
          }}
        />
      ) : (
        <>
          <div className="list-tools">
            <Input
              type="search"
              leading={<Search size={17} />}
              aria-label={t("搜索当前文件夹", "Search this folder")}
              placeholder={
                local
                  ? t("搜索当前文件夹", "Search this folder")
                  : t("搜索最近 50 封邮件", "Search the latest 50 messages")
              }
              value={filter}
              onValueChange={setFilter}
            />

            <div className="spacer" />
            <Sender session={session} disabled={reading} />
            <IconButton
              aria-label={t("刷新邮箱", "Refresh")}
              title={t("刷新邮箱", "Refresh")}
              disabled={reading || loading}
              size="sm"
              onClick={() => bump((n) => n + 1)}
            >
              <RefreshCw size={16} />
            </IconButton>
          </div>
          {error && <p role="alert">{error}</p>}
          {loading ? (
            <div className="empty">
              <Spinner />
              {t("正在读取邮件…", "Loading messages…")}
            </div>
          ) : visible.length ? (
            <Surface className="message-list">
              {visible.map((m) => {
                const by = outgoing ? m.to : m.fromName || m.from
                return (
                  <button
                    className={"mail-row" + (m.unread ? " unread" : "")}
                    key={m.id}
                    disabled={reading}
                    onClick={() => void read(m)}
                  >
                    <Avatar size={38} alt="" fallback={by[0]?.toUpperCase() || t("信", "M")} />
                    <span className="mail-summary">
                      <span>
                        <strong>{by || t("无收件人", "No recipient")}</strong>
                        {m.starred && <Star size={14} color="#bb9149" fill="#e8bf76" />}
                        <time>{dateLabel(m.date, en)}</time>
                      </span>
                      <b>{m.subject || t("无主题", "No subject")}</b>
                      <small>{m.preview}</small>
                    </span>
                  </button>
                )
              })}
            </Surface>
          ) : (
            !error && (
              <div className="empty">
                <MailOpen size={32} />
                {filter
                  ? t("没有匹配的邮件", "No matching messages")
                  : t("这里还没有邮件", "No messages here yet")}
              </div>
            )
          )}
        </>
      )}
      {reading && (
        <div className="reading-status">
          <Spinner />
          {t("加载正文…", "Loading message…")}
        </div>
      )}
    </section>
  )
}
