import { createFileRoute } from "@tanstack/react-router"
import { lazy, Suspense, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react"
import {
  Button,
  CeraProvider,
  Dialog,
  IconButton,
  Input,
  ScrollArea,
  SegmentedControl,
  Spinner,
  type Glaze,
} from "@openvibekit/ceraui"
import {
  ArrowLeft,
  BookUser,
  CalendarDays,
  PenLine,
  Command,
  Menu,
  MessageSquare,
  Moon,
  PanelLeft,
  Plus,
  Search,
  Settings as Gear,
  CircleCheck,
  Info,
  Sun,
  Trash2,
  X,
} from "lucide-react"
import {
  call,
  streamCall,
  getError,
  type Account,
  type Chat,
  type Letter,
  type Session,
  type State,
  type SettingsTab,
} from "../api"
import { chatTitle, Locale, useLanguage, useLocale } from "../locale"
import { hasContact } from "../contacts"
import { Settings } from "../Settings"
import { ChatPane } from "../ChatPane"
import type { ComposerHandle } from "../ComposePane"
import { draftReply, type ReplyThread } from "../ReplyChat"
import { MailPane, type PendingRead } from "../MailPane"
import { FolderNavigation } from "../FolderNavigation"
import { folderCount, folderName, isCustomFolder, isInboxView, type Folder } from "../folders"
import { MailUpdates, useInboxActivity } from "../MailUpdates"
import { SendStatus, useOutbox, type Delivery } from "../Outbox"
import { localDay } from "../calendar-dates"
import { MailIcon, mailHint, Notice, Sender } from "../shared"
import mark from "../../assets/mark.png"

export const Route = createFileRoute("/")({ component: App })
const CalendarPane = lazy(() => import("../CalendarPane"))
const ContactBook = lazy(() => import("../ContactBook"))
const ComposePane = lazy(() => import("../ComposePane"))
type EditorDraft = { initial: Letter; reviewSend: boolean; original?: string; recovery?: Delivery }
type ContactPage = {
  kind: "contacts"
  from?: string
  selected?: string
  addSender?: { name: string; email: string }
}

function afterReading(account: Account, folder: Folder): Account {
  if (folder === "drafts") return account
  if (isCustomFolder(folder))
    return {
      ...account,
      folders: account.folders?.map((f) =>
        f.id === folder ? { ...f, unread: Math.max(0, f.unread - 1) } : f,
      ),
    }
  const count = Math.max(0, folderCount(account, folder) - 1)
  if (folder === "inbox") return { ...account, unread: count }
  return { ...account, unreadByFolder: { ...account.unreadByFolder, [folder]: count } }
}

function applyPendingReads(snapshot: State, pending: Set<PendingRead>) {
  if (!snapshot.accounts || !pending.size) return
  snapshot.accounts = snapshot.accounts.map((account) => {
    for (const { email, folder } of pending) {
      if (email === account.email) account = afterReading(account, folder)
    }
    return account
  })
}

function SidebarScroll({ children }: { children: ReactNode }) {
  const { t } = useLocale()
  const idle = useRef<number | undefined>(undefined)
  useEffect(() => () => window.clearTimeout(idle.current), [])
  return (
    <ScrollArea
      className="sidebar-scroll"
      aria-label={t("邮箱与最近对话", "Mail and recent chats")}
      finish="flat"
      radius={0}
      onScroll={({ currentTarget: viewport }) => {
        viewport.toggleAttribute("data-scrolling", true)
        window.clearTimeout(idle.current)
        idle.current = window.setTimeout(() => viewport.removeAttribute("data-scrolling"), 700)
      }}
    >
      {children}
    </ScrollArea>
  )
}

// OmniGo's hidden-inset title bar reports a positive height even when zoomed.
// Full screen writes 0px, sometimes after the last resize. Observe that update
// directly so the workspace and popups portaled to body change together.
function useNativeFullscreen(desktop?: boolean) {
  useLayoutEffect(() => {
    if (!desktop) return
    const root = document.documentElement
    const update = () => {
      const height = root.style.getPropertyValue("--omnigo-titlebar-height")
      root.toggleAttribute("data-native-fullscreen", height === "0px")
    }
    update()
    const observer = new MutationObserver(update)
    observer.observe(root, { attributes: true, attributeFilter: ["style"] })
    return () => {
      observer.disconnect()
      root.removeAttribute("data-native-fullscreen")
    }
  }, [desktop])
}

function App() {
  const [state, setState] = useState<State>()
  useNativeFullscreen(state?.desktop)
  const [selectedSection, setSelectedSection] = useState<"chat" | "compose" | Folder>("chat")
  const [page, setPage] = useState<{ kind: "calendar" } | ContactPage>()
  const calendarOpen = page?.kind === "calendar"
  const contacts = page?.kind === "contacts" ? page : undefined
  const [calendarSelection, setCalendarSelection] = useState<{ date: string; id?: string }>()
  const [calendarRevision, updateCalendar] = useState(0)
  const [dismissed] = useState(() => new Set<string>())
  const [chat, setChat] = useState<Chat | null>(null)
  const [text, setText] = useState("")
  const [preview, setPreview] = useState("")
  const [pending, setPending] = useState("")
  const [error, setError] = useState("")
  const [settings, setSettings] = useState<SettingsTab | null>(null)
  const [compact, setCompact] = useState(false)
  const [drawer, setDrawer] = useState(false)
  const [search, setSearch] = useState<string | null>(null)
  const [remove, setRemove] = useState<Chat | null>(null)
  const [writing, setWriting] = useState(false)
  const [composing, setComposing] = useState<(EditorDraft & { key: number }) | null>(null)
  const snapshot = useRef<ComposerHandle | null>(null)
  const [reply, setReply] = useState<ReplyThread>()
  const [replyInput, setReplyInput] = useState("")
  const [dirty, setDirty] = useState(false)
  const [replace, setReplace] = useState<EditorDraft>()
  const [notice, setNotice] = useState("")
  const [cacheVersion, setCacheVersion] = useState(0)
  const [folderVersions, setFolderVersions] = useState<Record<string, number>>({})
  const [outgoingVersions, setOutgoingVersions] = useState<Record<string, number>>({})
  const [mailTarget, setMailTarget] = useState<{ email: string; key: number; folder?: Folder; id?: string }>()
  const unreadRequest = useRef(0)
  const pendingReads = useRef(new Set<PendingRead>())
  const locale = useLanguage(state?.prefs.language, (language) => void preferences({ language }))
  const { en, t } = locale
  const busy = !!pending || writing
  const outbox = useOutbox(({ id, from }) => {
    if (id && chat?.email === from && chat.messageId === id) setChat((c) => (c === chat ? null : c))
    outgoingChanged(new Set([from]))
  })
  const unfinished = dirty || outbox.items.some((item) => item.phase !== "sent")
  useEffect(() => {
    if (!notice) return
    const timer = setTimeout(() => setNotice(""), 5500)
    return () => clearTimeout(timer)
  }, [notice])
  useEffect(() => {
    if (!unfinished) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
      e.returnValue = true
    }
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [unfinished])
  // An alert or calendar link opens that mailbox without changing the sender of an unfinished
  // conversation or a draft kept in the editor.
  const browsing = selectedSection !== "chat" && selectedSection !== "compose"
  const selected = browsing && mailTarget ? mailTarget.email : state?.prefs.email
  const account = state?.accounts?.find((a) => a.email === selected) ?? state?.accounts?.[0]
  // Custom folders and provider-specific categories may disappear on account switch.
  const section = browsing && account && !folderName(account, selectedSection, en) ? "inbox" : selectedSection
  const visibleInbox = section === "inbox" && !page ? account?.email : undefined
  const { inboxes, arrived } = useInboxActivity(state?.accounts, visibleInbox, en)
  useEffect(() => {
    if (section !== selectedSection) setSelectedSection(section)
  }, [section, selectedSection])
  useEffect(() => {
    if (mailTarget && (!browsing || account?.email !== mailTarget.email)) setMailTarget(undefined)
  }, [browsing, account?.email, mailTarget])

  function setSection(next: typeof selectedSection) {
    setPage(undefined)
    setSelectedSection(next)
  }
  function selectDay(date: string, id?: string) {
    setCalendarSelection({ date, id })
  }
  function mailChanged(emails?: ReadonlySet<string>) {
    if (account && (!emails || emails.has(account.email))) setCacheVersion((v) => v + 1)
    void refreshCounts()
  }
  function outgoingChanged(emails?: ReadonlySet<string>) {
    // Sending can update both Sent and Drafts. Re-read only the local snapshot
    // for the affected accounts, without touching the active editor or sender.
    const owners = emails ?? state?.accounts?.map((a) => a.email) ?? []
    setOutgoingVersions((versions) => {
      const next = { ...versions }
      for (const email of owners) next[email] = (next[email] ?? 0) + 1
      return next
    })
    void refreshCounts()
  }
  function openedMessage(email: string, folder: Folder) {
    unreadRequest.current++
    setState((current) => {
      if (!current?.accounts) return current
      const accounts = current.accounts.map((a) => (a.email === email ? afterReading(a, folder) : a))
      return { ...current, accounts }
    })
  }
  async function refreshCounts() {
    const request = ++unreadRequest.current
    try {
      const next = await call("app.state", {})
      if (request !== unreadRequest.current) return
      // A list sync or another message can finish while this IMAP flag is
      // still pending. Keep the badge consistent with the visible rows.
      applyPendingReads(next, pendingReads.current)
      const counts = new Map(next.accounts?.map((a) => [a.email, a]))
      setState((current) => {
        if (!current?.accounts) return current
        const accounts = current.accounts.map((a) => {
          const updated = counts.get(a.email)
          if (!updated) return a
          const { unread, unreadByFolder, drafts, folders } = updated
          return { ...a, unread, unreadByFolder, drafts, folders }
        })
        return { ...current, accounts }
      })
    } catch {
      // A transient background failure must not interrupt the current activity.
    }
  }

  async function refresh() {
    unreadRequest.current++
    try {
      const next = await call("app.state", {})
      applyPendingReads(next, pendingReads.current)
      const live = next.accounts?.filter((a) => !a.local)
      if (live?.length) next.accounts = live
      const available = (email: string) => next.accounts?.some((a) => a.email === email)
      setChat((current) => (current && !available(current.email) ? null : current))
      setReply((current) => (current && !available(current.from) ? undefined : current))
      setState(next)
    } catch (e) {
      setError(getError(e))
    }
  }
  useEffect(() => {
    void refresh()
  }, [])
  useEffect(() => {
    function key(e: KeyboardEvent) {
      if (e.key === "Escape") {
        if (!document.querySelector("dialog[open]")) {
          if (drawer) setDrawer(false)
          else setPage(undefined)
        }
        return
      }
      if (
        (!e.metaKey && !e.ctrlKey) ||
        e.isComposing ||
        settings ||
        remove ||
        document.querySelector("dialog[open]")
      )
        return
      if (e.key.toLowerCase() === "n") {
        e.preventDefault()
        if (e.shiftKey) startLetter()
        else reset()
      }
      if (e.key.toLowerCase() === "k") {
        e.preventDefault()
        if (!busy) setSearch("")
      }
      if (e.key === "\\") {
        e.preventDefault()
        setCompact((c) => !c)
      }
    }
    window.addEventListener("keydown", key)
    return () => window.removeEventListener("keydown", key)
  })
  function startLetter(initial?: Letter, reviewSend = false, recovery?: Delivery) {
    if (busy || !account) return
    if (initial) {
      const existing =
        initial.id &&
        outbox.items.find(({ letter }) => letter.id === initial.id && letter.from === initial.from)
      if (existing && !recovery) {
        if (existing.phase === "sending" || existing.phase === "sent") {
          setError(
            t("这封邮件已提交，请勿重复发送。", "This message was already submitted. Don’t send it again."),
          )
          return
        }
        recovery = existing
      }
      const next = { initial: recovery?.letter ?? initial, reviewSend, recovery }
      if (dirty) setReplace(next)
      else openEditor(next)
    } else if (composing) openEditor()
    else openEditor({ initial: { from: account.email, to: "", subject: "", body: "" }, reviewSend: false })
  }
  function openEditor(next?: EditorDraft) {
    if (next) {
      const { from, to, subject } = next.initial
      setReply(
        next.original
          ? { from, to, subject, original: next.original, body: "", turns: [], saved: false }
          : undefined,
      )
      setReplyInput("")
      setComposing({ ...next, key: Date.now() })
      setDirty(!!next.recovery)
      if (next.recovery) outbox.dismiss(next.recovery.key)
    }
    setError("")
    setDrawer(false)
    setSection(next?.original ? "chat" : "compose")
  }
  function replyInChat(prompt: string, initial?: Letter, original?: string) {
    if (!initial || !original) return reset(prompt)
    if (dirty) setReplace({ initial, reviewSend: false, original })
    else openEditor({ initial, reviewSend: false, original })
  }
  function showChat() {
    if (section === "compose") {
      const current = snapshot.current?.capture()
      const context = current?.reply
      if (current && context && state?.accounts?.some((a) => a.email === current.letter.from)) {
        const { from, to, subject } = current.letter
        const previous =
          reply?.original === context.original && reply.from === from && reply.to === to ? reply : undefined
        if (!previous) setReplyInput("")
        setReply({
          from,
          to,
          subject,
          original: context.original,
          body: context.text.replace(/!\[[^\]]*\]\(data:image\/[^)]+\)/gi, t("[图片]", "[Image]")).trim(),
          turns: previous?.turns ?? [],
          saved: !!current.letter.id && !dirty,
          warning: previous?.warning,
          declined: !dirty && previous?.declined,
        })
      } else setReply(undefined)
    }
    setSection("chat")
    setError("")
  }
  function returnToReply(reviewSend = false) {
    if (busy || !composing) return
    setComposing({ ...composing, reviewSend })
    setError("")
    setSection("compose")
  }
  async function submitReply(request: string) {
    if (busy || !reply) return
    if (reply.body) {
      if (
        /^(?:(?:好[的啊]?|可以|要|是的?|确认|请|直接|帮我)?[，, ]*(?:发送(?:这封邮件|回复)?|发吧|发出去|发出|发给他|发给她)|好的?|可以|要|是的?|确认|yes(?:,? please)?|(?:please )?send(?: it| this reply)?)[！!。. ]*$/i.test(
          request,
        )
      ) {
        setReplyInput("")
        returnToReply(true)
        return
      }
      if (
        /^(?:暂不发送|先不发|不要发送|不发|不用|不要|否|no|not now|keep (?:the )?draft)[！!。. ]*$/i.test(
          request,
        )
      ) {
        setReplyInput("")
        setReply({ ...reply, declined: true })
        return
      }
    }
    const current = snapshot.current?.capture()
    if (
      !current?.reply ||
      current.letter.from !== reply.from ||
      current.letter.to !== reply.to ||
      current.reply.original !== reply.original
    ) {
      setError(t("回复内容已变更，请返回编辑器确认。", "The reply changed. Check it in the editor."))
      return
    }
    if (!state?.model.name) {
      setSettings("model")
      return
    }
    setPending(request)
    setError("")
    setReplyInput("")
    try {
      const { letter, body, warning } = await draftReply(current, request, en, setPreview)
      setReply({
        ...reply,
        body,
        warning,
        saved: true,
        declined: false,
        turns: [...reply.turns, request],
      })
      setComposing({ initial: letter, key: Date.now(), reviewSend: false })
      setDirty(false)
      await refresh()
    } catch (e) {
      setError(getError(e))
      setReplyInput(request)
    } finally {
      setPreview("")
      setPending("")
    }
  }
  function openChatDraft(c: Chat, reviewSend: boolean) {
    if (c.saved && c.draft) startLetter({ ...c.draft, id: c.messageId }, reviewSend)
  }
  function reset(value = "") {
    if (busy) return
    setReply(undefined)
    setReplyInput("")
    setSection("chat")
    setChat(null)
    setText(value)
    setDrawer(false)
    setError("")
    setSearch(null)
    requestAnimationFrame(() => document.querySelector<HTMLTextAreaElement>("textarea.prompt")?.focus())
  }
  async function preferences(change: Partial<State["prefs"]>) {
    if (!state) return
    const prefs = { ...state.prefs, ...change }
    setState({ ...state, prefs })
    try {
      await call("app.preferences", prefs)
      if (change.email) await refresh()
    } catch (e) {
      setError(getError(e))
      await refresh()
    }
  }
  function select(email: string) {
    if (busy || account?.email === email) return
    setMailTarget(undefined)
    if (section === "chat" && (chat?.saved || reply)) {
      reset()
      if (calendarOpen) setPage(page)
    }
    setDrawer(false)
    if (contacts) setPage({ ...contacts, from: undefined })
    void preferences({ email })
  }
  function saved(c: Chat) {
    setChat(c)
    setSection("chat")
    setError("")
    void refresh()
  }
  async function openChat(c: Chat) {
    if (busy) return
    setSearch(null)
    setDrawer(false)
    try {
      const { chat } = await call("chat.open", { id: c.id })
      if (chat) {
        setReply(undefined)
        setSection("chat")
        setText("")
        setChat(chat)
        setError("")
        if (chat.email !== account?.email) await preferences({ email: chat.email })
      }
    } catch (e) {
      setError(getError(e))
    }
  }
  async function submit(value: string) {
    if (!account || busy) return
    setPending(value)
    setError("")
    setText("")
    try {
      const result = await streamCall(
        "mail.chat",
        { email: account.email, text: value, id: chat?.id },
        setPreview,
      )
      if (result.chat) {
        saved(result.chat)
        if (result.reviewSend) openChatDraft(result.chat, true)
      }
    } catch (e) {
      setError(getError(e))
      setText(value)
    } finally {
      setPreview("")
      setPending("")
    }
  }
  function openFolder(key: Folder, target?: { email: string; id?: string }) {
    if (busy) return
    if (target) setMailTarget((old) => ({ ...target, folder: key, key: (old?.key ?? 0) + 1 }))
    // Keep the active mailbox but don't replay the link on a later visit.
    else if (mailTarget?.folder && key !== mailTarget.folder)
      setMailTarget({ email: mailTarget.email, key: mailTarget.key })
    setDrawer(false)
    setSection(key)
    setError("")
  }
  function closeEditor(destination: "sent" | "drafts" | "chat", message = "") {
    setDirty(false)
    setComposing(null)
    setReply(undefined)
    setReplyInput("")
    setSection(destination)
    setError("")
    setNotice(message)
  }

  if (!state || !account)
    return (
      <div className="boot">
        {error ? (
          <>
            <p>{error}</p>
            <button onClick={() => void refresh()}>{t("重试", "Retry")}</button>
          </>
        ) : (
          <Spinner />
        )}
      </div>
    )
  const session: Session = {
    account,
    state,
    select,
    inboxes,
    openIncoming: (email, folder) => openFolder(folder, { email }),
    refresh,
    openContacts: (sender) => {
      setDrawer(false)
      // Preserve the visible sender for “Write email” without serializing the draft.
      let from: string | undefined
      if (!calendarOpen && section === "compose") {
        from = snapshot.current?.from ?? composing?.initial.from
      } else if (!calendarOpen && section === "chat" && reply) from = reply.from
      // Decide once so deleting or changing a saved sender does not reopen the add dialog.
      setPage({
        kind: "contacts",
        from,
        selected: sender?.email,
        addSender: sender && !hasContact(state, sender.email) ? sender : undefined,
      })
    },
    calendar: {
      show: (event) => {
        selectDay(event.date, event.id)
        setPage({ kind: "calendar" })
      },
      select: selectDay,
      revision: calendarRevision,
      dismissed,
    },
    settings: (tab) => {
      setDrawer(false)
      setSettings(tab)
    },
  }
  const { glaze, dark } = state.prefs
  const hint = mailHint(session, en)
  const addingSender = contacts?.addSender
  const visiblePage = !addingSender && page
  const current =
    !addingSender && contacts
      ? t("通讯录", "Contacts")
      : calendarOpen
        ? t("日历", "Calendar")
        : folderName(account, section, en)
  const targeted = mailTarget?.folder === section && mailTarget.email === account.email
  // Arrival and send events only affect specific views. A bulk action can
  // affect any open folder in the account, including overlapping local stars.
  const watchesInbox = isInboxView(section) || (account.server?.protocol === "pop3" && section === "starred")
  const listVersion =
    section === "sent" || section === "drafts"
      ? (outgoingVersions[account.email] ?? 0)
      : watchesInbox
        ? cacheVersion
        : 0
  const history = state.chats ?? []
  async function refreshFolderAction() {
    // Some IMAP batches may succeed even if the final batch fails.
    setFolderVersions((versions) => ({
      ...versions,
      [session.account.email]: (versions[session.account.email] ?? 0) + 1,
    }))
    await refreshCounts()
  }
  const filtered = history.filter((c) =>
    chatTitle(c, en)
      .toLowerCase()
      .includes(search?.trim().toLowerCase() || ""),
  )
  return (
    <Locale.Provider value={locale}>
      <CeraProvider theme={dark ? "dark" : "light"} glaze={glaze as Glaze}>
        <div className="shell" data-compact={compact} data-drawer={drawer} data-native={state.desktop}>
          {drawer && (
            <button
              className="veil"
              aria-label={t("关闭侧栏", "Close sidebar")}
              onClick={() => setDrawer(false)}
            />
          )}
          <aside>
            <div className="brand" data-omnigo-drag="">
              <img className="brand-mark" src={mark} width="46" height="46" draggable="false" alt="" />
              <span className="wordmark">
                Omni<span>Mail</span>
              </span>
              <IconButton
                className="hide-drawer"
                variant="ghost"
                size="sm"
                aria-label={t("收起菜单", "Close menu")}
                onClick={() => setDrawer(false)}
              >
                <X size={18} />
              </IconButton>
            </div>
            <Button className="new-chat" disabled={busy} onClick={() => reset()}>
              <Plus size={19} />
              {t("新对话", "New chat")}
              <span className="key">
                <Command size={12} />N
              </span>
            </Button>
            <SidebarScroll>
              <FolderNavigation
                key={account.email}
                session={session}
                active={page?.kind ?? section}
                open={openFolder}
                disabled={busy}
                notify={setNotice}
                onDelete={() => setCacheVersion((v) => v + 1)}
                onMessagesChanged={refreshFolderAction}
                markRead={async (folder) => {
                  setError("")
                  try {
                    const { count } = await call("mail.readFolder", {
                      email: account.email,
                      folder: folder.key,
                    })
                    setNotice(
                      t(
                        `已将「${folder.name}」中的 ${count} 封邮件标为已读`,
                        `Marked ${count} ${count === 1 ? "message" : "messages"} in “${folder.name}” as read`,
                      ),
                    )
                  } catch (e) {
                    setError(getError(e))
                  } finally {
                    await refreshFolderAction()
                  }
                }}
              />
              <hr />
              <section aria-label={t("最近对话", "Recent chats")}>
                <div className="side-label">
                  {t("最近对话", "Recent chats")}
                  <IconButton
                    variant="ghost"
                    size="sm"
                    aria-label={t("搜索对话", "Search chats")}
                    title={t("搜索对话 ⌘ K", "Search chats ⌘ K")}
                    disabled={busy}
                    onClick={() => setSearch("")}
                  >
                    <Search size={15} />
                  </IconButton>
                </div>
                {!history.length && <div className="no-chat">{t("还没有对话", "No chats yet")}</div>}
                {history.map((c) => (
                  <div key={c.id} className="history-item">
                    <button
                      className="nav-row history"
                      aria-current={!page && section === "chat" && c.id === chat?.id ? "page" : undefined}
                      disabled={busy}
                      onClick={() => openChat(c)}
                      title={chatTitle(c, en)}
                    >
                      <MessageSquare size={15} />
                      <span>{chatTitle(c, en)}</span>
                    </button>
                    <IconButton
                      size="sm"
                      variant="ghost"
                      className="delete-chat"
                      aria-label={t("删除对话 ", "Delete chat ") + chatTitle(c, en)}
                      title={t("删除对话", "Delete chat")}
                      disabled={busy}
                      onClick={() => setRemove(c)}
                    >
                      <Trash2 size={14} />
                    </IconButton>
                  </div>
                ))}
              </section>
            </SidebarScroll>
            <div className="profile-area">
              <hr />
              <Sender session={session} profile disabled={busy} />
            </div>
          </aside>
          <main data-calendar={calendarOpen} data-page={visiblePage ? visiblePage.kind : undefined}>
            <header className="topbar" data-omnigo-drag="">
              <IconButton
                variant="ghost"
                className="panel"
                size="sm"
                aria-label={compact ? t("展开侧栏", "Show sidebar") : t("收起侧栏", "Hide sidebar")}
                title={compact ? hint?.label : undefined}
                onClick={() => setCompact(!compact)}
              >
                <MailIcon hint={compact ? hint : undefined}>
                  <PanelLeft size={19} />
                </MailIcon>
              </IconButton>
              <IconButton
                variant="ghost"
                className="show-drawer"
                size="sm"
                aria-label={t("打开菜单", "Open menu")}
                title={hint?.label}
                onClick={() => setDrawer(true)}
              >
                <MailIcon hint={hint}>
                  <Menu size={20} />
                </MailIcon>
              </IconButton>
              <div className="bar-line" />
              {visiblePage ? (
                <Button className="page-back" variant="ghost" size="sm" onClick={() => setPage(undefined)}>
                  <ArrowLeft size={17} />
                  {section === "chat"
                    ? t("返回对话", "Back to chat")
                    : section === "compose"
                      ? t("返回写信", "Back to draft")
                      : t("返回邮件", "Back to mail")}
                </Button>
              ) : (
                <SegmentedControl
                  className="mode-switch"
                  aria-label={t("写信方式", "Writing mode")}
                  value={section}
                  items={[
                    {
                      value: "chat",
                      label: (
                        <>
                          <MessageSquare size={15} />
                          {t("对话", "Chat")}
                        </>
                      ),
                    },
                    {
                      value: "compose",
                      label: (
                        <>
                          <PenLine size={15} />
                          {t("新邮件", "New mail")}
                        </>
                      ),
                    },
                  ]}
                  onValueChange={(value) => {
                    if (busy) return
                    if (value === "compose") startLetter()
                    else showChat()
                  }}
                />
              )}
              {current && (
                <strong className="folder-title" title={current}>
                  {current}
                </strong>
              )}
              <div className="spacer" />
              <IconButton
                variant="ghost"
                size="sm"
                title={t("通讯录", "Contacts")}
                aria-label={t("通讯录", "Contacts")}
                className="page-toggle"
                aria-pressed={!!contacts}
                disabled={busy}
                onClick={() => (contacts ? setPage(undefined) : session.openContacts())}
              >
                <BookUser size={19} />
              </IconButton>
              <IconButton
                className="calendar-toggle page-toggle"
                variant="ghost"
                size="sm"
                aria-label={t("日历", "Calendar")}
                title={t("日历", "Calendar")}
                aria-pressed={calendarOpen}
                disabled={busy}
                onClick={() => setPage(calendarOpen ? undefined : { kind: "calendar" })}
              >
                <CalendarDays size={19} />
              </IconButton>
              <IconButton
                variant="ghost"
                size="sm"
                aria-label={dark ? t("切换浅色", "Light mode") : t("切换深色", "Dark mode")}
                title={dark ? t("切换浅色", "Light mode") : t("切换深色", "Dark mode")}
                onClick={() => preferences({ dark: !dark })}
              >
                {dark ? <Sun size={19} /> : <Moon size={19} />}
              </IconButton>
              <IconButton
                variant="ghost"
                size="sm"
                aria-label={t("设置", "Settings")}
                title={t("设置", "Settings")}
                disabled={busy}
                onClick={() => setSettings("accounts")}
              >
                <Gear size={19} />
              </IconButton>
            </header>
            {error && <Notice message={error} clear={() => setError("")} />}
            {notice && (
              <div className="notice" role="status">
                {browsing ? <Info size={16} /> : <CircleCheck size={16} />}
                {notice}
                <IconButton
                  size="sm"
                  variant="ghost"
                  aria-label={t("关闭提示", "Dismiss")}
                  onClick={() => setNotice("")}
                >
                  <X size={15} />
                </IconButton>
              </div>
            )}
            {!!outbox.items.length && (
              <div className="send-tray">
                {outbox.items.map((item) => (
                  <SendStatus
                    key={item.key}
                    item={item}
                    busy={busy}
                    edit={() => startLetter(item.letter, false, item)}
                    dismiss={() => outbox.dismiss(item.key)}
                  />
                ))}
              </div>
            )}
            {page && (
              <Suspense
                fallback={
                  <div className="empty">
                    <Spinner />
                  </div>
                }
              >
                {contacts ? (
                  <ContactBook
                    session={session}
                    initialAddress={contacts.selected}
                    addSender={addingSender}
                    close={() => setPage(undefined)}
                    write={(to) => {
                      setPage(undefined)
                      const from =
                        state.accounts?.find((a) => a.email === contacts.from)?.email ?? account.email
                      startLetter({ from, to, subject: "", body: "" })
                    }}
                  />
                ) : (
                  <CalendarPane
                    key={account.email}
                    email={account.email}
                    day={calendarSelection?.date ?? localDay()}
                    selectedId={calendarSelection?.id}
                    select={selectDay}
                    revision={calendarRevision}
                    changed={() => updateCalendar((v) => v + 1)}
                    openMail={(folder, id) => {
                      if (!folderName(account, folder, en)) {
                        setNotice(t("找不到原邮件所在的文件夹。", "The original folder is unavailable."))
                        return
                      }
                      openFolder(folder as Folder, { email: account.email, id })
                    }}
                  />
                )}
              </Suspense>
            )}
            {composing && (
              <Suspense
                fallback={
                  !page && section === "compose" ? (
                    <div className="empty">
                      <Spinner />
                    </div>
                  ) : null
                }
              >
                <ComposePane
                  key={composing.key}
                  snapshot={snapshot}
                  initial={composing.initial}
                  restored={composing.recovery?.content}
                  reviewSend={composing.reviewSend}
                  active={!page && section === "compose"}
                  session={session}
                  dirty={dirty}
                  onDirty={setDirty}
                  onBusy={setWriting}
                  onClose={closeEditor}
                  onSend={(submission) => {
                    outbox.send(submission)
                    closeEditor("sent")
                    if (submission.letter.from !== state.prefs.email)
                      void preferences({ email: submission.letter.from })
                  }}
                  onSaved={(id, from) => {
                    if (id && chat?.email === from && chat.messageId === id) setChat(null)
                  }}
                />
              </Suspense>
            )}
            {section === "chat" ? (
              <ChatPane
                {...{ session, pending, preview }}
                chat={reply ? null : chat}
                text={reply ? replyInput : text}
                setText={reply ? setReplyInput : setText}
                submit={reply ? submitReply : submit}
                reply={
                  reply
                    ? {
                        thread: reply,
                        edit: () => returnToReply(),
                        review: () => returnToReply(true),
                        decline: () => setReply({ ...reply, declined: true }),
                      }
                    : undefined
                }
                drafts={() => openFolder("drafts")}
                compose={openChatDraft}
              />
            ) : section === "compose" ? null : (
              <MailPane
                key={section + account.email + (account.server?.protocol ?? "") + (mailTarget?.key ?? "")}
                session={session}
                folder={section}
                refreshCounts={refreshCounts}
                notify={setNotice}
                pendingReads={pendingReads}
                openedMessage={openedMessage}
                cacheVersion={listVersion}
                folderVersion={folderVersions[account.email] ?? 0}
                saveListWidth={(listWidth) => void preferences({ listWidth })}
                cachedOnly={targeted}
                initialMessageId={targeted ? mailTarget.id : undefined}
                reply={replyInChat}
                compose={startLetter}
              />
            )}
          </main>
          <MailUpdates
            accounts={state.accounts}
            busy={busy}
            changed={mailChanged}
            arrived={arrived}
            outgoing={outgoingChanged}
            open={(email, latestId) => {
              openFolder("inbox", { email, id: latestId })
            }}
          />
          {settings && (
            <Settings
              session={session}
              page={settings}
              notify={setNotice}
              notifications={(enabled) => void preferences({ muteNotifications: !enabled })}
              setGlaze={(glaze) => void preferences({ glaze })}
              setReflow={(reflow) => void preferences({ reflow })}
              close={() => setSettings(null)}
            />
          )}
          {replace && (
            <Dialog
              open
              title={t("替换正在编辑的邮件？", "Replace your current message?")}
              description={t(
                "未保存的修改将丢失。已保存的草稿会保留。",
                "Unsaved changes will be lost. Saved drafts will remain in the mailbox.",
              )}
              closeLabel={t("关闭", "Close")}
              onOpenChange={(open) => {
                if (!open) setReplace(undefined)
              }}
            >
              <div className="actions">
                <Button onClick={() => setReplace(undefined)}>{t("取消", "Cancel")}</Button>
                <Button
                  variant="danger"
                  onClick={() => {
                    openEditor(replace)
                    setReplace(undefined)
                  }}
                >
                  {t("替换", "Replace")}
                </Button>
              </div>
            </Dialog>
          )}
          {search !== null && (
            <Dialog
              title={t("搜索对话", "Search chats")}
              closeLabel={t("关闭", "Close")}
              open
              onOpenChange={(o) => {
                if (!o) setSearch(null)
              }}
            >
              <div className="form-stack">
                <Input
                  data-ce-autofocus=""
                  leading={<Search size={16} />}
                  placeholder={t("输入对话标题…", "Search by title…")}
                  value={search}
                  onValueChange={setSearch}
                />
                {filtered.map((c) => (
                  <button className="menu-option" key={c.id} onClick={() => openChat(c)}>
                    <MessageSquare size={16} />
                    {chatTitle(c, en)}
                  </button>
                ))}
                {!filtered.length && <p>{t("没有匹配的对话", "No matching chats")}</p>}
              </div>
            </Dialog>
          )}
          {remove && (
            <Dialog
              title={t("删除这段对话？", "Delete this chat?")}
              description={t(
                "删除后无法恢复对话，邮箱中的草稿会保留。",
                "The chat will be permanently removed. Your drafts will stay in the mailbox.",
              )}
              closeLabel={t("关闭", "Close")}
              open
              onOpenChange={(o) => {
                if (!o) setRemove(null)
              }}
            >
              <div className="actions">
                <Button onClick={() => setRemove(null)}>{t("取消", "Cancel")}</Button>
                <Button
                  variant="danger"
                  onClick={async () => {
                    try {
                      await call("chat.delete", { id: remove.id })
                      if (chat?.id === remove.id) reset()
                      await refresh()
                    } catch (e) {
                      setError(getError(e))
                    } finally {
                      setRemove(null)
                    }
                  }}
                >
                  {t("删除对话", "Delete chat")}
                </Button>
              </div>
            </Dialog>
          )}
        </div>
      </CeraProvider>
    </Locale.Provider>
  )
}
