import { useId, useMemo, useState, type ReactNode } from "react"
import { Avatar, Button, Dialog, IconButton, Popover, SegmentedControl, Surface } from "@openvibekit/ceraui"
import {
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronDown,
  Copy,
  Ellipsis,
  ExternalLink,
  Forward,
  Languages,
  Mail,
  MailOpen,
  Megaphone,
  PenLine,
  Reply,
  Rss,
  ShieldAlert,
  Sparkles,
  Star,
  Trash2,
  Undo2,
  X,
} from "lucide-react"
import { call, getError, type Letter, type Message, type Session } from "./api"
import { useLocale } from "./locale"
import { feedback } from "./feedback"
import type { Folder } from "./MailPane"
import { ReaderAI, readerText } from "./ReaderAI"
import { formattedBody, plainBody, ReaderBody } from "./ReaderBody"
import { ReaderAttachments } from "./ReaderAttachments"
import "./reader.css"

type Action =
  "read" | "unread" | "star" | "unstar" | "promotions" | "subscriptions" | "inbox" | "trash" | "junk"
type Props = {
  m: Message
  waitForRead: () => Promise<void> | undefined
  folder: Folder
  session: Session
  navigation?: ReactNode
  back: () => void
  compose: (d: Letter) => void
  reply: (value: string, initial?: Letter, original?: string) => void
  update: (message: Message | undefined, notice?: string) => void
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

function previewWindow(m: Message, dark: boolean, rich: DocumentFragment | null) {
  const view = window.open("", "_blank", "popup,width=820,height=760")
  if (!view) return false
  view.opener = null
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
    img,table{max-width:100%;height:auto}
    .reader-table{overflow-x:auto;overflow-wrap:break-word}
    a{color:inherit;text-underline-offset:3px}
    table{border-collapse:collapse}
    th,td{border:1px solid #8885;padding:5px 10px}
    blockquote{margin:1em 0;border-left:3px solid #8885;padding-left:1em}
    pre{white-space:pre-wrap}
  `
  doc.head.append(style)
  if (!rich) text.style.whiteSpace = "pre-wrap"
  text.append(doc.importNode(rich || plainBody(m.body || m.preview), true))
  doc.body.append(title, meta, text)
  return true
}

export function Reader({ m, waitForRead, folder, session, navigation, back, compose, reply, update }: Props) {
  const { en, t } = useLocale()
  const { email, local } = session.account
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [info, setInfo] = useState(false)
  const detailsId = useId()
  const [plain, setPlain] = useState(false)
  const [dialog, setDialog] = useState<"use" | "translate" | "ai">()
  const [translation, setTranslation] = useState<{ language: string; text: string }>()
  const [target, setTarget] = useState(/[\u3400-\u9fff]/.test(m.body) ? "en" : "zh")
  const [copied, setCopied] = useState(false)
  const query = { email, folder, id: m.id }
  const subject = m.subject || t("无主题", "No subject")
  const isDraft = folder === "drafts"
  const toSelf = m.from.toLowerCase() === email.toLowerCase()
  const outgoing = folder === "sent" || isDraft || toSelf
  const model = session.state.model.name
  const demo = local && !model && target === "en" ? demoEnglish[m.id] : undefined
  const body = m.body || m.preview
  const dark = session.state.prefs.dark
  const formatted = useMemo(() => formattedBody(m.richBody, dark), [m.richBody, dark])
  const rich = plain ? null : formatted
  const category = folder === "inbox" || folder === "subscriptions" || folder === "promotions"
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
  function act(action: Action) {
    void run(async () => {
      if (action === "unread") await waitForRead()
      await call("mail.action", { ...query, action })
      if (action === "read" || action === "unread") update({ ...m, unread: action === "unread" })
      else if (action === "star" || action === "unstar") {
        if (folder === "starred" && action === "unstar") update(undefined, t("已取消星标", "Star removed"))
        else update({ ...m, starred: action === "star" })
      } else {
        const moved = {
          promotions: t("已归入广告邮件", "Moved to Promotions"),
          subscriptions: t("已归入订阅", "Moved to Subscriptions"),
          inbox: t("已移回收件箱", "Moved back to Inbox"),
          trash: t("已移入已删除", "Moved to Trash"),
          junk: t("已移入垃圾邮件", "Moved to Spam"),
        }
        update(undefined, moved[action])
      }
      await session.refresh()
    })
  }
  function translate() {
    void run(async () => {
      const text = demo ?? (await readerText(m.body, "translateText", target, en))
      setTranslation({ language: target, text })
      setDialog(undefined)
    })
  }
  function showReader() {
    void run(async () => {
      if (session.state.desktop) await call("mail.reader", { query, english: en })
      else if (!previewWindow(m, dark, rich))
        throw new Error(t("请允许打开阅读窗口", "Allow pop-ups to open the reader."))
    })
  }
  function draftReply() {
    if (model && body.trim()) {
      reply("", letter(false), body.trim())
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
    compose(letter(forward, suggestion))
  }
  function letter(forward: boolean, suggestion = ""): Letter {
    const caption = forward ? t("转发邮件", "Forwarded message") : t("原邮件", "Original message")
    const heading = forward ? "Fwd: " : "Re: "
    const original = [caption, m.from + " · " + date, subject, "", body]
      .join("\n")
      .split("\n")
      .map((line) => "> " + line)
      .join("\n")
    return {
      from: email,
      to: forward ? "" : outgoing ? m.to : m.from,
      subject: (forward ? /^(fwd?|转发)[:：]/i : /^(re|回复)[:：]/i).test(subject)
        ? subject
        : heading + subject,
      body: suggestion + "\n\n" + original,
      attachments: forward ? m.attachments : undefined,
    }
  }
  function show(type: "use" | "translate" | "ai") {
    setError("")
    setDialog(type)
    setCopied(false)
  }
  function configure() {
    setDialog(undefined)
    session.settings("model")
  }
  function tool(label: string, Icon: typeof Reply, fn: () => void, active?: boolean) {
    return (
      <IconButton
        size="sm"
        variant="ghost"
        aria-pressed={active}
        title={label}
        aria-label={label}
        disabled={busy}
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
          disabled={busy}
          onClick={back}
        >
          <ArrowLeft size={17} />
          <span>{t("返回列表", "Back to list")}</span>
        </Button>
        {navigation && (
          <div className="reader-navigation" inert={busy}>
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
          {!isDraft && tool(t("转发", "Forward"), Forward, () => newLetter(true))}
          {tool(
            m.unread ? t("标为已读", "Mark as read") : t("标为未读", "Mark as unread"),
            m.unread ? MailOpen : Mail,
            () => act(m.unread ? "read" : "unread"),
          )}
          {tool(t("独立窗口", "Open in new window"), ExternalLink, showReader)}
          {tool(t("翻译邮件", "Translate message"), Languages, () => show("translate"), !!translation)}
          <Popover
            role="menu"
            align="end"
            className="reader-menu"
            aria-label={t("邮件菜单", "Message menu")}
            triggerProps={{
              variant: "ghost",
              size: "sm",
              disabled: busy,
              "aria-label": t("更多操作", "More actions"),
              title: t("更多操作", "More actions"),
            }}
            trigger={<Ellipsis size={19} />}
          >
            {(close) => {
              const item = (Icon: typeof Reply, label: string, fn: () => void) => (
                <button
                  className="menu-option"
                  role="menuitem"
                  onClick={() => {
                    close()
                    fn()
                  }}
                >
                  <Icon size={17} />
                  {label}
                </button>
              )
              return (
                <>
                  {category &&
                    folder !== "promotions" &&
                    item(Megaphone, t("归入广告邮件", "Move to Promotions"), () => act("promotions"))}
                  {category &&
                    folder !== "subscriptions" &&
                    item(Rss, t("归入订阅", "Move to Subscriptions"), () => act("subscriptions"))}
                  {["junk", "trash", "subscriptions", "promotions"].includes(folder) &&
                    item(Undo2, t("移回收件箱", "Move to Inbox"), () => act("inbox"))}
                  {item(Sparkles, t("用这封邮件…", "Use this message…"), () => show("use"))}
                  <hr />
                  {item(Languages, t("翻译邮件", "Translate message"), () => show("translate"))}
                  {(category || folder === "starred") &&
                    item(ShieldAlert, t("移入垃圾邮件", "Move to Spam"), () => act("junk"))}
                  {folder !== "trash" && item(Trash2, t("移入已删除", "Move to Trash"), () => act("trash"))}
                </>
              )
            }}
          </Popover>
        </div>
      </div>
      {error && !dialog && <p role="alert">{error}</p>}
      <section className="reader-scroll" aria-label={subject} tabIndex={0}>
        <Surface className="reading">
          <div className="reading-head">
            <h2 dir="auto">{subject}</h2>
            {isDraft ? (
              <Button
                size="sm"
                onClick={() =>
                  compose({
                    from: email,
                    id: m.id,
                    to: m.to,
                    cc: m.cc,
                    bcc: m.bcc,
                    subject: m.subject,
                    body: m.body,
                    markdown: m.markdown,
                    attachments: m.attachments,
                  })
                }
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
                <button onClick={() => setPlain(!plain)}>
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
          <hr />
          {translation && (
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
          <ReaderBody rich={rich} text={body} />
          {m.warning && <p role="alert">{feedback(m.warning, en)}</p>}
          {!!m.attachments?.length && <ReaderAttachments files={m.attachments} />}
          {!isDraft && (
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
      {dialog === "ai" && (
        <ReaderAI
          subject={subject}
          body={m.body}
          model={model}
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
            if (!v && !busy) {
              setDialog(undefined)
              setError("")
            }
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
                  <Button
                    disabled={busy}
                    onClick={() => {
                      setDialog(undefined)
                      setError("")
                    }}
                  >
                    {t("取消", "Cancel")}
                  </Button>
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
