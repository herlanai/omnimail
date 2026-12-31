import { useId, useMemo, useState, type ReactNode } from "react"
import { createRoot } from "react-dom/client"
import { Avatar, Button, Dialog, IconButton, SegmentedControl, Skeleton, Surface } from "@openvibekit/ceraui"
import {
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronDown,
  Copy,
  ExternalLink,
  Forward,
  FolderInput,
  Languages,
  Mail,
  MailOpen,
  Megaphone,
  PenLine,
  RefreshCw,
  Reply,
  Rss,
  ShieldAlert,
  Sparkles,
  Star,
  Trash2,
  Undo2,
  UserRoundPlus,
  ContactRound,
  X,
} from "lucide-react"
import { call, getError, type Letter, type Message, type Session } from "./api"
import { useLocale } from "./locale"
import { feedback } from "./feedback"
import { hasContact } from "./contacts"
import { destinations, messageLetter, type MailAction } from "./mail-actions"
import type { Folder } from "./folders"
import { MenuItem } from "./ContextMenu"
import { ReaderAI, ReaderSummary, readerTask } from "./ReaderAI"
import { StreamPreview, useStreamPreview } from "./StreamPreview"
import { SourceMail, type Summary, type SummaryLink } from "./SummaryLinks"
import { bindReaderLinks } from "./reader-links"
import { formattedBody, plainBody, ReaderBody, ReaderMenu } from "./ReaderBody"
import { PreviewImageMenu, useReaderImages, type ImageSource } from "./ReaderImages"
import { ReaderAttachments } from "./ReaderAttachments"
import { useMessageEvent } from "./ReaderCalendar"
import readerHTML from "./reader-html.css?inline"
import "./reader.css"

type Props = {
  m: Message
  onSummary: (summary: Summary) => void
  preview?: { error?: string; retry: () => void }
  files?: { error: string; retry: () => void }
  onAction: (action: MailAction) => Promise<void>
  reloadLayout?: () => Promise<void>
  menuBusy: boolean
  move: () => void
  folder: Folder
  session: Session
  navigation?: ReactNode
  back: () => void
  compose: (d: Letter) => void
  reply: (value: string, initial?: Letter, original?: string) => void
}

// Some immutable examples have offline translations when no model is set.
const demoEnglish: Record<string, string> = {
  "in-0":
    "Hi,\n\nI’ve looked over the new homepage and really like the overall direction. I have a few suggestions for navigation and the mobile layout. Are you free tomorrow afternoon to go over them together?",
  "in-1":
    "I’ve booked the meeting room for Friday at 3 PM. Remember to bring the latest interactive prototype. See you then!",
  "in-2":
    "I’d love to invite you to this weekend’s photography exhibition. It opens at 10 AM on Saturday, with an artist talk in the afternoon. Hope to see you there!",
  "in-3":
    "Could we confirm next week’s schedule? I suggest discussing the first draft on Tuesday and holding an internal review on Thursday. Does that work for you?",
  "in-4":
    "I’ve confirmed the font license covers use in desktop and mobile apps. Feel free to reach out if you have any other questions.",
  "in-5": "Our January reading list is ready! Send me your suggestions and we’ll vote this weekend.",
  "in-6":
    "The client has confirmed that we’re starting next week. Are you free today to discuss responsibilities and timing?",
  "sent-1": "Hi Ran,\n\nI’ll be joining the book club this month too. See you this weekend!",
}

export function openPreview() {
  const view = window.open("", "_blank", "popup,width=820,height=760")
  if (view) view.opener = null
  return view
}

export function previewWindow(
  m: Message,
  {
    dark,
    en,
    rich,
    query,
    summary,
  }: { dark: boolean; en: boolean; rich: DocumentFragment | null; query: ImageSource; summary?: string },
  view = openPreview(),
) {
  if (!view) return false
  const doc = view.document
  doc.title = m.subject + " · OmniMail"
  doc.body.style.cssText =
    "padding:7vw;max-width:680px;margin:auto;font:16px/1.8 system-ui;overflow-wrap:anywhere;" +
    (dark ? "color:#f5f3ef;background:#242322" : "color:#302d29;background:#f7f5f1")
  const title = doc.createElement("h2"),
    meta = doc.createElement("p"),
    text = doc.createElement("div")
  title.textContent = m.subject
  meta.textContent = m.from + " → " + m.to + " · " + new Date(m.date).toLocaleDateString()
  meta.style.cssText = "opacity:.68;font-size:14px;margin-bottom:2em"
  const style = doc.createElement("style")
  style.textContent = `
    ${readerHTML}
    body{color-scheme:${dark ? "dark" : "light"};--ce-muted:light-dark(#686661,#bcbab4);
      --ce-well:light-dark(#f4f4f4,#343434);--ce-line:light-dark(#47392623,#ffffff26)}
    .preview-head{display:flex;align-items:flex-start;gap:12px;margin-block:1.25em}
    .preview-head h2{margin:0;flex:1;min-width:0}
    .preview-more button{display:flex;align-items:center;justify-content:center;border:0;
      border-radius:12px;min-width:35px;min-height:35px;color:inherit;background:transparent;cursor:pointer}
    .preview-more button:hover,.preview-more button:focus-visible,.preview-more:has(:popover-open)>button{
      background:var(--ce-well)}
    .preview-more [role=menu]{margin:0;padding:7px;border:1px solid var(--ce-line);border-radius:17px;
      background:light-dark(#faf8f4,#302f2f);color:inherit;box-shadow:0 6px 18px #0002}
    .preview-more .menu-option{gap:10px;justify-content:start;padding:8px 11px;width:100%;
      font:500 14px/1.4 system-ui}
    .preview-more .menu-option small{color:var(--ce-muted);margin-left:auto}
    .summary{margin:0 0 20px;padding:12px 16px;border:1px solid #987bc42b;background:#987bc414;border-radius:16px;font-size:14px}
    .summary summary{font-weight:600;color:${dark ? "#c9b5f3" : "#705499"};cursor:pointer}
    .summary p{white-space:pre-wrap;margin:6px 0 0}
  `
  doc.head.append(style)
  doc.body.append(title, meta)
  if (summary) {
    meta.style.cssText += ";border-bottom:1px solid #8884;padding-bottom:16px;margin-bottom:18px"
    const card = doc.createElement("details")
    card.className = "summary"
    card.open = true
    const label = doc.createElement("summary")
    label.textContent = en ? "AI summary" : "AI 摘要"
    const content = doc.createElement("p")
    content.dir = "auto"
    content.textContent = summary
    card.append(label, content)
    doc.body.append(card)
  }
  text.className = rich ? "reader-body reader-formatted" : "reader-body reader-prose"
  if (!rich) text.style.whiteSpace = "pre-wrap"
  text.append(doc.importNode(rich || plainBody(m.body || m.preview), true))
  bindReaderLinks(text)
  if (rich?.querySelector("img[data-reader-image]")) {
    const head = doc.createElement("header")
    const more = doc.createElement("div")
    head.className = "preview-head"
    more.className = "preview-more"
    title.replaceWith(head)
    head.append(title, more)
    const root = createRoot(more)
    root.render(<PreviewImageMenu rich={rich} query={query} body={text} en={en} />)
    view.addEventListener("pagehide", () => root.unmount(), { once: true })
  }
  doc.body.append(text)
  return true
}

function ReaderPreview({ text, error, retry }: NonNullable<Props["preview"]> & { text: string }) {
  const { t } = useLocale()
  return (
    <div className="reader-preview" aria-busy={!error}>
      {text && (
        <p className="reader-preview-text" dir="auto">
          {text}
        </p>
      )}
      {error ? (
        <div className="reader-preview-error">
          <p role="alert">{error}</p>
          <Button size="sm" onClick={retry}>
            <RefreshCw size={14} />
            {t("重试", "Retry")}
          </Button>
        </div>
      ) : (
        <div className="reader-preview-loading" role="status">
          <Skeleton />
          <Skeleton />
          <Skeleton />
          <span>{t("正在加载正文…", "Loading message…")}</span>
        </div>
      )}
    </div>
  )
}

export function Reader({
  m,
  onSummary,
  preview,
  files,
  onAction,
  reloadLayout,
  menuBusy,
  move,
  folder,
  session,
  navigation,
  back,
  compose,
  reply,
}: Props) {
  const { en, t } = useLocale()
  const { email, local } = session.account
  const [working, setBusy] = useState(false)
  const [error, setError] = useState("")
  const translating = useStreamPreview(setError)
  const busy = working || translating.busy || menuBusy || !!preview
  const schedule = useMessageEvent(session, folder, preview ? undefined : m, busy)
  const [info, setInfo] = useState(false)
  const detailsId = useId()
  const [plain, setPlain] = useState(false)
  const [dialog, setDialog] = useState<"use" | "translate" | "ai">()
  const [summaryVersion, setSummaryVersion] = useState(0)
  const summary = m.aiSummary ?? undefined
  const [citation, setCitation] = useState<SummaryLink & { trigger: HTMLButtonElement }>()
  const [translation, setTranslation] = useState<{ language: string; text: string }>()
  const [chosenLanguage, setTarget] = useState<string>()
  const target = chosenLanguage ?? (/[\u3400-\u9fff]/.test(m.body) ? "en" : "zh")
  const [copied, setCopied] = useState(false)
  const query = { email, folder, id: m.id }
  const subject = m.subject || t("无主题", "No subject")
  const isDraft = folder === "drafts"
  const toSelf = m.from.toLowerCase() === email.toLowerCase()
  const outgoing = folder === "sent" || isDraft || toSelf
  const savedSender = hasContact(session.state, m.from)
  const senderAction = savedSender ? t("查看联系人", "View contact") : t("添加到通讯录", "Add to contacts")
  const model = session.state.model.name
  const demo = local && !model && target === "en" ? demoEnglish[m.id] : undefined
  const body = m.body || m.preview
  const { dark, reflow } = session.state.prefs
  const source = preview ? undefined : m.richBody
  const formatted = useMemo(() => formattedBody(source, dark, reflow), [source, dark, reflow])
  const rich = plain ? null : formatted
  const { article, imageItems } = useReaderImages(query, rich, en)
  const moves = destinations(folder)
  const name = m.fromName || m.from
  const date = new Date(m.date).toLocaleString(en ? "en" : "zh-CN", {
    dateStyle: "medium",
    timeStyle: "short",
  })
  const canTranslate = !!(demo || model)
  async function run(fn: () => Promise<void>) {
    if (busy) return
    setBusy(true)
    setError("")
    try {
      await fn()
    } catch (e) {
      setError(getError(e))
    } finally {
      setBusy(false)
    }
  }
  function act(action: MailAction) {
    void run(() => onAction(action))
  }
  function translate() {
    if (busy) return
    function display(text: string) {
      setTranslation({ language: target, text })
      setDialog(undefined)
    }
    if (demo) return display(demo)
    void translating.run(
      (show, signal) => readerTask(m.body, "translateText", target, en, show, signal),
      (answer) => display(answer.body),
    )
  }
  function dismiss() {
    if (busy && !translating.busy) return
    translating.cancel()
    setDialog(undefined)
    setError("")
  }
  function showReader() {
    void run(async () => {
      if (session.state.desktop) await call("mail.reader", { query, english: en, plain, reflow })
      else if (!previewWindow(m, { dark, en, rich, query, summary: summary?.text }))
        throw new Error(t("请允许打开阅读窗口", "Allow pop-ups to open the reader."))
    })
  }
  function draftReply() {
    if (model && body.trim()) {
      reply("", messageLetter(m, email, "reply", en), body.trim())
      return
    }
    const address = outgoing ? m.to : m.from
    reply(
      en
        ? "Write to " + address + " with subject Re: " + m.subject + ", "
        : "给 " + address + " 写封邮件，主题是「回复：" + m.subject + "」，",
    )
  }
  function newLetter(forward: boolean, suggestion = "") {
    compose(messageLetter(m, email, forward ? "forward" : "reply", en, suggestion))
  }
  function show(type: "use" | "translate" | "ai") {
    setError("")
    setDialog(type)
    setCopied(false)
  }
  function showSource(link: SummaryLink, trigger: HTMLButtonElement) {
    setDialog(undefined)
    setError("")
    setCitation({ ...link, trigger })
  }
  function backToSummary() {
    setCitation(undefined)
    setError("")
    setSummaryVersion((version) => version + 1)
  }
  function configure() {
    setDialog(undefined)
    session.settings("model")
  }
  function tool(label: string, Icon: typeof Reply, fn: () => void, active?: boolean, disabled = false) {
    return (
      <IconButton
        size="sm"
        variant="ghost"
        aria-pressed={active}
        title={label}
        aria-label={label}
        disabled={busy || disabled}
        onClick={fn}
      >
        <Icon size={18} />
      </IconButton>
    )
  }
  return (
    <>
      <div className="reader-top">
        <Button
          variant="ghost"
          className="reader-back"
          aria-label={t("返回列表", "Back to list")}
          disabled={working || menuBusy}
          onClick={back}
        >
          <ArrowLeft size={17} />
          <span>{t("返回列表", "Back to list")}</span>
        </Button>
        {navigation && (
          <div className="reader-navigation" inert={working || menuBusy}>
            {navigation}
          </div>
        )}
        <div className="reader-actions" role="toolbar" aria-label={t("邮件操作", "Message actions")}>
          <Button
            size="sm"
            className="reader-ai-button"
            aria-label={t("AI 助手", "AI assistant")}
            title={t("AI 助手", "AI assistant")}
            aria-haspopup="dialog"
            disabled={busy}
            onClick={() => show("ai")}
          >
            <Sparkles size={16} />
            <span>{t("AI 助手", "AI assistant")}</span>
          </Button>
          {!isDraft && tool(t("回复", "Reply"), Reply, () => newLetter(false))}
          {!isDraft && tool(t("转发", "Forward"), Forward, () => newLetter(true), undefined, !!files)}
          {schedule.action}
          {tool(
            m.unread ? t("标为已读", "Mark as read") : t("标为未读", "Mark as unread"),
            m.unread ? MailOpen : Mail,
            () => act(m.unread ? "read" : "unread"),
          )}
          {tool(t("独立窗口", "Open in new window"), ExternalLink, showReader)}
          {tool(t("翻译邮件", "Translate message"), Languages, () => show("translate"), !!translation)}
          <ReaderMenu disabled={busy}>
            {(close) => {
              const item = (Icon: typeof Reply, label: string, fn: () => void, danger = false) => (
                <MenuItem
                  icon={Icon}
                  label={label}
                  danger={danger}
                  choose={() => {
                    close()
                    fn()
                  }}
                />
              )
              return (
                <>
                  {moves.move && item(FolderInput, t("移动到文件夹…", "Move to folder…"), move)}
                  {moves.promotions &&
                    item(
                      Megaphone,
                      t(session.account.gmailCategories ? "归入推广" : "归入广告邮件", "Move to Promotions"),
                      () => act("promotions"),
                    )}
                  {moves.subscriptions &&
                    item(Rss, t("归入订阅", "Move to Subscriptions"), () => act("subscriptions"))}
                  {moves.inbox && item(Undo2, t("移回收件箱", "Move to Inbox"), () => act("inbox"))}
                  {item(Sparkles, t("用这封邮件…", "Use this message…"), () => show("use"))}
                  <hr />
                  {item(Languages, t("翻译邮件", "Translate message"), () => show("translate"))}
                  {imageItems?.(close)}
                  {reloadLayout &&
                    item(
                      RefreshCw,
                      t("重新加载原信排版、链接和图片", "Reload original formatting, links and images"),
                      () => {
                        void run(async () => {
                          await reloadLayout()
                          setPlain(false)
                        })
                      },
                    )}
                  {moves.junk && item(ShieldAlert, t("移入垃圾邮件", "Move to Spam"), () => act("junk"))}
                  {moves.trash && item(Trash2, t("移入已删除", "Move to Trash"), () => act("trash"), true)}
                </>
              )
            }}
          </ReaderMenu>
        </div>
      </div>
      {error && !dialog && <p role="alert">{error}</p>}
      {citation && !citation.source && (
        <div className="summary-return">
          <Button variant="ghost" size="sm" onClick={backToSummary}>
            <ArrowLeft size={14} />
            {t("返回摘要", "Back to summary")}
          </Button>
          <bdi>{citation.phrase}</bdi>
        </div>
      )}
      <section className="reader-scroll" aria-label={subject} tabIndex={0}>
        <Surface className="reading">
          <div className="reading-head">
            <h2 dir="auto">{subject}</h2>
            {isDraft ? (
              <Button
                size="sm"
                disabled={busy || !!files}
                onClick={() => compose(messageLetter(m, email, "edit", en))}
              >
                <PenLine size={15} />
                {t("编辑草稿", "Edit draft")}
              </Button>
            ) : (
              tool(
                m.starred ? t("取消星标", "Remove star") : t("添加星标", "Add star"),
                Star,
                () => act(m.starred ? "unstar" : "star"),
                m.starred,
              )
            )}
          </div>
          <div className="byline">
            <Avatar size={40} alt="" fallback={name.slice(0, 1).toUpperCase()} />
            <div className="reader-sender">
              <div>
                <b dir="auto">{name}</b>
                {name !== m.from && <bdi dir="ltr">{m.from}</bdi>}
                {!outgoing && m.from.includes("@") && (
                  <button
                    type="button"
                    className="sender-contact"
                    aria-label={senderAction}
                    title={senderAction}
                    aria-haspopup={savedSender ? undefined : "dialog"}
                    disabled={busy}
                    onClick={() => session.openContacts({ name: m.fromName, email: m.from })}
                  >
                    {savedSender ? <ContactRound size={15} /> : <UserRoundPlus size={15} />}
                  </button>
                )}
              </div>
              <button
                aria-controls={detailsId}
                aria-expanded={info}
                title={
                  info ? t("收起邮件详情", "Hide message details") : t("展开邮件详情", "Show message details")
                }
                onClick={() => setInfo(!info)}
              >
                <span>
                  {t("发给 ", "To ")}
                  <bdi dir="ltr">{m.to || "—"}</bdi>
                </span>
                <ChevronDown size={13} />
              </button>
            </div>
            <div className="reader-meta">
              <time dateTime={m.date}>{date}</time>
              {formatted && body && (
                <button
                  onClick={() => {
                    setCitation(undefined)
                    setPlain(!plain)
                  }}
                >
                  {plain ? t("查看排版", "Show formatted") : t("查看纯文本", "Show plain text")}
                </button>
              )}
            </div>
          </div>
          <dl id={detailsId} className="reader-details" hidden={!info}>
            <dt>{t("发件人", "From")}</dt>
            <dd dir="ltr">{m.from}</dd>
            <dt>{t("收件人", "To")}</dt>
            <dd dir="ltr">{m.to || "—"}</dd>
            <dt>{t("时间", "Date")}</dt>
            <dd>
              {new Date(m.date).toLocaleString(en ? "en" : "zh-CN", { dateStyle: "full", timeStyle: "long" })}
            </dd>
          </dl>
          {(m.cc || (m.bcc && outgoing)) && (
            <dl className="reader-copies">
              {m.cc && (
                <>
                  <dt>{t("抄送", "Cc")}</dt>
                  <dd>{m.cc}</dd>
                </>
              )}
              {m.bcc && outgoing && (
                <>
                  <dt>{t("密送", "Bcc")}</dt>
                  <dd>{m.bcc}</dd>
                </>
              )}
            </dl>
          )}
          {schedule.banner}
          <hr />
          {summary && (
            <ReaderSummary
              key={summaryVersion}
              summary={summary}
              reveal={summaryVersion > 0}
              onSource={showSource}
              disabled={busy}
            />
          )}
          {!preview && translation && (
            <div className="translated">
              <div>
                <Languages size={16} />
                {translation.language === "en" ? "English" : "简体中文"}
                <div className="spacer" />
                <IconButton
                  aria-label={t("关闭译文", "Hide translation")}
                  variant="ghost"
                  size="sm"
                  onClick={() => setTranslation(undefined)}
                >
                  <X size={15} />
                </IconButton>
              </div>
              <p className="message-body">{translation.text}</p>
            </div>
          )}
          {preview ? (
            <ReaderPreview {...preview} text={m.preview} />
          ) : (
            <ReaderBody
              rich={rich}
              article={article}
              text={body}
              desktop={session.state.desktop}
              onError={setError}
              highlight={citation?.source ? undefined : citation}
              onPlain={setPlain}
            />
          )}
          {!preview && m.warning && <p role="alert">{feedback(m.warning, en)}</p>}
          {files && (
            <div className="reader-files">
              {files.error ? (
                <div className="reader-preview-error">
                  <p role="alert">{files.error}</p>
                  <Button size="sm" onClick={files.retry}>
                    <RefreshCw size={14} />
                    {t("重新加载附件", "Retry attachments")}
                  </Button>
                </div>
              ) : (
                <h3 role="status">{t("正在加载附件…", "Loading attachments…")}</h3>
              )}
            </div>
          )}
          {!preview && !!m.attachments?.length && <ReaderAttachments files={m.attachments} />}
          {!preview && !isDraft && (
            <Button
              size="sm"
              className="ai-reply"
              disabled={busy}
              onClick={model && !outgoing ? () => show("ai") : draftReply}
            >
              <Sparkles size={15} />
              {outgoing ? t("再写一封", "Write again") : t("起草回复", "Draft reply")}
            </Button>
          )}
        </Surface>
      </section>
      {citation?.source && (
        <SourceMail
          source={citation.source}
          quote={citation.quote}
          session={session}
          close={() => {
            // A citation in the assistant preview has already lost its trigger.
            if (!citation.trigger.isConnected) return backToSummary()
            setCitation(undefined)
            requestAnimationFrame(() => citation.trigger.focus({ preventScroll: true }))
          }}
        />
      )}
      {schedule.editor}
      {dialog === "ai" && (
        <ReaderAI
          subject={subject}
          message={m}
          model={model}
          query={query}
          onSource={showSource}
          onSummary={(result) => {
            onSummary(result)
            setDialog(undefined)
            backToSummary()
          }}
          configure={configure}
          close={() => setDialog(undefined)}
          composeReply={
            isDraft
              ? undefined
              : (text) => {
                  setDialog(undefined)
                  newLetter(false, text)
                }
          }
        />
      )}
      {dialog && dialog !== "ai" && (
        <Dialog
          open
          title={
            dialog === "use" ? t("用这封邮件…", "Use this message…") : t("翻译邮件", "Translate message")
          }
          closeLabel={t("关闭", "Close")}
          onOpenChange={(v) => {
            if (!v) dismiss()
          }}
        >
          <div className="form-stack">
            <b className="source-subject">{subject}</b>
            {dialog === "use" ? (
              <>
                <Button onClick={draftReply}>
                  <Sparkles size={16} />
                  {t("在对话中起草回复", "Draft a reply in chat")}
                </Button>
                <Button
                  onClick={() =>
                    compose({ from: email, to: "", subject: m.subject, body, markdown: m.markdown })
                  }
                >
                  <PenLine size={16} />
                  {t("作为新邮件模板", "Use as a template")}
                </Button>
                <Button
                  onClick={() =>
                    void run(async () => {
                      await navigator.clipboard.writeText(body)
                      setCopied(true)
                    })
                  }
                >
                  {copied ? <Check size={16} /> : <Copy size={16} />}
                  {copied ? t("已复制", "Copied") : t("复制正文", "Copy body")}
                </Button>
              </>
            ) : (
              <>
                <SegmentedControl
                  aria-label={t("目标语言", "Translate to")}
                  value={target}
                  items={[
                    { value: "en", label: "English", disabled: busy },
                    { value: "zh", label: "简体中文", disabled: busy },
                  ]}
                  onValueChange={setTarget}
                />
                {translating.preview && (
                  <StreamPreview text={translating.preview} label={t("译文预览", "Translation preview")} />
                )}
                <p>
                  {demo
                    ? t("本机示例附有英文译文。", "This demo includes an offline translation.")
                    : canTranslate
                      ? t(
                          "仅将正文提交给已配置的写作模型，保留原文。",
                          "Only the body goes to your writing model. The original stays unchanged.",
                        )
                      : t(
                          "请先设置写作模型，再翻译这封邮件。",
                          "Set up your writing model to translate this message.",
                        )}
                </p>
                <div className="actions">
                  <Button onClick={dismiss}>{t("取消", "Cancel")}</Button>
                  {canTranslate ? (
                    <Button variant="primary" loading={busy} disabled={busy} onClick={translate}>
                      <Languages size={16} />
                      {t("翻译", "Translate")}
                    </Button>
                  ) : (
                    <Button variant="primary" onClick={configure}>
                      {t("设置写作模型", "Set up model")}
                      <ArrowRight size={15} />
                    </Button>
                  )}
                </div>
              </>
            )}
            {error && <p role="alert">{error}</p>}
          </div>
        </Dialog>
      )}
    </>
  )
}
