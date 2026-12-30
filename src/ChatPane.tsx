import { useLayoutEffect, useRef, useState } from "react"
import { Button, IconButton, Popover, Surface, Input } from "@openvibekit/ceraui"
import {
  ArrowUp,
  AtSign,
  BookUser,
  CalendarDays,
  Check,
  ChevronRight,
  FilePenLine,
  Handshake,
  Heart,
  History,
  ListChecks,
  Mail,
  PenLine,
  Plus,
  Send,
  ShieldCheck,
  Sparkles,
  WandSparkles,
} from "lucide-react"
import { call, getError, type Chat, type Draft, type Session } from "./api"
import { CopyButton, Sender } from "./shared"
import { useLocale } from "./locale"
import { feedback } from "./feedback"
import { filterContacts } from "./contacts"
import { useContactMentions } from "./ContactMentions"
import { ReplyCard, type ReplyThread } from "./ReplyChat"

const suggestions = [
  {
    label: "会议邀请",
    labelEn: "Meeting invite",
    icon: CalendarDays,
    color: "blue",
    text: "给陈思远写一封会议邀请，主题是产品评审会，邀请他周五下午三点在线讨论新版方案。",
    textEn:
      "Write to siyuan@example.com to invite them to a meeting next Friday afternoon about the new design.",
  },
  {
    label: "项目跟进",
    labelEn: "Follow-up",
    icon: ListChecks,
    color: "green",
    text: "给林夏写一封邮件，主题是项目进度跟进，问她本周能否完成设计稿。",
    textEn: "Email xia@example.com to ask about project progress and next steps.",
  },
  {
    label: "商务合作",
    labelEn: "Partnership",
    icon: Handshake,
    color: "purple",
    text: "给陈思远写一封邮件，主题是商务合作，邀请他下周讨论联合推广计划。",
    textEn: "Write to zhou@example.com to discuss a possible partnership.",
  },
  {
    label: "感谢邮件",
    labelEn: "Thank you",
    icon: Heart,
    color: "rose",
    text: "给林夏写一封感谢邮件，感谢她帮忙筹备这次发布会。",
    textEn: "Thank ran@example.com for the helpful feedback.",
  },
]

const sampleRecipient = /陈思远|林夏|(?:siyuan|xia|zhou|ran)@example\.com/

function Recipient({
  session,
  insert,
  disabled,
}: {
  session: Session
  insert: (s: string) => void
  disabled: boolean
}) {
  const [address, setAddress] = useState("")
  const { t } = useLocale()
  const add = t("添加收件人", "Add recipient")
  const [name, setName] = useState("")
  const [error, setError] = useState("")
  async function saveContact(name: string, email: string) {
    setError("")
    try {
      await call("contact.update", { owner: session.account.email, name, email, remove: false })
      await session.refresh()
      return true
    } catch (e) {
      setError(getError(e))
      return false
    }
  }
  return (
    <Popover
      align="start"
      aria-label={add}
      className="account-menu recipients"
      triggerProps={{
        className: "add-contact",
        size: "sm",
        "aria-label": add,
        title: add,
        disabled,
      }}
      trigger={<Plus size={20} />}
    >
      {(close) => (
        <>
          <div className="recipient-title">
            <h4>{add}</h4>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => {
                close()
                session.openContacts()
              }}
            >
              <BookUser size={15} />
              {t("管理联系人", "Manage contacts")}
            </Button>
          </div>
          <form
            onSubmit={async (e) => {
              e.preventDefault()
              if (name.trim() && !(await saveContact(name, address))) return
              insert(address)
              setAddress("")
              setName("")
              setError("")
              close()
            }}
          >
            <div className="recipient-fields">
              <Input
                type="email"
                aria-label={t("收件人邮箱", "Recipient email")}
                required
                value={address}
                placeholder={t("收件人邮箱", "Recipient email")}
                onValueChange={setAddress}
                leading={<AtSign size={15} />}
              />
              <Input
                aria-label={t("联系人姓名", "Contact name")}
                maxLength={32}
                value={name}
                placeholder={t("填写姓名可保存到通讯录", "Add a name to save")}
                onValueChange={setName}
              />
            </div>
            <IconButton
              aria-label={t("使用该地址", "Use address")}
              title={t("使用该地址", "Use address")}
              size="sm"
              type="submit"
            >
              <ChevronRight size={16} />
            </IconButton>
          </form>
          {error && <p role="alert">{error}</p>}
          {filterContacts(session.state.contacts ?? [], address || name)
            .filter((p) => !p.example || session.account.local)
            .map((p) => (
              <div className="contact-row" key={p.email}>
                <button
                  type="button"
                  className="menu-option"
                  onClick={() => {
                    insert(p.email)
                    close()
                  }}
                >
                  <span>{p.name}</span>
                  <small>{p.email}</small>
                </button>
              </div>
            ))}
        </>
      )}
    </Popover>
  )
}

function Letter({
  chat,
  openDrafts,
  compose,
  pending,
}: {
  chat: Chat
  openDrafts: () => void
  compose: (chat: Chat, reviewSend: boolean) => void
  pending: boolean
}) {
  const d = chat.draft!
  const { t, en } = useLocale()
  return (
    <Surface className="letter">
      <div className="letter-head">
        <span>
          <FilePenLine size={17} />
          {t("邮件草稿", "Draft")}
        </span>
        <button onClick={openDrafts} disabled={pending} className="saved">
          <Check size={14} />
          {t("已保存至草稿箱", "Saved to Drafts")}
          <ChevronRight size={14} />
        </button>
      </div>
      <div className="stationery">
        <dl>
          <dt>{t("发件人", "From")}</dt>
          <dd>{d.from}</dd>
          <dt>{t("收件人", "To")}</dt>
          <dd>{d.to}</dd>
          <dt>{t("主题", "Subject")}</dt>
          <dd>
            <b>{d.subject}</b>
          </dd>
        </dl>
        <hr />
        <p className="message-body">{d.body}</p>
      </div>
      {chat.warning && <p role="alert">{feedback(chat.warning, en)}</p>}
      <div className="letter-buttons">
        <CopyButton draft={d} />
        <Button size="sm" disabled={pending} onClick={() => compose(chat, false)}>
          <PenLine size={15} />
          {t("编辑草稿", "Edit draft")}
        </Button>
        <Button size="sm" variant="primary" disabled={pending} onClick={() => compose(chat, true)}>
          <Send size={15} />
          {t("检查并发送", "Review & send")}
        </Button>
      </div>
    </Surface>
  )
}

export type ChatPaneProps = {
  reply?: { thread: ReplyThread; edit: () => void; review: () => void; decline: () => void }
  session: Session
  chat: Chat | null
  text: string
  setText: (s: string) => void
  submit: (value: string) => void
  preview: string
  pending: string
  drafts: () => void
  compose: (chat: Chat, reviewSend: boolean) => void
}
export function ChatPane({
  reply,
  session,
  chat,
  text,
  setText,
  submit,
  pending,
  preview,
  drafts,
  compose,
}: ChatPaneProps) {
  const { t, en } = useLocale()
  const area = useRef<HTMLTextAreaElement>(null)
  const history = useRef<HTMLDivElement>(null)
  const wasPending = useRef(false)
  const welcome = !reply && !chat && !pending
  const local = session.account.local
  const draftText = chat?.draft?.body.slice(0, 600) ?? ""
  const translate =
    (draftText.match(/\p{Script=Han}/gu)?.length ?? 0) > draftText.length / 4
      ? t("翻译成英文", "Translate to English")
      : t("翻译成中文", "Translate to Chinese")
  const recipientHint = t("收件人邮箱", "[recipient email]")
  const preset = suggestions.some((item) => text === item.text || text === item.textEn)
  // Remove the example target if the user switches to a real mailbox after
  // choosing a preset, without rewriting manually entered addresses.
  useLayoutEffect(() => {
    if (!local && preset) setText(text.replace(sampleRecipient, recipientHint))
  }, [local, preset, text, setText, recipientHint])
  const active = !!pending
  useLayoutEffect(() => {
    if (wasPending.current && !active && !document.querySelector("dialog[open]")) {
      area.current?.focus({ preventScroll: true })
    }
    wasPending.current = active
  }, [active])
  const fill = (value: string, selection?: string) => {
    setText(value)
    requestAnimationFrame(() => {
      const el = area.current
      if (!el) return
      el.focus()
      const start = selection ? value.indexOf(selection) : -1
      el.setSelectionRange(
        start < 0 ? value.length : start,
        start < 0 ? value.length : start + selection!.length,
      )
    })
  }
  useLayoutEffect(() => {
    const box = history.current
    if (!box) return
    const letter = !pending && box.querySelector(".letter")
    if (letter && letter.clientHeight > box.clientHeight - 24) {
      box.scrollTop += letter.getBoundingClientRect().top - box.getBoundingClientRect().top - 15
    } else box.scrollTop = box.scrollHeight
  }, [chat, reply?.thread, pending])
  useLayoutEffect(() => {
    const box = history.current
    if (preview && box && box.scrollHeight - box.clientHeight - box.scrollTop < 120)
      box.scrollTop = box.scrollHeight
  }, [preview])
  useLayoutEffect(() => {
    const el = area.current
    if (!el) return
    function size() {
      if (!el) return
      el.style.height = "0"
      el.style.height = el.scrollHeight + "px"
    }
    size()
    window.addEventListener("resize", size)
    return () => window.removeEventListener("resize", size)
  }, [text, welcome])
  const mentions = useContactMentions(
    area,
    session,
    reply?.thread.from ?? session.account.email,
    text,
    setText,
  )
  function send(value: string) {
    if (active) return
    if (!value.trim()) {
      area.current?.focus()
      return
    }
    submit(value.trim())
  }
  function suggest(value: string) {
    if (local) fill(value)
    else fill(value.replace(sampleRecipient, recipientHint), recipientHint)
  }
  function insertRecipient(addr: string) {
    const marker = /收件人邮箱|\[recipient email\]/
    if (preset || marker.test(text)) {
      fill(text.replace(preset ? sampleRecipient : marker, () => addr))
    } else if (chat) {
      fill(t("收件人改成 ", "Change the recipient to ") + addr + (text ? t("，", ", ") + text : ""))
    } else {
      fill(t("给 ", "Write to ") + addr + t(" ", " to ") + text)
    }
  }
  return (
    <div className={welcome ? "chat welcome" : "chat ongoing"}>
      {welcome ? (
        <div className="greeting">
          <div className="mail-art">
            <img src="/envelope.webp" width="156" height="156" alt="" draggable="false" />
          </div>
          <h1>{t("今天想给谁写信？", "Who would you like to email?")}</h1>
          <p>
            {t(
              "输入 @ 选择联系人，告诉我想说的话，我来起草。",
              "Type @ to choose a contact and tell me what you’d like to say.",
            )}
          </p>
        </div>
      ) : (
        <div ref={history} className="conversation">
          <div className="conversation-inner" aria-live="polite">
            {reply && (
              <ReplyCard
                {...reply}
                pending={active}
                configure={session.state.model.name ? undefined : () => session.settings("model")}
              />
            )}
            {chat?.turns?.map((turn, i) => (
              <div className="turn" key={i}>
                <div className="user-bubble">{turn.user}</div>
                <div className="answer">
                  <Sparkles size={18} />
                  <span>{feedback(turn.reply, en)}</span>
                </div>
              </div>
            ))}
            {chat?.draft && chat.saved && (
              <Letter chat={chat} openDrafts={drafts} pending={active} compose={compose} />
            )}
            {chat?.draft && !chat.saved && <Partial draft={chat.draft} />}
            {active && (
              <div className="turn">
                <div className="user-bubble">{pending}</div>
                <div className="answer thinking">
                  <Sparkles size={18} />
                  {preview ? (
                    <span className="chat-preview">{preview}</span>
                  ) : (
                    t("正在整理你的想法…", "Working on your draft…")
                  )}
                </div>
              </div>
            )}
          </div>
        </div>
      )}
      <div className="compose-area">
        {!welcome && chat?.saved && !active && (
          <div className="revision">
            <WandSparkles size={15} />
            {session.state.model.name && draftText && (
              <button onClick={() => send(translate)}>{translate}</button>
            )}
            {[
              { label: t("语气更正式一些", "Make it more formal") },
              { label: t("再简短一点", "Make it shorter") },
              {
                label: t("加一句期待你的回复", "Ask for a reply"),
                instruction: en ? "Add a sentence saying I look forward to your reply." : undefined,
              },
            ].map(({ label, instruction }) => (
              <button key={label} onClick={() => send(instruction ?? label)}>
                {label}
              </button>
            ))}
          </div>
        )}
        <Surface className="composer">
          <Surface finish="inset" className="writing-well">
            <textarea
              ref={area}
              className="prompt"
              rows={1}
              maxLength={14000}
              aria-label={t("写信要求", "Writing instructions")}
              placeholder={
                reply
                  ? t(
                      "说说你想怎么回复，或告诉我需要修改的地方…",
                      "Tell me what to say or change in your reply…",
                    )
                  : welcome
                    ? local
                      ? t(
                          "例如，给陈思远写封邮件，约他周五下午讨论新方案…",
                          "Try “Write to siyuan@example.com to discuss the new design on Friday”",
                        )
                      : t(
                          "告诉我收件人邮箱、主题和想说的内容…",
                          "Enter a recipient’s email address, a subject and a few details…",
                        )
                    : chat?.saved
                      ? t(
                          "继续修改，或说「发送这封邮件」进入核对…",
                          "Ask for changes, or type “Send this email” to review…",
                        )
                      : t("继续补充信息，或告诉我想怎么修改…", "Add details or tell me what to change…")
              }
              value={text}
              {...mentions.input}
              disabled={active}
              onKeyDown={(e) => {
                if (mentions.handleKey(e)) return
                if (e.key === "Enter" && !e.shiftKey) {
                  e.preventDefault()
                  send(text)
                }
              }}
            />
            {mentions.menu}
            <div className="composer-tools">
              {reply ? (
                <span className="reply-from">
                  <Mail size={15} />
                  {reply.thread.from}
                </span>
              ) : (
                <>
                  <Recipient
                    key={session.account.email}
                    session={session}
                    disabled={active}
                    insert={insertRecipient}
                  />
                  <Sender session={session} disabled={active} />
                </>
              )}
              <div className="spacer" />
              <IconButton
                className="submit"
                variant="primary"
                title={t("提交写信要求（Enter）", "Submit instructions (Enter)")}
                aria-label={t("提交写信要求", "Submit instructions")}
                onClick={() => send(text)}
                loading={active}
              >
                {!active && <ArrowUp size={23} strokeWidth={2.2} />}
              </IconButton>
            </div>
          </Surface>
        </Surface>
        {welcome && (
          <div className="suggestions" aria-label={t("常用写信场景", "Writing suggestions")}>
            {suggestions.map(({ label, labelEn, icon: Icon, color, text, textEn }) => (
              <Button key={label} size="sm" onClick={() => suggest(t(text, textEn))}>
                <Icon size={17} className={color} />
                {t(label, labelEn)}
              </Button>
            ))}
          </div>
        )}
      </div>
      <div className="privacy">
        <ShieldCheck size={14} />
        {reply
          ? t(
              "生成回复时，原信正文和回复内容会交给写作模型。发送前需要确认。",
              "The model receives the original text and your reply. Sending requires confirmation.",
            )
          : local
            ? t("当前为示例邮箱，草稿仅保存在本机", "Demo account · Drafts stay on this device")
            : session.account.server?.protocol === "pop3"
              ? t(
                  "POP3 草稿保存在本机，不会自动发送",
                  "POP3 drafts stay on this device. Sending requires confirmation.",
                )
              : t("只保存到草稿箱，不会自动发送", "Saved to Drafts. Nothing is sent automatically.")}
      </div>
    </div>
  )
}

function Partial({ draft }: { draft: Draft }) {
  const { t } = useLocale()
  if (!draft.subject && !draft.to && !draft.body) return null
  return (
    <div className="partial">
      <History size={16} />
      {t("待补充", "More details needed")}
      {draft.to && (
        <span>
          <Mail size={14} />
          {draft.to}
        </span>
      )}
      {draft.subject && <span>{draft.subject}</span>}
    </div>
  )
}
