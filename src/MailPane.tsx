import { useCallback, useState, useEffect, useRef, useLayoutEffect, type RefObject } from "react"
import { Button, IconButton, Input, Surface, Spinner, Avatar } from "@openvibekit/ceraui"
import { ChevronLeft, ChevronRight, Pin, MailOpen, RefreshCw, Search, Star } from "lucide-react"
import { call, getError, readMessage, type Letter, type Message, type Session } from "./api"
import { useLocale } from "./locale"
import { feedback, gmailCategoryWarning } from "./feedback"
import { MailDivider, useMailSplit } from "./MailDivider"
import { Reader, openPreview, previewWindow } from "./Reader"
import { formattedBody } from "./ReaderBody"
import { MailContextMenu, type MenuAction } from "./MailContextMenu"
import type { MenuTarget } from "./ContextMenu"
import { exportMessage, messageLetter, type MailAction } from "./mail-actions"
import { Sender } from "./shared"
import { isGmailCategory, type Folder } from "./folders"
import { MoveMailDialog } from "./MoveMailDialog"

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
  folderVersion,
  refreshCounts,
  notify,
  pendingReads,
  openedMessage,
  saveListWidth,
  cachedOnly,
  initialMessageId,
  compose,
  reply,
}: {
  session: Session
  folder: Folder
  cacheVersion: number
  folderVersion: number
  refreshCounts: () => Promise<void>
  notify: (note: string) => void
  pendingReads: RefObject<Set<PendingRead>>
  openedMessage: (email: string, folder: Folder) => void
  saveListWidth: (width: number) => void
  cachedOnly: boolean
  initialMessageId?: string
  compose: (letter: Letter) => void
  reply: (s: string, initial?: Letter, original?: string) => void
}) {
  const { t, en } = useLocale()
  const { email, local, gmailCategories } = session.account
  const pop = session.account.server?.protocol === "pop3"
  const outgoing = folder === "drafts" || folder === "sent"
  const [rows, setRows] = useState<Message[]>([])
  const [warning, setWarning] = useState("")
  const [more, setMore] = useState(false)
  const [paging, setPaging] = useState(false)
  const [error, setError] = useState("")
  const [filter, setFilter] = useState("")
  const [move, setMove] = useState<Message>()
  const [menu, setMenu] = useState<MenuTarget>()
  const closeMenu = useCallback(() => setMenu(undefined), [])
  const [menuBusy, setMenuBusy] = useState(false)
  const [changing, setChanging] = useState(false)
  const [localVersion, refreshLocal] = useState(0)
  const appliedLocal = useRef(0)
  const reconcileMove = useRef(false)
  const [details, setDetails] = useState<Message>()
  const [fileError, setFileError] = useState("")
  const [fileAttempt, retryFiles] = useState(0)
  const pendingFiles = details?.attachmentsDeferred ? details.id : undefined
  const messageDate = details?.date
  useEffect(() => {
    if (!pendingFiles) return
    let active = true
    // Give the body a chance to paint before transferring the cached files.
    // A late download must not replace the current selection or its flags.
    const frame = requestAnimationFrame(async () => {
      try {
        const full = await readMessage({ email, folder, id: pendingFiles, cached: true, peek: true })
        if (!active) return
        if (full?.id !== pendingFiles || full.date !== messageDate || !full.attachments?.length)
          throw new Error(en ? "Reopen this message to load attachments." : "请重新打开邮件以加载附件。")
        setDetails((current) =>
          current?.id === pendingFiles && current.date === messageDate && current.attachmentsDeferred
            ? { ...current, attachments: full.attachments, attachmentsDeferred: false }
            : current,
        )
      } catch (e) {
        if (active) setFileError(getError(e))
      }
    })
    return () => {
      active = false
      cancelAnimationFrame(frame)
    }
  }, [pendingFiles, messageDate, email, folder, fileAttempt, en])
  const [preview, setPreview] = useState<{ row: Message; error?: string }>()
  const selected = preview?.row ?? details
  const reading = !!preview && !preview.error
  const [version, bump] = useState(0)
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
        notify(t("未能同步已读状态。", "Couldn’t mark as read. ") + getError(e))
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
    if (row.unread) openedMessage(email, folder)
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
    if (layout.split && selected)
      list.current?.querySelector('[aria-current="true"]')?.scrollIntoView({ block: "nearest" })
  }, [selected?.id, layout.split])
  const appliedCache = useRef(cacheVersion)
  const appliedFolder = useRef(folderVersion)
  useEffect(() => {
    let current = true
    setError("")
    // Keep the current list and open letter usable during a manual refresh.
    if (version === 0) setLoading(true)
    setWarning("")
    // Alert and calendar links target a specific local snapshot. Manual refresh
    // still goes through the network as usual.
    const fromLink = cachedOnly && version === 0
    const sync =
      !fromLink && !local && (!pop || folder === "inbox" || (gmailCategories && isGmailCategory(folder)))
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
        let result = await call("mail.list", { email, folder, cached: fromLink || undefined })
        if (!current) return
        const messages = [...(result.messages ?? [])]
        const targetId = fromLink && initialMessageId
        // Pins or an old Date header can put a new arrival on a later page.
        // Stay on the cached snapshot and never substitute another email.
        if (targetId) {
          while (
            result.more &&
            result.messages?.length &&
            !result.messages.some((row) => row.id === targetId)
          ) {
            result = await call("mail.list", { email, folder, cached: true, offset: messages.length })
            if (!current) return
            messages.push(...(result.messages ?? []))
          }
        }
        const loaded = withReadFlags(messages, started)
        setRows(loaded)
        setMore(!!result.more)
        setWarning(result.warning ?? "")
        if (targetId) {
          const target = loaded.find((row) => row.id === targetId)
          if (target) void read(target)
          else
            notify(
              folder === "inbox"
                ? t("这封邮件已不在收件箱中。", "This message is no longer in the inbox.")
                : t("这封邮件已不在此文件夹中。", "This message is no longer in this folder."),
            )
        }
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
  }, [email, folder, version, pop, local, gmailCategories, cachedOnly, initialMessageId])
  useEffect(() => {
    const bulkChanged = appliedFolder.current !== folderVersion
    const localChanged = appliedLocal.current !== localVersion || bulkChanged
    if ((!localChanged && appliedCache.current === cacheVersion) || loading || syncing || paging || reading)
      return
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
      appliedLocal.current = localVersion
      appliedFolder.current = folderVersion
      if (reconcileMove.current || bulkChanged) {
        reconcileMove.current = false
        setDetails((current) => (current && messages.some((m) => m.id === current.id) ? current : undefined))
        setPreview((current) =>
          current && messages.some((m) => m.id === current.row.id) ? current : undefined,
        )
      }
      const updated = withReadFlags(messages, started)
      setRows(updated)
      // A folder-wide read can also change the open letter's toolbar.
      setDetails((current) => {
        const row = current && updated.find((m) => m.id === current.id)
        return current && row && row.unread !== current.unread ? { ...current, unread: row.unread } : current
      })
      setMore(more)
      // Re-reading a delivery from disk doesn't confirm that Gmail's
      // category lookup succeeded. The next live refresh can clear it.
      setWarning((current) => (current === gmailCategoryWarning ? current : ""))
    }
    void refreshCache().catch(() => {
      if (active && localChanged)
        notify(t("请刷新列表查看最新邮件。", "Refresh the list to see your changes."))
    })
    return () => {
      active = false
    }
  }, [
    localVersion,
    cacheVersion,
    folderVersion,
    email,
    folder,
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
  const position = visible.findIndex((m) => m.id === selected?.id)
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
        refreshLocal((v) => v + 1)
        return
      } else if (action === "star" || (action === "unstar" && folder !== "starred")) {
        // Keep a concurrent automatic Seen update independent of this flag.
        const star = (row: Message) => (row.id === id ? { ...row, starred: action === "star" } : row)
        setRows((list) => list.map(star))
        setDetails((current) => current && star(current))
      } else {
        const moved = {
          unstar: t("已取消星标", "Star removed"),
          promotions: t(gmailCategories ? "已归入推广" : "已归入广告邮件", "Moved to Promotions"),
          subscriptions: t("已归入订阅", "Moved to Subscriptions"),
          inbox: t("已移回收件箱", "Moved back to Inbox"),
          trash: t("已移入已删除", "Moved to Trash"),
          junk: t("已移入垃圾邮件", "Moved to Spam"),
        }
        notify(moved[action])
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
    if (action === "move") {
      setMove(m)
      return
    }
    setMenuBusy(true)
    setError("")
    notify("")
    if (preview?.row.id === m.id) back()
    const token = ++activeMenuAction.current
    const query = { email, folder, id: m.id }
    try {
      if (action === "export") {
        if (await exportMessage(email, folder, m.id)) notify(t("已导出邮件", "Message exported"))
      } else if (action === "window" && session.state.desktop) {
        await call("mail.reader", {
          query,
          english: en,
          reflow: session.state.prefs.reflow,
        })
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
          const message =
            details?.id === m.id && !details.attachmentsDeferred
              ? details
              : await readMessage({ ...query, peek: true })
          if (token !== activeMenuAction.current || view?.closed) {
            view?.close()
            return
          }
          if (!message || message.id !== m.id)
            throw new Error(t("无法读取这封邮件", "Couldn’t read this message."))
          if (view) {
            const { dark, reflow } = session.state.prefs
            previewWindow(
              message,
              {
                dark,
                en,
                rich: formattedBody(message.richBody, dark, reflow),
                query,
                summary: message.aiSummary?.text,
              },
              view,
            )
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

  function back() {
    activeRead.current++
    setPreview(undefined)
    setDetails(undefined)
  }

  async function reloadLayout() {
    if (!details) return
    const token = activeRead.current
    const { id } = details
    const message = await readMessage({ email, folder, id, reload: true, peek: true, bodyFirst: true })
    if (token !== activeRead.current) return
    if (message?.id !== id || !message.richBody)
      throw new Error(t("无法重新加载原信排版", "Couldn’t reload the original formatting."))
    setDetails((current) => (current?.id === id ? { ...current, richBody: message.richBody } : current))
    notify(t("已更新原信排版、链接和图片信息", "Original layout, links and image references refreshed"))
  }

  async function read(m: Message) {
    if (reading && preview?.row.id === m.id) return
    if (details?.id === m.id && !m.unread) return
    const token = ++activeRead.current
    // Select immediately, but never pass a list summary to reply/forward or Seen.
    setDetails(undefined)
    setFileError("")
    setPreview({ row: m })
    setError("")
    try {
      const message = await readMessage({ email, folder, id: m.id, bodyFirst: true })
      if (token !== activeRead.current) return
      if (!message || message.id !== m.id)
        throw new Error(t("无法读取这封邮件", "Couldn’t read this message."))
      setPreview(undefined)
      opened(m, message)
    } catch (e) {
      if (token === activeRead.current) setPreview({ row: m, error: getError(e) })
    }
  }
  return (
    <section className="mail-pane" ref={layout.pane} data-split={layout.split}>
      <section
        id="mail-list-panel"
        className="mail-list-panel"
        aria-label={t("邮件列表", "Message list")}
        hidden={!layout.split && !!selected}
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
          {error && !selected && <p role="alert">{error}</p>}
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
                    aria-current={selected?.id === m.id || undefined}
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
      {move && (
        <MoveMailDialog
          session={session}
          source={folder}
          message={move}
          close={() => setMove(undefined)}
          moved={({ count, movedIds }, note) => {
            setMove(undefined)
            setError("")
            notify(note)
            if (count) {
              if (movedIds) {
                const removed = new Set(movedIds)
                if (preview && removed.has(preview.row.id)) back()
                setRows((current) => current.filter((m) => !removed.has(m.id)))
                setDetails((current) => (current && removed.has(current.id) ? undefined : current))
              } else {
                // Large moves omit IDs. Reconcile the reader against the reloaded pages.
                reconcileMove.current = true
              }
              refreshLocal((v) => v + 1)
            }
            void refreshCounts()
          }}
        />
      )}
      {menu && target && (
        <MailContextMenu
          target={menu}
          message={target}
          folder={folder}
          gmailCategories={gmailCategories}
          close={closeMenu}
          choose={(action) => void choose(target, action)}
        />
      )}
      {layout.split && <MailDivider {...layout} />}
      {(selected || layout.split) && (
        <section className="reader-panel" aria-label={t("邮件详情", "Message details")}>
          {selected && error && <p role="alert">{error}</p>}
          {selected ? (
            <Reader
              key={selected.id}
              m={selected}
              onSummary={(aiSummary) =>
                setDetails((current) =>
                  current?.id === selected.id && current.date === selected.date
                    ? { ...current, aiSummary }
                    : current,
                )
              }
              preview={preview && { error: preview.error, retry: () => void read(preview.row) }}
              files={
                pendingFiles
                  ? {
                      error: fileError,
                      retry: () => {
                        setFileError("")
                        retryFiles((n) => n + 1)
                      },
                    }
                  : undefined
              }
              menuBusy={menuBusy}
              onAction={(action) => act(selected, action)}
              reloadLayout={
                !local && details && (!pop || (!outgoing && /^pop-[0-9a-f]{64}$/.test(details.id)))
                  ? reloadLayout
                  : undefined
              }
              move={() => setMove(selected)}
              session={session}
              folder={folder}
              compose={compose}
              reply={reply}
              back={back}
              navigation={
                position >= 0 && (
                  <>
                    <IconButton
                      size="sm"
                      variant="ghost"
                      aria-label={t("上一封", "Previous message")}
                      title={t("上一封", "Previous message")}
                      disabled={position === 0}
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
                      disabled={position + 1 >= visible.length}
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
              <MailOpen size={34} strokeWidth={1.4} />
              {t("选择一封邮件开始阅读", "Select a message to read")}
            </div>
          )}
        </section>
      )}
      {menuBusy && (
        <div className="reading-status">
          <Spinner />
          {t("正在处理…", "Working…")}
        </div>
      )}
    </section>
  )
}
