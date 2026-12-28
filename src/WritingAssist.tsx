import { useState } from "react"
import { Button, Dialog, Field, SegmentedControl, Textarea } from "@openvibekit/ceraui"
import type { Editor, JSONContent } from "@tiptap/core"
import { closeHistory } from "@tiptap/pm/history"
import { Check, ChevronRight, Settings2, Sparkles } from "lucide-react"
import { call, getError, type Session } from "./api"
import { useLocale } from "./locale"
import "./writing-assist.css"

type Mode = "polish" | "shorten" | "translate" | "custom"

function mapImages(node: JSONContent, visit: (image: JSONContent) => JSONContent): JSONContent {
  if (node.type === "image") return visit(node)
  if (!node.content) return node
  return { ...node, content: node.content.map((child) => mapImages(child, visit)) }
}

// Keep the exact document and range from before the dialog took focus. Image
// attributes (including URLs, titles and inline bytes) never enter the prompt.
function snapshot(editor: Editor) {
  const { selection, doc } = editor.state
  const { from, to, $from, $to } = selection
  const inline = $from.sameParent($to) && $from.parent.isTextblock
  let source: JSONContent = doc.toJSON()
  if (!selection.empty) {
    const content = doc.slice(from, to).content.toJSON() ?? []
    source = { type: "doc", content: inline ? [{ type: "paragraph", content }] : content }
  }
  const images = new Map<string, JSONContent>()
  // MailImage intentionally omits non-embedded URLs when serializing. Use
  // temporary text here and introduce the Markdown markers after serialization.
  const prefix = "OMNI" + crypto.randomUUID().replaceAll("-", "") + "IMG"
  const text = mapImages(source, (image) => {
    const src = "local-image-" + (images.size + 1)
    images.set(src, image)
    return { type: "paragraph", content: [{ type: "text", text: prefix + images.size }] }
  })
  const body = editor
    .markdown!.serialize(text)
    .replace(new RegExp(prefix + "(\\d+)", "g"), "![](local-image-$1)")
  return { doc, range: selection.empty ? null : { from, to }, inline, images, body }
}

// Also catch data URLs typed as plain text, in the instructions or in links.
function containsData(value: string) {
  const decoded = value
    .replace(/%([a-f\d]{2})/gi, (_, hex) => String.fromCharCode(parseInt(hex, 16)))
    .replace(/&colon;|&#(?:0*58|x0*3a);/gi, ":")
    .replace(/\\([:/;,])/g, "$1")
  return /data\s*:\s*(?:[a-z0-9.+_-]+\s*\/|[,;])/i.test(decoded)
}

export function WritingAssist({
  editor,
  session,
  close,
}: {
  editor: Editor
  session: Session
  close: () => void
}) {
  const { t, en } = useLocale()
  const { model } = session.state
  const [source] = useState(() => snapshot(editor))
  const [mode, setMode] = useState<Mode>(source.body.trim() ? "polish" : "custom")
  const [instruction, setInstruction] = useState("")
  const [result, setResult] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const empty = !source.body.trim()
  const scope = source.range ? t("选中内容", "Selection") : t("邮件正文", "Message body")
  const body = result ?? source.body
  const ready = !busy && (mode === "custom" ? !!instruction.trim() : !!body.trim())

  async function generate() {
    if (!ready) return
    const input = { mode, body, instruction: instruction.trim(), english: en }
    const encoder = new TextEncoder()
    if (containsData(body) || containsData(instruction)) {
      setError(
        t(
          "请移除文字中的内嵌数据，或单独选中要修改的文字。",
          "Remove inline data or select just the text to edit.",
        ),
      )
      return
    }
    if (
      encoder.encode(JSON.stringify(input)).length > 50 * 1024 ||
      encoder.encode(input.instruction).length > 10000
    ) {
      setError(
        t(
          "内容过长，请缩短写作要求或选中较短的段落。",
          "Shorten your instructions or select a smaller passage.",
        ),
      )
      return
    }
    setBusy(true)
    setError("")
    try {
      const reply = await call("mail.writing", input)
      if (!reply.body.trim()) {
        setError(t("模型没有返回正文，请重试。", "The model returned an empty message. Try again."))
        return
      }
      setResult(reply.body)
      setInstruction("")
    } catch (e) {
      setError(getError(e))
    } finally {
      setBusy(false)
    }
  }

  function apply() {
    if (busy || !result?.trim()) return
    if (editor.isDestroyed || !source.doc.eq(editor.state.doc)) {
      setError(t("原文已更改，请重新打开 AI 写作。", "The message changed. Reopen AI writing to continue."))
      return
    }
    try {
      const remaining = new Map(source.images)
      const parsed = mapImages(editor.markdown!.parse(result), (node) => {
        const src = node.attrs?.src
        const image = remaining.get(src)
        if (!image) throw new Error()
        remaining.delete(src)
        return image
      })
      if (remaining.size || containsData(result)) throw new Error()
      const blocks = parsed.content ?? []
      const inline = source.inline && blocks.length === 1 && blocks[0].type === "paragraph"
      const content = inline ? blocks[0].content : blocks
      if (!content?.length) throw new Error()
      // Isolate this replacement from typing immediately before and after it.
      editor.view.dispatch(closeHistory(editor.state.tr))
      const ok = source.range
        ? editor.commands.insertContentAt(source.range, content, { errorOnInvalidContent: true })
        : editor.commands.setContent(parsed, { errorOnInvalidContent: true })
      if (!ok) throw new Error()
      editor.view.dispatch(closeHistory(editor.state.tr))
      close()
      editor.commands.focus()
    } catch {
      setError(
        t(
          "无法应用，请检查 Markdown 格式并保留原有图片标记。",
          "Check the Markdown and keep the original image markers before applying.",
        ),
      )
    }
  }

  const hint =
    mode === "translate"
      ? t(
          "例如，翻译成英文，保留产品名称",
          "For example, translate into French and keep product names unchanged",
        )
      : mode === "custom"
        ? t(
            "例如，写一封简短的邀请函，约下周五讨论设计方案",
            "For example, invite the team to review the design next Friday",
          )
        : t("可选，例如，语气更亲切一些", "Optional, e.g. use a warmer tone")

  return (
    <Dialog
      open
      title={
        <span className="writing-title">
          <Sparkles size={19} />
          {t("AI 写作", "AI writing")}
        </span>
      }
      onOpenChange={(open) => {
        if (!open) close()
      }}
      closeLabel={t("关闭", "Close")}
      className="writing-assist"
    >
      {!model.name || !model.url ? (
        <>
          <p>
            {t(
              "先连接一个兼容 OpenAI 的写作模型，就能在这里起草、润色、精简和翻译邮件。",
              "Connect an OpenAI-compatible model to draft, polish, shorten and translate your messages.",
            )}
          </p>
          <div className="actions">
            <Button onClick={close}>{t("取消", "Cancel")}</Button>
            <Button
              variant="primary"
              onClick={() => {
                close()
                session.settings("model")
              }}
            >
              <Settings2 size={15} />
              {t("设置写作模型", "Set up model")}
            </Button>
          </div>
        </>
      ) : (
        <>
          <SegmentedControl
            aria-label={t("写作任务", "Writing task")}
            value={mode}
            onValueChange={(value) => {
              setMode(value as Mode)
              setError("")
            }}
            items={[
              { label: t("润色", "Polish"), value: "polish", disabled: busy || !body.trim() },
              { label: t("精简", "Shorten"), value: "shorten", disabled: busy || !body.trim() },
              { label: t("翻译", "Translate"), value: "translate", disabled: busy || !body.trim() },
              { label: t("自由写作", "Custom"), value: "custom", disabled: busy },
            ]}
          />
          {!empty && (
            <details className="writing-source">
              <summary>
                <ChevronRight size={15} />
                <strong>{scope}</strong>
                <span>{source.body}</span>
              </summary>
              <pre>{source.body}</pre>
            </details>
          )}
          {result !== null && (
            <Field label={t("生成结果 · 可编辑", "Suggested text · Editable")}>
              <Textarea
                className="writing-result"
                aria-label={t("生成结果", "Suggested text")}
                value={result}
                disabled={busy}
                rows={6}
                onChange={(event) => {
                  setResult(event.target.value)
                  setError("")
                }}
              />
            </Field>
          )}
          <Field label={t("写作要求", "Instructions")}>
            <Textarea
              aria-label={t("写作要求", "Instructions")}
              data-ce-autofocus
              disabled={busy}
              rows={2}
              placeholder={hint}
              value={instruction}
              onChange={(event) => {
                setInstruction(event.target.value)
                setError("")
              }}
              onKeyDown={(event) => {
                if (
                  (event.metaKey || event.ctrlKey) &&
                  event.key === "Enter" &&
                  !event.nativeEvent.isComposing
                ) {
                  event.preventDefault()
                  void generate()
                }
              }}
            />
          </Field>
          <p className="writing-notice">
            {t("点击生成后，", "When you generate, ")}
            {result !== null
              ? t("当前结果和要求", "the current result and instructions")
              : empty
                ? t("写作要求", "your instructions")
                : source.range
                  ? t("选中文字和要求", "the selected text and instructions")
                  : t("正文和要求", "the body and instructions")}
            {t("会提交给 ", " go to ")}
            <strong>{model.name}</strong>
            {t("。图片和附件不会提交。", ". Images and attachments stay local.")}
          </p>
          {error && <p role="alert">{error}</p>}
          <div className="actions">
            <Button onClick={close}>{t("取消", "Cancel")}</Button>
            <Button
              disabled={!ready}
              loading={busy}
              variant={result === null ? "primary" : undefined}
              onClick={generate}
            >
              <Sparkles size={15} />
              {busy
                ? t("生成中", "Writing…")
                : result === null
                  ? t("生成", "Generate")
                  : t("继续生成", "Refine")}
            </Button>
            {result !== null && (
              <Button variant="primary" disabled={busy || !result.trim()} onClick={apply}>
                <Check size={15} />
                {source.range
                  ? t("替换选区", "Replace selection")
                  : empty
                    ? t("插入正文", "Insert")
                    : t("替换正文", "Replace body")}
              </Button>
            )}
          </div>
        </>
      )}
    </Dialog>
  )
}
