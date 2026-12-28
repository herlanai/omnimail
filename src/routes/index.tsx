import { createFileRoute } from "@tanstack/react-router"
import { lazy, Suspense, useEffect, useRef, useState, type ReactNode } from "react"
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
  Check,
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
  Sun,
  Trash2,
  X,
} from "lucide-react"
import { call, getError, type Chat, type Letter, type Session, type State, type SettingsTab } from "../api"
import { chatTitle, Locale, useLanguage, useLocale } from "../locale"
import { Settings } from "../Settings"
import { ChatPane } from "../ChatPane"
import { MailPane, folders, type Folder } from "../MailPane"
import { Notice, Sender } from "../shared"
import mark from "../../assets/mark.png"

export const Route = createFileRoute("/")({ component: App })
const ComposePane = lazy(() => import("../ComposePane"))
const glazes = [
  ["ivory", "象牙白", "Ivory"],
  ["celadon", "青瓷", "Celadon"],
  ["mist", "雾蓝", "Mist"],
  ["rose", "胭脂", "Rose"],
  ["lilac", "丁香", "Lilac"],
] as const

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

function App() {
  const [state, setState] = useState<State>()
  const [section, setSection] = useState<"chat" | "compose" | Folder>("chat")
  const [chat, setChat] = useState<Chat | null>(null)
  const [text, setText] = useState("")
  const [pending, setPending] = useState("")
  const [error, setError] = useState("")
  const [settings, setSettings] = useState<SettingsTab | null>(null)
  const [compact, setCompact] = useState(false)
  const [drawer, setDrawer] = useState(false)
  const [search, setSearch] = useState<string | null>(null)
  const [remove, setRemove] = useState<Chat | null>(null)
  const [writing, setWriting] = useState(false)
  const [composing, setComposing] = useState<{ initial: Letter; key: number } | null>(null)
  const [dirty, setDirty] = useState(false)
  const [replace, setReplace] = useState<Letter>()
  const [notice, setNotice] = useState("")
  const locale = useLanguage(state?.prefs.language, (language) => void preferences({ language }))
  const { en, t } = locale
  const busy = !!pending || writing
  useEffect(() => {
    if (!notice) return
    const timer = setTimeout(() => setNotice(""), 5500)
    return () => clearTimeout(timer)
  }, [notice])
  useEffect(() => {
    if (!dirty) return
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault()
      e.returnValue = true
    }
    window.addEventListener("beforeunload", warn)
    return () => window.removeEventListener("beforeunload", warn)
  }, [dirty])
  const account = state?.accounts?.find((a) => a.email === state.prefs.email) ?? state?.accounts?.[0]

  async function refresh() {
    try {
      setState(await call("app.state", {}))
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
        setDrawer(false)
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
  function startLetter(initial?: Letter, force = false) {
    if (busy || !account) return
    if (initial && dirty && !force) {
      setReplace(initial)
      return
    }
    if (initial || !composing) {
      setComposing({
        initial: initial ?? { from: account.email, to: "", subject: "", body: "" },
        key: Date.now(),
      })
      setDirty(false)
    }
    setError("")
    setDrawer(false)
    setSection("compose")
  }
  function reset(value = "") {
    if (busy) return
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
    if (section === "chat" && chat?.saved) reset()
    setDrawer(false)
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
      const result = await call("mail.chat", { email: account.email, text: value, id: chat?.id })
      if (result.chat) saved(result.chat)
    } catch (e) {
      setError(getError(e))
      setText(value)
    } finally {
      setPending("")
    }
  }
  function openFolder(key: Folder) {
    if (busy) return
    setDrawer(false)
    setSection(key)
    setError("")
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
    refresh,
    settings: (tab) => {
      setDrawer(false)
      setSettings(tab)
    },
  }
  const { glaze, dark } = state.prefs
  const current = folders.find((f) => f.key === section)
  const history = state.chats ?? []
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
              <nav aria-label={t("邮箱文件夹", "Mail folders")}>
                <div className="side-label">{t("邮箱", "Mail")}</div>
                {folders.map(({ key, label, english, icon: Icon }) => {
                  const count = account.local
                    ? key === "drafts"
                      ? account.drafts
                      : key === "inbox"
                        ? account.unread
                        : 0
                    : 0
                  return (
                    <button
                      className="nav-row"
                      key={key}
                      disabled={busy}
                      aria-current={key === section ? "page" : undefined}
                      onClick={() => openFolder(key)}
                    >
                      <Icon size={18} />
                      {t(label, english)}
                      {count > 0 && <span className="count">{count}</span>}
                    </button>
                  )
                })}
              </nav>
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
                      aria-current={section === "chat" && c.id === chat?.id ? "page" : undefined}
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
          <main>
            <header className="topbar" data-omnigo-drag="">
              <IconButton
                variant="ghost"
                className="panel"
                size="sm"
                aria-label={compact ? t("展开侧栏", "Show sidebar") : t("收起侧栏", "Hide sidebar")}
                onClick={() => setCompact(!compact)}
              >
                <PanelLeft size={19} />
              </IconButton>
              <IconButton
                variant="ghost"
                className="show-drawer"
                size="sm"
                aria-label={t("打开菜单", "Open menu")}
                onClick={() => setDrawer(true)}
              >
                <Menu size={20} />
              </IconButton>
              <div className="bar-line" />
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
                  else {
                    setSection("chat")
                    setError("")
                  }
                }}
              />
              {current && <strong className="folder-title">{t(current.label, current.english)}</strong>}
              <div className="spacer" />
              <div className="glazes" role="group" aria-label={t("瓷面釉色", "Glaze")}>
                {glazes.map(([key, label, english]) => (
                  <button
                    key={key}
                    className={"swatch " + key}
                    title={t(label, english)}
                    aria-label={t(label, english)}
                    aria-pressed={glaze === key}
                    onClick={() => preferences({ glaze: key })}
                  >
                    {glaze === key && <Check size={12} strokeWidth={2.4} />}
                  </button>
                ))}
              </div>
              <div className="bar-line right-line" />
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
                <CircleCheck size={16} />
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
            {composing && (
              <Suspense
                fallback={
                  section === "compose" ? (
                    <div className="empty">
                      <Spinner />
                    </div>
                  ) : null
                }
              >
                <ComposePane
                  key={composing.key}
                  initial={composing.initial}
                  active={section === "compose"}
                  session={session}
                  dirty={dirty}
                  onDirty={setDirty}
                  onBusy={setWriting}
                  onClose={(destination, message) => {
                    setDirty(false)
                    setComposing(null)
                    setSection(destination)
                    setError("")
                    setNotice(message)
                  }}
                  onSaved={(id, from) => {
                    if (id && chat?.email === from && chat.messageId === id) setChat(null)
                  }}
                />
              </Suspense>
            )}
            {section === "chat" ? (
              <ChatPane
                {...{ session, chat, text, setText, pending, submit, saved }}
                drafts={() => openFolder("drafts")}
                compose={(c) => {
                  if (c.draft) startLetter({ ...c.draft, id: c.messageId })
                }}
              />
            ) : section === "compose" ? null : (
              <MailPane
                key={section + account.email}
                session={session}
                folder={section}
                reply={reset}
                compose={startLetter}
              />
            )}
          </main>
          {settings && <Settings session={session} page={settings} close={() => setSettings(null)} />}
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
                    startLetter(replace, true)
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
