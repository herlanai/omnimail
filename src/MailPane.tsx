import { useCallback, useState, useEffect, useRef, useLayoutEffect, type RefObject } from "react"
import { Button, IconButton, Input, Surface, Spinner, Avatar } from "@openvibekit/ceraui"
import {
  ChevronLeft,
  ChevronRight,
  Megaphone,
  Pin,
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
import { feedback } from "./feedback"
import { MailDivider, useMailSplit } from "./MailDivider"
import { Reader, openPreview, previewWindow } from "./Reader"
import { formattedBody } from "./ReaderBody"
import { MailContextMenu, type MenuAction, type MenuTarget } from "./MailContextMenu"
import { exportMessage, messageLetter, type MailAction } from "./mail-actions"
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
export type PendingRead = { email: string; folder: Folder; id: string; result: Promise<unknown> }
function dateLabel(iso: string, en: boolean) {
  const date = new Date(iso)
  return date.toDateString() === new Date().toDateString()
    ? date.toLocaleTimeString(en ? "en" : "zh-CN", { hour: "2-digit", minute: "2-digit" })
    : date.toLocaleDateString(en ? "en" : "zh-CN", { month: "short", day: "numeric" })
}

export function MailPane({
  session,
  folder,
  cacheVersion,
  refreshCounts,
  pendingReads,
  openedInboxMessage,
  saveListWidth,
  cachedOnly,
  compose,
  reply,
}: {
  session: Session
  folder: Folder
  cacheVersion: number
  refreshCounts: () => Promise<void>
  pendingReads: RefObject<Set<PendingRead>>
  openedInboxMessage: (email: string) => void
  saveListWidth: (width: number) => void
  cachedOnly: boolean
  compose: (letter: Letter) => void
  reply: (s: string, initial?: Letter, original?: string) => void
}) {
  const { t, en } = useLocale()
  const { email, local } = session.account
  const pop = session.account.server?.protocol === "pop3"
  const outgoing = folder === "drafts" || folder === "sent"
  const [rows, setRows] = useState<Message[]>([])
  const [warning, setWarning] = useState("")
  const [more, setMore] = useState(false)
  const [paging, setPaging] = useState(false)
  const [error, setError] = useState("")
  const [filter, setFilter] = useState("")
  const [menu, setMenu] = useState<MenuTarget>()
  const closeMenu = useCallback(() => setMenu(undefined), [])
  const [menuBusy, setMenuBusy] = useState(false)
  const [changing, setChanging] = useState(false)
  const [orderVersion, reorder] = useState(0)
  const appliedOrder = useRef(0)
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
  const [syncing, setSyncing] = useState(false)
  const layout = useMailSplit(session.state.prefs.listWidth, saveListWidth)
  const list = useRef<HTMLDivElement>(null)
  const activeRead = useRef(0)
  const activeMenuAction = useRef(0)
  // The first IMAP refresh can still be in flight when a cached message opens.
  // Only apply its flags to rows that haven't been changed since it started.
  const flagVersion = useRef(0)
  const flags = useRef(new Map<string, { unread: boolean; version: number; pending?: Promise<void> }>())
  function withReadFlags(messages: Message[], since: number) {
    return messages.map((m) => {
      const flag = flags.current.get(m.id)
      return flag && (flag.pending || flag.version > since) ? { ...m, unread: flag.unread } : m
    })
  }
  function setUnread(id: string, unread: boolean, pending?: Promise<void>) {
    flags.current.set(id, { unread, version: ++flagVersion.current, pending })
    setRows((list) => list.map((row) => (row.id === id ? { ...row, unread } : row)))
    setDetails((current) => (current?.id === id ? { ...current, unread } : current))
  }
  function followRead({ id, result }: PendingRead) {
    const pending = result.then(
      () => setUnread(id, false),
      (e) => {
        setUnread(id, true)
        setNotice(t("未能同步已读状态。", "Couldn’t mark as read. ") + getError(e))
      },
    )
    setUnread(id, false, pending)
  }
  useLayoutEffect(() => {
    // Rejoin writes in progress if the user leaves and reopens this mailbox.
    for (const task of pendingReads.current) {
      if (task.email === email && task.folder === folder) followRead(task)
    }
    return () => {
      // A late body from a folder we left was never displayed.
      activeRead.current++
      activeMenuAction.current++
    }
  }, [email, folder, pendingReads])
  function opened(row: Message, message: Message) {
    const id = message.id
    setDetails({ ...message, unread: false })
    if (flags.current.get(id)?.pending) return
    if (row.unread && folder === "inbox") openedInboxMessage(email)
    if (!message.unread || local || pop) {
      if (row.unread) {
        setUnread(id, false)
        void refreshCounts()
      }
      return
    }
    // IMAP body fetches use PEEK. Mark only the message actually displayed,
    // without holding up the reader or navigation on a network round trip.
    const result = call("mail.action", { email, folder, id, action: "read" })
    const task = { email, folder, id, result }
    pendingReads.current.add(task)
    followRead(task)
    function finished() {
      pendingReads.current.delete(task)
      void refreshCounts()
    }
    void result.then(finished, finished)
  }
  useLayoutEffect(() => {
    if (layout.split && details)
      list.current?.querySelector('[aria-current="true"]')?.scrollIntoView({ block: "nearest" })
  }, [details?.id, layout.split])
  const [readingId, setReadingId] = useState<string>()
  const reading = !!readingId
  const appliedCache = useRef(cacheVersion)
  useEffect(() => {
    let current = true
    setError("")
    // Keep the current list and open letter usable during a manual refresh.
    if (version === 0) setLoading(true)
    setWarning("")
    // Opening a new-mail alert already has a fresh snapshot. Manual refresh
    // still goes through the network as usual.
    const fromAlert = cachedOnly && version === 0
    const sync = !fromAlert && !local && (!pop || folder === "inbox")
    async function load() {
      try {
        if (sync) {
          // Show the disk snapshot before the Keychain or network is needed.
          const cachedAt = flagVersion.current
          const cached = await call("mail.list", { email, folder, cached: true })
          if (!current) return
          if (cached.messages?.length || version > 0) {
            setRows(withReadFlags(cached.messages ?? [], cachedAt))
            setMore(!!cached.more)
            setLoading(false)
          }
          setSyncing(true)
        }
        const started = flagVersion.current
        const result = await call("mail.list", { email, folder, cached: fromAlert || undefined })
        if (!current) return
        setRows(withReadFlags(result.messages ?? [], started))
        setMore(!!result.more)
        setWarning(result.warning ?? "")
        if (sync) void refreshCounts()
      } catch (e) {
        if (current) setError(getError(e))
      } finally {
        if (current) {
          setLoading(false)
          setSyncing(false)
        }
      }
    }
    void load()
    return () => {
      current = false
    }
  }, [email, folder, version, pop, local, cachedOnly])
  useEffect(() => {
    const orderChanged = appliedOrder.current !== orderVersion
    if ((!orderChanged && appliedCache.current === cacheVersion) || loading || syncing || paging || reading)
      return
    const inbox = ["inbox", "promotions", "subscriptions"].includes(folder)
    if (!orderChanged && !outgoing && !inbox && !(pop && folder === "starred")) return
    // Refresh all loaded pages together. Leave the reader, filter, focus and
    // scroll containers mounted even if the open message leaves the list.
    let active = true
    async function refreshCache() {
      const started = flagVersion.current
      const messages: Message[] = []
      let more = true
      do {
        const page = await call("mail.list", { email, folder, cached: true, offset: messages.length })
        if (!active) return
        messages.push(...(page.messages ?? []))
        more = !!page.more && !!page.messages?.length
      } while (more && messages.length < rows.length)
      appliedCache.current = cacheVersion
      appliedOrder.current = orderVersion
      setRows(withReadFlags(messages, started))
      setMore(more)
      setWarning("")
    }
    void refreshCache().catch(() => {
      if (active && orderChanged)
        setNotice(t("请刷新列表查看置顶顺序。", "Refresh the list to see pin changes."))
    })
    return () => {
      active = false
    }
  }, [
    orderVersion,
    cacheVersion,
    email,
    folder,
    outgoing,
    pop,
    loading,
    syncing,
    paging,
    reading,
    rows.length,
  ])
  async function loadMore() {
    setPaging(true)
    setError("")
    try {
      const next = await call("mail.list", { email, folder, offset: rows.length })
      setRows((current) => current.concat(next.messages ?? []))
      setMore(!!next.more)
    } catch (e) {
      setError(getError(e))
    } finally {
      setPaging(false)
    }
  }
  const visible = rows.filter((m) =>
    [m.from, m.fromName, m.to, m.subject, m.preview]
      .join(" ")
      .toLowerCase()
      .includes(filter.trim().toLowerCase()),
  )
  const position = visible.findIndex((m) => m.id === details?.id)
  const target = menu && visible.find((row) => row.id === menu.id)
  useEffect(() => {
    if (menu && !target) closeMenu()
  }, [menu, target, closeMenu])

  function openMenu(id: string, row: HTMLButtonElement, x = 0, y = 0) {
    if (changing || paging || menuBusy) return
    const keyboard = !x && !y
    if (keyboard) {
      const bounds = row.getBoundingClientRect()
      x = bounds.left + 24
      y = bounds.top + 24
    }
    setMenu({ id, row, keyboard, x, y })
  }

  async function act(m: Message, action: MailAction) {
    setChanging(true)
    try {
      const { id } = m
      if (action === "unread") await flags.current.get(id)?.pending
      await call("mail.action", { email, folder, id, action })
      if (action === "read" || action === "unread") {
        setUnread(id, action === "unread")
      } else if (action === "pin" || action === "unpin") {
        reorder((v) => v + 1)
        return
      } else if (action === "star" || (action === "unstar" && folder !== "starred")) {
        // Keep a concurrent automatic Seen update independent of this flag.
        const star = (row: Message) => (row.id === id ? { ...row, starred: action === "star" } : row)
        setRows((list) => list.map(star))
        setDetails((current) => current && star(current))
      } else {
        const moved = {
          unstar: t("已取消星标", "Star removed"),
          promotions: t("已归入广告邮件", "Moved to Promotions"),
          subscriptions: t("已归入订阅", "Moved to Subscriptions"),
          inbox: t("已移回收件箱", "Moved back to Inbox"),
          trash: t("已移入已删除", "Moved to Trash"),
          junk: t("已移入垃圾邮件", "Moved to Spam"),
        }
        setNotice(moved[action])
        setDetails((current) => (current?.id === id ? undefined : current))
        setRows((list) => list.filter((row) => row.id !== id))
        bump((n) => n + 1)
      }
      await refreshCounts()
    } finally {
      setChanging(false)
    }
  }

  async function choose(m: Message, action: MenuAction) {
    closeMenu()
    if (menuBusy || changing || paging) return
    setMenuBusy(true)
    setError("")
    setNotice("")
    if (readingId === m.id) {
      activeRead.current++
      setReadingId(undefined)
    }
    const token = ++activeMenuAction.current
    const query = { email, folder, id: m.id }
    try {
      if (action === "export") {
        if (await exportMessage(email, folder, m.id)) setNotice(t("已导出邮件", "Message exported"))
      } else if (action === "window" && session.state.desktop) {
        await call("mail.reader", { query, english: en })
      } else if (
        action === "window" ||
        action === "edit" ||
        action === "reply" ||
        action === "replyAll" ||
        action === "forward"
      ) {
        // Reserve the browser window during the click, before awaiting the body.
        const view = action === "window" ? openPreview() : null
        if (action === "window" && !view)
          throw new Error(t("请允许打开阅读窗口", "Allow pop-ups to open the reader."))
        try {
          const message = details?.id === m.id ? details : await readMessage({ ...query, peek: true })
          if (token !== activeMenuAction.current || view?.closed) {
            view?.close()
            return
          }
          if (!message || message.id !== m.id)
            throw new Error(t("无法读取这封邮件", "Couldn’t read this message."))
          if (view) {
            const dark = session.state.prefs.dark
            previewWindow(message, dark, formattedBody(message.richBody, dark), view)
          } else if (action !== "window") compose(messageLetter(message, email, action, en))
        } catch (e) {
          view?.close()
          throw e
        }
      } else await act(m, action)
    } catch (e) {
      if (token === activeMenuAction.current) setError(getError(e))
    } finally {
      setMenuBusy(false)
    }
  }

  async function read(m: Message) {
    const token = ++activeRead.current
    setReadingId(m.id)
    setError("")
    try {
      const message = await readMessage({ email, folder, id: m.id })
      if (message && message.id === m.id && token === activeRead.current) opened(m, message)
    } catch (e) {
      if (token === activeRead.current) setError(getError(e))
    } finally {
      if (token === activeRead.current) setReadingId(undefined)
    }
  }
  return (
    <section className="mail-pane" ref={layout.pane} data-split={layout.split}>
      {notice && (
        <div role="status" className="notice">
          {notice}
        </div>
      )}
      <section
        id="mail-list-panel"
        className="mail-list-panel"
        aria-label={t("邮件列表", "Message list")}
        hidden={!layout.split && !!details}
        style={{ width: layout.split ? layout.width : "100%" }}
      >
        <div className="list-tools">
          <Input
            type="search"
            leading={<Search size={17} />}
            aria-label={t("搜索当前文件夹", "Search this folder")}
            placeholder={
              local
                ? t("搜索当前文件夹", "Search this folder")
                : t("搜索已加载的邮件", "Search loaded messages")
            }
            value={filter}
            onValueChange={setFilter}
          />

          <div className="spacer" />
          <Sender session={session} disabled={menuBusy || reading || paging} />
          <IconButton
            aria-label={t("刷新邮箱", "Refresh")}
            title={t("刷新邮箱", "Refresh")}
            disabled={menuBusy || reading || loading || paging || syncing}
            size="sm"
            onClick={() => bump((n) => n + 1)}
          >
            {syncing ? <Spinner /> : <RefreshCw size={16} />}
          </IconButton>
        </div>

        <div className="mail-rows" ref={list}>
          {error && !details && <p role="alert">{error}</p>}
          {warning && <p role="status">{feedback(warning, en)}</p>}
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
                    aria-current={details?.id === m.id || undefined}
                    aria-haspopup="menu"
                    aria-expanded={menu?.id === m.id}
                    data-menu-open={menu?.id === m.id || undefined}
                    disabled={paging || menuBusy}
                    onContextMenu={(e) => {
                      e.preventDefault()
                      openMenu(m.id, e.currentTarget, e.clientX, e.clientY)
                    }}
                    onKeyDown={(e) => {
                      if (e.key !== "ContextMenu" && !(e.shiftKey && e.key === "F10")) return
                      e.preventDefault()
                      openMenu(m.id, e.currentTarget)
                    }}
                    onClick={() => void read(m)}
                  >
                    {!layout.split && (
                      <Avatar size={38} alt="" fallback={by[0]?.toUpperCase() || t("信", "M")} />
                    )}
                    <span className="mail-summary">
                      <span>
                        <strong>
                          {by ||
                            (outgoing ? t("无收件人", "No recipient") : t("未知发件人", "Unknown sender"))}
                        </strong>
                        {m.pinned && (
                          <Pin className="mail-pin" size={14} aria-label={t("已置顶", "Pinned")} />
                        )}
                        {m.starred && <Star size={14} color="#bb9149" fill="#e8bf76" />}
                        <time>{dateLabel(m.date, en)}</time>
                      </span>
                      <b>{m.subject || t("无主题", "No subject")}</b>
                      <small>{m.preview || (m.warning && feedback(m.warning, en))}</small>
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
          {more && (
            <div className="mail-load-more">
              <Button
                size="sm"
                disabled={menuBusy || reading || paging || syncing}
                onClick={() => void loadMore()}
              >
                {paging ? t("正在加载…", "Loading…") : t("加载更多邮件", "Load more messages")}
              </Button>
            </div>
          )}
        </div>
      </section>
      {menu && target && (
        <MailContextMenu
          target={menu}
          message={target}
          folder={folder}
          close={closeMenu}
          choose={(action) => void choose(target, action)}
        />
      )}
      {layout.split && <MailDivider {...layout} />}
      {(details || layout.split) && (
        <section className="reader-panel" aria-label={t("邮件详情", "Message details")}>
          {details && error && <p role="alert">{error}</p>}
          {details ? (
            <Reader
              key={details.id}
              m={details}
              menuBusy={menuBusy}
              onAction={(action) => act(details, action)}
              session={session}
              folder={folder}
              compose={compose}
              reply={reply}
              back={() => {
                activeRead.current++
                setReadingId(undefined)
                setDetails(undefined)
              }}
              navigation={
                position >= 0 && (
                  <>
                    <IconButton
                      size="sm"
                      variant="ghost"
                      aria-label={t("上一封", "Previous message")}
                      title={t("上一封", "Previous message")}
                      disabled={reading || position === 0}
                      onClick={() => void read(visible[position - 1])}
                    >
                      <ChevronLeft size={16} />
                    </IconButton>
                    <span>
                      {position + 1} / {visible.length}
                    </span>
                    <IconButton
                      size="sm"
                      variant="ghost"
                      aria-label={t("下一封", "Next message")}
                      title={t("下一封", "Next message")}
                      disabled={reading || position + 1 >= visible.length}
                      onClick={() => void read(visible[position + 1])}
                    >
                      <ChevronRight size={16} />
                    </IconButton>
                  </>
                )
              }
            />
          ) : (
            <div className="reader-placeholder">
              {reading ? <Spinner /> : <MailOpen size={34} strokeWidth={1.4} />}
              {reading
                ? t("加载正文…", "Loading message…")
                : t("选择一封邮件开始阅读", "Select a message to read")}
            </div>
          )}
        </section>
      )}
      {(menuBusy || (reading && (!layout.split || details))) && (
        <div className="reading-status">
          <Spinner />
          {menuBusy ? t("正在处理…", "Working…") : t("加载正文…", "Loading message…")}
        </div>
      )}
    </section>
  )
}
