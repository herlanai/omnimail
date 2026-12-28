import { useState } from "react"
import { Button, Dialog, Field, SegmentedControl, Surface, Textarea } from "@openvibekit/ceraui"
import { Check, Copy, Mail, PenLine, RefreshCw, Settings2, Sparkles } from "lucide-react"
import { call, getError } from "./api"
import { useLocale } from "./locale"

type Mode = "reply" | "summarize" | "actions"

// The only message field on this path is the original plain text. The reader
// keeps routing, subject, formatted content and attachments on the device.
export async function readerText(
  body: string,
  mode: Mode | "translateText",
  instruction: string,
  english: boolean,
) {
  const input = { body, mode, instruction: instruction.trim(), english }
  if (!body.trim()) throw new Error(english ? "This message has no plain text." : "这封邮件没有纯文本正文。")
  const encoder = new TextEncoder()
  if (encoder.encode(input.instruction).length > 10_000)
    throw new Error(english ? "Shorten your reply instructions." : "回复要求过长，请精简后重试。")
  if (encoder.encode(JSON.stringify(input)).length > 50 * 1024)
    throw new Error(
      english
        ? "This message is too long. Copy a shorter passage to the editor to use AI writing."
        : "内容过长，请复制较短的段落到写信窗口使用 AI 写作。",
    )
  const text = (body + "\n" + input.instruction)
    .replace(/%([a-f\d]{2})/gi, (_, hex) => String.fromCharCode(parseInt(hex, 16)))
    .replace(/&colon;|&#(?:0*58|x0*3a);/gi, ":")
  if (/data\s*:\s*(?:[a-z0-9.+_-]+\s*\/|[,;])/i.test(text))
    throw new Error(
      english
        ? "The text contains embedded data. Use AI writing on a passage without it."
        : "文本含有内嵌数据，请复制不含内嵌数据的段落使用 AI 写作。",
    )
  const result = await call("mail.writing", input)
  if (!result.body.trim())
    throw new Error(english ? "The model returned no text. Try again." : "模型没有返回内容，请重试。")
  return result.body.trim()
}

type Props = {
  subject: string
  body: string
  model: string
  composeReply?: (text: string) => void
  configure: () => void
  close: () => void
}

export function ReaderAI({ subject, body, model, composeReply, configure, close }: Props) {
  const { t, en } = useLocale()
  const [mode, setMode] = useState<Mode>(composeReply ? "reply" : "summarize")
  const [notes, setNotes] = useState("")
  const [results, setResults] = useState<Partial<Record<Mode, string>>>({})
  const [busy, setBusy] = useState(false)
  const [copied, setCopied] = useState(false)
  const [error, setError] = useState("")
  const modes: Mode[] = composeReply ? ["reply", "summarize", "actions"] : ["summarize", "actions"]
  const result = results[mode]
  const replying = mode === "reply"
  const labels = {
    reply: t("回复", "Reply"),
    summarize: t("摘要", "Summary"),
    actions: t("行动项", "Action items"),
  }
  const generateLabel = {
    reply: t("生成回复", "Draft reply"),
    summarize: t("生成摘要", "Summarize"),
    actions: t("提取行动项", "Find action items"),
  }

  async function generate() {
    if (busy || !model) return
    setBusy(true)
    setCopied(false)
    setError("")
    try {
      const answer = await readerText(body, mode, replying ? notes : "", en)
      setResults((previous) => ({ ...previous, [mode]: answer }))
    } catch (e) {
      setError(getError(e))
    } finally {
      setBusy(false)
    }
  }

  async function copy() {
    if (!result) return
    try {
      await navigator.clipboard.writeText(result)
      setCopied(true)
      setError("")
    } catch {
      setError(
        t(
          "无法访问剪贴板，请选中文字手动复制。",
          "Clipboard unavailable. Select the text to copy it manually.",
        ),
      )
    }
  }

  return (
    <Dialog
      open
      title={
        <span className="reader-ai-title">
          <Sparkles size={19} />
          {t("AI 助手", "AI assistant")}
        </span>
      }
      closeLabel={t("关闭", "Close")}
      onOpenChange={(open) => {
        if (!open) close()
      }}
      className="reader-ai-dialog"
    >
      <div className="reader-ai-source">
        <Mail size={15} />
        <span>{subject}</span>
      </div>
      {!model ? (
        <>
          <p>
            {t(
              "连接写作模型后，可以根据邮件正文生成回复、总结要点或提取行动项。",
              "Connect a writing model to draft a reply, summarize a message or find action items.",
            )}
          </p>
          <div className="actions">
            <Button onClick={close}>{t("取消", "Cancel")}</Button>
            <Button variant="primary" onClick={configure}>
              <Settings2 size={15} />
              {t("设置写作模型", "Set up model")}
            </Button>
          </div>
        </>
      ) : (
        <>
          <SegmentedControl
            value={mode}
            aria-label={t("邮件任务", "Message task")}
            items={modes.map((value) => ({ value, label: labels[value], disabled: busy }))}
            onValueChange={(value) => {
              setMode(value as Mode)
              setCopied(false)
              setError("")
            }}
          />
          {replying && (
            <Field label={t("回复要求（可选）", "Reply instructions (optional)")}>
              <Textarea
                rows={2}
                data-ce-autofocus
                value={notes}
                aria-label={t("回复要求", "Reply instructions")}
                placeholder={t(
                  "例如，明天下午两点有空，请对方发来会议邀请。",
                  "For example, I’m free at 2 pm tomorrow. Ask for a calendar invite.",
                )}
                disabled={busy}
                onChange={(e) => {
                  setNotes(e.target.value)
                  if (result) setResults((previous) => ({ ...previous, reply: undefined }))
                  setCopied(false)
                  setError("")
                }}
                onKeyDown={(e) => {
                  if ((e.metaKey || e.ctrlKey) && e.key === "Enter" && !e.nativeEvent.isComposing) {
                    e.preventDefault()
                    void generate()
                  }
                }}
              />
            </Field>
          )}
          {result && (
            <Surface
              className="reader-ai-result"
              finish="inset"
              role="region"
              aria-label={replying ? t("回复预览", "Reply preview") : labels[mode]}
            >
              <div className="reader-ai-result-top">
                <strong>{replying ? t("回复预览", "Reply preview") : labels[mode]}</strong>
                <Button variant="ghost" size="sm" disabled={busy} onClick={copy}>
                  {copied ? <Check size={14} /> : <Copy size={14} />}
                  {copied ? t("已复制", "Copied") : t("复制", "Copy")}
                </Button>
              </div>
              <div className="reader-ai-text" tabIndex={0}>
                {result}
              </div>
            </Surface>
          )}
          <p className="reader-ai-note">
            {replying
              ? t(
                  "生成时，仅将纯文本正文和回复要求提交给 ",
                  "When you generate, only the plain-text body and your instructions go to ",
                )
              : t("生成时，仅将纯文本正文提交给 ", "When you generate, only the plain-text body goes to ")}
            <strong>{model}</strong>
            {replying ? t("。不会自动发送邮件。", ". No email is sent automatically.") : t("。", ".")}
          </p>
          {error && <p role="alert">{error}</p>}
          <div className="actions">
            <Button onClick={close}>{result ? t("完成", "Done") : t("取消", "Cancel")}</Button>
            <Button
              variant={replying && result ? undefined : "primary"}
              loading={busy}
              disabled={busy}
              onClick={generate}
            >
              {result ? <RefreshCw size={15} /> : <Sparkles size={15} />}
              {busy ? t("生成中", "Working…") : result ? t("重新生成", "Regenerate") : generateLabel[mode]}
            </Button>
            {replying && result && composeReply && (
              <Button variant="primary" disabled={busy} onClick={() => composeReply(result)}>
                <PenLine size={15} />
                {t("继续编辑", "Open in editor")}
              </Button>
            )}
          </div>
        </>
      )}
    </Dialog>
  )
}
