import { Button, Surface } from "@openvibekit/ceraui"
import { Check, PenLine, Reply, Send, Sparkles } from "lucide-react"
import { streamCall, writeLetter, type Letter } from "./api"
import type { ComposerSnapshot } from "./ComposePane"
import { feedback } from "./feedback"
import { useLocale } from "./locale"

export type ReplyThread = {
  from: string
  to: string
  subject: string
  original: string
  body: string
  turns: string[]
  saved: boolean
  warning?: string
  declined?: boolean
}

// The editor owns the envelope, original quote and attachments. The model
// receives only the original plain text, draft prose and requested change.
export async function draftReply(
  snapshot: ComposerSnapshot,
  request: string,
  en: boolean,
  onPreview: (text: string) => void,
) {
  const reply = snapshot.reply
  if (!reply) throw new Error(en ? "Reopen the original reply." : "请重新打开原回复。")
  const current = reply.text.trim()
  if (/data:[^,\s]+;base64,/i.test(current)) {
    throw new Error(
      en
        ? "Edit this reply in the editor to keep its inline images."
        : "这封回复包含正文图片，请在编辑器中使用 AI 回复以保留图片。",
    )
  }
  const instruction = current
    ? (en
        ? "Revise this reply and return the full reply text.\nCurrent reply:\n"
        : "请在已有回复上修改，返回完整回复正文。\n已有回复：\n") +
      current +
      (en ? "\nRequested change:\n" : "\n修改要求：\n") +
      request
    : request
  const task = { mode: "reply", english: en, body: reply.original, instruction }
  const encoder = new TextEncoder()
  if (encoder.encode(JSON.stringify(task)).length > 50 * 1024 || encoder.encode(instruction).length > 10000) {
    throw new Error(
      en
        ? "Shorten the original message or the instructions, then try again."
        : "原信或写作要求过长，请缩短后重试。",
    )
  }
  const { body } = await streamCall("mail.writing", task, onPreview)
  if (!body.trim()) throw new Error(en ? "No reply was generated." : "没有生成回复，请重试。")
  const letter: Letter = reply.build(body)
  const saved = await writeLetter(letter, false)
  return { letter: { ...letter, id: saved.id }, body, warning: saved.warning }
}

export function ReplyCard({
  thread,
  pending,
  edit,
  review,
  decline,
  configure,
}: {
  thread: ReplyThread
  pending: boolean
  edit: () => void
  review: () => void
  decline: () => void
  configure?: () => void
}) {
  const { t, en } = useLocale()
  return (
    <>
      {thread.turns.map((text, i) => (
        <div className="turn" key={i}>
          <div className="user-bubble">{text}</div>
        </div>
      ))}
      <Surface className="letter reply-letter">
        <div className="letter-head">
          <span>
            <Reply size={17} />
            {t("回复邮件", "Reply")}
          </span>
          {thread.saved && (
            <span className="saved">
              <Check size={14} />
              {t("已保存至草稿箱", "Saved to Drafts")}
            </span>
          )}
        </div>
        <div className="stationery">
          <dl>
            <dt>{t("收件人", "To")}</dt>
            <dd>{thread.to}</dd>
            <dt>{t("主题", "Subject")}</dt>
            <dd>
              <b>{thread.subject}</b>
            </dd>
          </dl>
          {thread.body && (
            <>
              <hr />
              <p className="message-body">{thread.body}</p>
            </>
          )}
          <details className="reply-original">
            <summary>{t("查看原邮件", "View original message")}</summary>
            <p className="message-body">{thread.original}</p>
          </details>
        </div>
        {thread.warning && <p role="alert">{feedback(thread.warning, en)}</p>}
        {!pending && (
          <div className="reply-followup">
            <div className="answer">
              <Sparkles size={17} />
              <span>
                {thread.body
                  ? thread.declined
                    ? thread.saved
                      ? t("已保留草稿，可以稍后再发。", "Draft kept for later.")
                      : t("回复仍在编辑器中。", "Your reply is still in the editor.")
                    : t("回复已写好，要发送吗？", "Your reply is ready. Would you like to send it?")
                  : t("你希望怎么回复这封邮件？", "How would you like to reply?")}
              </span>
            </div>
            <div className="letter-buttons">
              {configure && (
                <Button size="sm" onClick={configure}>
                  {t("配置写作模型", "Set up AI")}
                </Button>
              )}
              {thread.body && !thread.declined && (
                <Button size="sm" variant="ghost" onClick={decline}>
                  {t("暂不发送", "Not now")}
                </Button>
              )}
              <Button size="sm" onClick={edit}>
                <PenLine size={14} />
                {t("继续编辑", "Edit reply")}
              </Button>
              {thread.body && (
                <Button size="sm" variant="primary" onClick={review}>
                  <Send size={14} />
                  {t("检查并发送", "Review & send")}
                </Button>
              )}
            </div>
          </div>
        )}
      </Surface>
    </>
  )
}
