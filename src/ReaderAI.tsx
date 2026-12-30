import { useEffect, useId, useLayoutEffect, useRef, useState } from "react"
import {
  Button,
  Checkbox,
  Dialog,
  Field,
  IconButton,
  SegmentedControl,
  Surface,
  Textarea,
} from "@openvibekit/ceraui"
import { Check, ChevronDown, Copy, Mail, PenLine, RefreshCw, Settings2, Sparkles } from "lucide-react"
import { call, getError, saveSummary, streamCall, type Message } from "./api"
import { useLocale } from "./locale"
import { StreamPreview, useStreamPreview } from "./StreamPreview"
import { linkedSummary, SummaryText, type EarlierMail, type Summary, type ShowSource } from "./SummaryLinks"

type Mode = "reply" | "summarize" | "actions"

// The only message fields on this path are plain-text bodies. The reader
// keeps routing, subject, formatted content and attachments on the device.
export async function readerTask(
  body: string,
  mode: Mode | "translateText",
  instruction: string,
  english: boolean,
  onPreview: (text: string) => void,
  signal: AbortSignal,
  earlier?: string[],
) {
  const input = { body, mode, instruction: instruction.trim(), english, earlier }
  if (!body.trim()) throw new Error(english ? "This message has no plain text." : "这封邮件没有纯文本正文。")
  const encoder = new TextEncoder()
  if (encoder.encode(input.instruction).length > 10_000)
    throw new Error(english ? "Shorten your reply instructions." : "回复要求过长，请精简后重试。")
  if (encoder.encode(JSON.stringify(input)).length > 50 * 1024) {
    if (earlier?.length)
      throw new Error(
        english
          ? "These messages are too long together. Select fewer messages."
          : "所选邮件合计过长，请减少勾选的邮件。",
      )
    throw new Error(
      english
        ? "This message is too long. Copy a shorter passage to the editor to use AI writing."
        : "内容过长，请复制较短的段落到写信窗口使用 AI 写作。",
    )
  }
  const text = [body, input.instruction, ...(earlier ?? [])]
    .join("\n")
    .replace(/%([a-f\d]{2})/gi, (_, hex) => String.fromCharCode(parseInt(hex, 16)))
    .replace(/&colon;|&#(?:0*58|x0*3a);/gi, ":")
  if (/data\s*:\s*(?:[a-z0-9.+_-]+\s*\/|[,;])/i.test(text))
    throw new Error(
      english
        ? "The text contains embedded data. Use AI writing on a passage without it."
        : "文本含有内嵌数据，请复制不含内嵌数据的段落使用 AI 写作。",
    )
  const result = await streamCall("mail.writing", input, onPreview, signal)
  if (!result.body.trim())
    throw new Error(english ? "The model returned no text. Try again." : "模型没有返回内容，请重试。")
  return { ...result, body: result.body.trim() }
}

function CopyResult({
  text,
  disabled,
  onError,
}: {
  text: string
  disabled?: boolean
  onError: (message: string) => void
}) {
  const { t } = useLocale()
  const [copied, setCopied] = useState(false)
  useEffect(() => {
    if (!copied) return
    const timeout = window.setTimeout(() => setCopied(false), 2200)
    return () => clearTimeout(timeout)
  }, [copied])
  async function copy() {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      onError("")
    } catch {
      onError(
        t(
          "无法访问剪贴板，请选中文字手动复制。",
          "Clipboard unavailable. Select the text to copy it manually.",
        ),
      )
    }
  }
  return (
    <Button variant="ghost" size="sm" disabled={disabled} onClick={copy}>
      {copied ? <Check size={14} /> : <Copy size={14} />}
      {copied ? t("已复制", "Copied") : t("复制", "Copy")}
    </Button>
  )
}

export function ReaderSummary({
  summary,
  reveal,
  onSource,
  disabled,
}: {
  summary: Summary
  reveal: boolean
  onSource: ShowSource
  disabled: boolean
}) {
  const { t } = useLocale()
  const id = useId()
  const card = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!reveal || !card.current) return
    // Leave the sender information in view when the summary fits beneath it.
    card.current.scrollIntoView({ block: "center", inline: "nearest" })
    card.current.focus({ preventScroll: true })
  }, [reveal])
  const [expanded, setExpanded] = useState(true)
  const [error, setError] = useState("")
  const title = t("AI 摘要", "AI summary")
  const toggle = expanded ? t("收起摘要", "Collapse summary") : t("展开摘要", "Expand summary")
  return (
    <Surface
      ref={card}
      tabIndex={-1}
      className="reader-summary"
      role="region"
      aria-label={title}
      aria-describedby={expanded ? id : undefined}
    >
      <div className="reader-summary-bar">
        <strong className="reader-ai-title">
          <Sparkles size={16} />
          {title}
        </strong>
        {summary.count > 1 && <small>{t(`${summary.count} 封邮件`, `${summary.count} messages`)}</small>}
        <CopyResult text={summary.text} onError={setError} />
        <IconButton
          variant="ghost"
          size="sm"
          title={toggle}
          aria-label={toggle}
          aria-expanded={expanded}
          aria-controls={id}
          onClick={() => setExpanded(!expanded)}
        >
          <ChevronDown size={16} />
        </IconButton>
      </div>
      <p hidden={!expanded} id={id} dir="auto">
        <SummaryText summary={summary} onSource={onSource} disabled={disabled} />
      </p>
      {error && <p role="alert">{error}</p>}
    </Surface>
  )
}

type Props = {
  subject: string
  message: Message
  model: string
  onSummary: (summary: Summary) => void
  onSource: ShowSource
  query: { email: string; folder: string; id: string }
  composeReply?: (text: string) => void
  configure: () => void
  close: () => void
}

export function ReaderAI({
  subject,
  message,
  model,
  onSummary,
  onSource,
  query,
  composeReply,
  configure,
  close,
}: Props) {
  const { t, en } = useLocale()
  const [mode, setMode] = useState<Mode>(composeReply ? "reply" : "summarize")
  const [notes, setNotes] = useState("")
  const [results, setResults] = useState<{ reply?: string; actions?: string }>({})
  const [error, setError] = useState("")
  const stream = useStreamPreview(setError)
  const [savingSummary, setSavingSummary] = useState<Summary>()
  const saving = !!savingSummary
  const busy = stream.busy || saving
  const [unsaved, setUnsaved] = useState<Summary>()
  const retrySave = mode === "summarize" && !!unsaved
  const summary = savingSummary ?? unsaved ?? message.aiSummary
  const active = useRef(true)
  useLayoutEffect(() => {
    active.current = true
    return () => {
      active.current = false
    }
  }, [])
  const modes: Mode[] = composeReply ? ["reply", "summarize", "actions"] : ["summarize", "actions"]
  const result = mode === "summarize" ? summary?.text : results[mode]
  const [earlier, setEarlier] = useState<EarlierMail[]>()
  const [sourceError, setSourceError] = useState(false)
  const [selected, setSelected] = useState<string[]>([])
  const { body, date } = message
  const { email, folder, id } = query
  const hasParents = !!message.parentIds?.length
  useEffect(() => {
    if (!model || mode !== "summarize" || !hasParents || earlier) return
    let current = true
    call("mail.summarySources", { email, folder, id }).then(
      ({ messages }) => {
        if (current) setEarlier(messages ?? [])
      },
      () => {
        if (current) {
          setEarlier([])
          setSourceError(true)
        }
      },
    )
    return () => {
      current = false
    }
  }, [model, mode, email, folder, id, hasParents, earlier])
  const included = mode === "summarize" ? (earlier ?? []).filter((m) => selected.includes(m.id)) : []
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

  async function persist(next: Summary) {
    setSavingSummary(next)
    setError("")
    try {
      await saveSummary({ ...query, date }, next)
    } catch (e) {
      setUnsaved(next)
      setError(getError(e))
      return
    } finally {
      setSavingSummary(undefined)
    }
    if (active.current) onSummary(next)
  }

  function generate() {
    if (busy || !model) return
    if (retrySave) return persist(unsaved)
    return stream.run(
      (show, signal) =>
        readerTask(
          body,
          mode,
          replying ? notes : "",
          en,
          show,
          signal,
          included.length ? included.map((m) => m.body) : undefined,
        ),
      (answer) => {
        if (mode === "summarize") {
          void persist(linkedSummary(answer, body, included, earlier ?? []))
          return
        }
        setResults((previous) => ({ ...previous, [mode]: answer.body }))
      },
    )
  }
  const resultLabel = replying ? t("回复预览", "Reply preview") : labels[mode]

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
        if (!open && !saving) close()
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
          {mode === "summarize" && !retrySave && sourceError && (
            <p role="status">
              {t(
                "无法加载往来邮件，仍可总结当前邮件。",
                "Earlier messages are unavailable. You can still summarize this message.",
              )}
            </p>
          )}
          {mode === "summarize" && !retrySave && !!earlier?.length && (
            <fieldset className="summary-sources">
              <legend>{t("同时概括以下往来邮件（可选）", "Include earlier messages (optional)")}</legend>
              <div>
                {earlier.map((m) => (
                  <label key={m.id}>
                    <Checkbox
                      size="sm"
                      checked={selected.includes(m.id)}
                      disabled={busy}
                      onCheckedChange={(checked) =>
                        setSelected((list) => (checked ? [...list, m.id] : list.filter((id) => id !== m.id)))
                      }
                    />
                    <span>
                      <bdi>{m.subject || t("无主题", "No subject")}</bdi>
                      <small>
                        <bdi>{m.from}</bdi> ·{" "}
                        {new Date(m.date).toLocaleString(en ? "en" : "zh-CN", {
                          dateStyle: "medium",
                          timeStyle: "short",
                        })}
                      </small>
                    </span>
                  </label>
                ))}
              </div>
            </fieldset>
          )}
          {stream.preview ? (
            <StreamPreview text={stream.preview} label={resultLabel} />
          ) : (
            result && (
              <Surface className="reader-ai-result" finish="inset" role="region" aria-label={resultLabel}>
                <div className="reader-ai-result-top">
                  <strong>{resultLabel}</strong>
                  <CopyResult key={mode} text={result} disabled={busy} onError={setError} />
                </div>
                <div className="reader-ai-text" tabIndex={0}>
                  {mode === "summarize" && summary ? (
                    <SummaryText summary={summary} onSource={onSource} disabled={busy || retrySave} />
                  ) : (
                    result
                  )}
                </div>
              </Surface>
            )
          )}
          {retrySave ? (
            <p className="reader-ai-note">
              {t(
                "摘要尚未保存。重试保存不会再次调用模型。",
                "Summary not saved. Retrying won't call the model again.",
              )}
            </p>
          ) : (
            <p className="reader-ai-note">
              {replying
                ? t(
                    "生成时，原信正文、回复要求和本机时间会提交给 ",
                    "The original text, your instructions and local time go to ",
                  )
                : included.length
                  ? t(
                      `生成时，仅将当前邮件和所选邮件（共 ${included.length + 1} 封）的纯文本正文提交给 `,
                      `Only the plain-text bodies of these ${included.length + 1} messages go to `,
                    )
                  : t(
                      "生成时，仅将当前邮件的纯文本正文提交给 ",
                      "When you generate, only this message’s plain-text body goes to ",
                    )}
              <strong>{model}</strong>
              {replying ? t("。不会自动发送邮件。", ". No email is sent automatically.") : t("。", ".")}
            </p>
          )}
          {error && <p role="alert">{error}</p>}
          <div className="actions">
            <Button onClick={close} disabled={saving}>
              {result && !busy && !retrySave ? t("完成", "Done") : t("取消", "Cancel")}
            </Button>
            <Button
              variant={replying && result ? undefined : "primary"}
              loading={busy}
              disabled={busy}
              onClick={generate}
            >
              {result ? <RefreshCw size={15} /> : <Sparkles size={15} />}
              {saving
                ? t("保存中", "Saving…")
                : busy
                  ? t("生成中", "Working…")
                  : retrySave
                    ? t("重试保存", "Retry save")
                    : result
                      ? t("重新生成", "Regenerate")
                      : generateLabel[mode]}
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
