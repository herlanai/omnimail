import { useEffect, useLayoutEffect, useRef, useState, type ChangeEvent, type RefObject } from "react"
import { Button, Dialog, IconButton, Surface } from "@openvibekit/ceraui"
import { EditorContent, useEditor, type Editor, type JSONContent } from "@tiptap/react"
import { extensions, isMarkdown, initialBody, mailBody, mailQuote, replyDocument } from "./mail-format"
import { EditorTools } from "./EditorTools"
import {
  BookUser,
  Paperclip,
  FileText,
  X,
  Send,
  Check,
  ShieldCheck,
  ArrowLeft,
  Trash2,
  Settings2,
} from "lucide-react"
import { getError, writeLetter, type Session, type Letter } from "./api"
import { useLocale } from "./locale"
import { Sender } from "./shared"
import { feedback } from "./feedback"
import { useContacts } from "./contacts"
import { ContactPicker } from "./ContactPicker"
import type { Submission } from "./Outbox"
import "./compose.css"

export type ComposerSnapshot = {
  letter: Letter
  reply?: { original: string; text: string; quote: string; build: (plainText: string) => Letter }
}

export type ComposerHandle = { from: string; capture: () => ComposerSnapshot }

type Props = {
  initial: Letter
  restored?: JSONContent
  onSend: (submission: Submission) => void
  snapshot?: RefObject<ComposerHandle | null>
  reviewSend: boolean
  session: Session
  active: boolean
  dirty: boolean
  onDirty: (dirty: boolean) => void
  onBusy: (busy: boolean) => void
  onSaved: (oldId: string | undefined, from: string) => void
  onClose: (target: "drafts" | "chat", message: string) => void
}

function readFile(file: File) {
  return new Promise<{ name: string; data: string }>((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve({ name: file.name, data: String(reader.result).split(",")[1] })
    reader.onerror = () => reject(reader.error)
    reader.readAsDataURL(file)
  })
}

function addresses(text: string) {
  return text
    .trim()
    .replace(/[，；;]/g, ",")
    .replace(/,+$/, "")
}

function currentLetter(editor: Editor, draft: Letter): Letter {
  return {
    ...draft,
    to: addresses(draft.to),
    cc: addresses(draft.cc ?? ""),
    bcc: addresses(draft.bcc ?? ""),
    subject: draft.subject.trim(),
    ...mailBody(editor),
  }
}

function capture(editor: Editor, draft: Letter): ComposerSnapshot {
  const letter = currentLetter(editor, draft)
  const context = mailQuote(editor.state.doc, letter.subject)
  if (!context?.original) return { letter }
  const blocks = editor.getJSON().content ?? []
  const quote = blocks.slice(context.index)
  return {
    letter,
    reply: {
      original: context.original,
      text: editor.markdown!.serialize({ type: "doc", content: blocks.slice(0, context.index) }),
      quote: editor.markdown!.serialize({ type: "doc", content: quote }),
      build: (plainText) => ({ ...letter, ...mailBody(editor, replyDocument(plainText, quote)) }),
    },
  }
}

export default function ComposePane({
  initial,
  restored,
  onSend,
  snapshot,
  reviewSend,
  session,
  active,
  dirty,
  onDirty,
  onBusy,
  onSaved,
  onClose,
}: Props) {
  const { t, en } = useLocale()
  const [draft, setDraft] = useState(initial)
  const [cc, setCc] = useState(!!(initial.cc || initial.bcc))
  const [picking, setPicking] = useState(false)
  const [error, setError] = useState("")
  const [warning, setWarning] = useState("")
  const [confirm, setConfirm] = useState<"send" | "discard" | null>(null)
  const [working, setWorking] = useState<"save" | "attach" | null>(null)
  const submitted = useRef(false)
  const fileInput = useRef<HTMLInputElement>(null)
  const to = useRef<HTMLInputElement>(null)
  const account = session.state.accounts?.find((a) => a.email === draft.from)
  const directory = useContacts(session, draft.from)
  const chooseContacts = t("从通讯录选择收件人", "Choose recipients from contacts")
  const files = draft.attachments ?? []
  const busy = !!working
  const saved = !!draft.id && !dirty
  const disconnected = !!account && !account.local && !account.server?.smtpHost
  const sendNote = account?.local
    ? t("示例邮箱仅在本机模拟发送", "Demo messages stay on this device")
    : t("核对收件人并确认后才会发送", "Review and confirm before sending")
  const editor: Editor | null = useEditor({
    extensions,
    immediatelyRender: false,
    shouldRerenderOnTransaction: true,
    autofocus: initial.to && initial.body.startsWith("\n\n> ") ? "start" : false,
    ...(restored
      ? { content: restored, contentType: "json" as const }
      : initialBody(initial.markdown, initial.body)),
    editorProps: {
      attributes: { class: "letter-editor", role: "textbox", "aria-multiline": "true" },
      handlePaste(_view, e) {
        const image = Array.from(e.clipboardData?.files ?? []).find((f) => f.type.startsWith("image/"))
        if (image) {
          void insertImage(image)
          return true
        }
        const text = e.clipboardData?.getData("text/plain") ?? ""
        if (text && !e.clipboardData?.getData("text/html") && isMarkdown(text)) {
          return editor?.commands.insertContent(text, { contentType: "markdown" }) ?? false
        }
        return false
      },
      handleDrop(view, e) {
        const file = Array.from(e.dataTransfer?.files ?? []).find((f) => f.type.startsWith("image/"))
        if (!file) return false
        const pos = view.posAtCoords({ left: e.clientX, top: e.clientY })
        if (pos) editor?.commands.setTextSelection(pos.pos)
        void insertImage(file)
        return true
      },
    },
    onUpdate() {
      onDirty(true)
      setError("")
    },
  })
  useLayoutEffect(() => {
    if (!snapshot || !editor) return
    snapshot.current = { from: draft.from, capture: () => capture(editor, draft) }
    return () => {
      snapshot.current = null
    }
  }, [editor, draft, snapshot])
  useEffect(() => {
    if (!editor) return
    editor.view.dom.setAttribute("aria-label", t("正文", "Message body"))
    editor.view.dom.dataset.hint = t("写下正文，或输入 / 插入内容…", "Write a message or type / to insert…")
    editor.setEditable(!busy, false)
  }, [editor, en, busy])
  useEffect(() => {
    if (active && !draft.to) to.current?.focus({ preventScroll: true })
  }, [active])
  useEffect(() => {
    if (!active) return
    function key(e: KeyboardEvent) {
      if (
        (e.metaKey || e.ctrlKey) &&
        e.key.toLowerCase() === "s" &&
        !document.querySelector("dialog[open]")
      ) {
        e.preventDefault()
        if (!busy && !saved) void save()
      }
    }
    window.addEventListener("keydown", key)
    return () => window.removeEventListener("keydown", key)
  })
  function change(updates: Partial<Letter>) {
    setDraft((prev) => ({ ...prev, ...updates }))
    onDirty(true)
    setError("")
  }
  async function insertImage(file: File) {
    if (!editor || busy) return
    const used =
      editor
        .getHTML()
        .match(/data:image\/[^;]+;base64,[^"]+/g)
        ?.reduce((sum, s) => sum + atob(s.split(",")[1]).length, 0) ?? 0
    if (!/^image\/(png|jpeg|webp|gif)$/.test(file.type) || used + file.size > 1024 * 1024) {
      setError(
        t(
          "请插入 PNG、JPEG、GIF 或 WebP 图片，正文图片合计不超过 1 MB。",
          "Use PNG, JPEG, GIF or WebP images, up to 1 MB in total.",
        ),
      )
      return
    }
    work("attach")
    try {
      const { data } = await readFile(file)
      if (!editor.isDestroyed)
        editor
          .chain()
          .focus()
          .setImage({ src: "data:" + file.type + ";base64," + data, alt: file.name })
          .run()
    } catch {
      setError(t("图片读取失败", "Couldn’t read this image."))
    } finally {
      work(null)
    }
  }
  function work(value: typeof working) {
    setWorking(value)
    onBusy(!!value)
  }
  async function attach(e: ChangeEvent<HTMLInputElement>) {
    const list = Array.from(e.currentTarget.files ?? [])
    e.currentTarget.value = ""
    if (!list.length) return
    if (
      list.length + files.length > 20 ||
      list.reduce((s, f) => s + f.size, 0) + files.reduce((s, f) => s + atob(f.data).length, 0) >
        5 * 1024 * 1024
    ) {
      setError(t("最多添加 20 个附件，合计不超过 5 MB。", "Attach up to 20 files, 5 MB total."))
      return
    }
    work("attach")
    try {
      change({ attachments: [...files, ...(await Promise.all(list.map(readFile)))] })
    } catch {
      setError(t("无法读取附件，请重试。", "Couldn’t read the attachment. Please try again."))
    } finally {
      work(null)
    }
  }
  function review() {
    if (!draft.to.trim()) {
      setError(t("请填写收件人邮箱地址", "Enter a recipient’s email address."))
      to.current?.focus()
      return
    }
    if (!draft.subject.trim()) {
      setError(t("请填写邮件主题", "Add a subject before sending."))
      return
    }
    setError("")
    setConfirm("send")
  }
  function confirmSend(button: HTMLButtonElement) {
    if (!editor || busy || !account || disconnected || submitted.current) return
    const { left, top, height } = button.getBoundingClientRect()
    try {
      const letter = currentLetter(editor, draft)
      const content = editor.getJSON()
      submitted.current = true
      onSend({ letter, content, demo: account.local, origin: { x: left + 28, y: top + height / 2 } })
    } catch (e) {
      submitted.current = false
      setConfirm(null)
      setError(getError(e))
    }
  }
  async function save(close = false) {
    if (!editor || busy || !account) return
    if (saved) {
      if (close) onClose("drafts", warning)
      return
    }
    work("save")
    setError("")
    setWarning("")
    try {
      const letter = currentLetter(editor, draft)
      const receipt = await writeLetter(letter, false)
      const note = feedback(receipt.warning, en)
      onDirty(false)
      onSaved(draft.id, draft.from)
      setDraft({ ...letter, id: receipt.id })
      setWarning(note)
      await session.refresh()
      if (close) onClose("drafts", note || t("已保存至草稿箱", "Saved to Drafts"))
    } catch (e) {
      setError(getError(e))
    } finally {
      work(null)
      setConfirm(null)
    }
  }
  return (
    <section className="manual" hidden={!active} aria-label={t("新邮件", "New mail")}>
      <div className="manual-heading">
        <h1>
          {reviewSend
            ? t("发送前核对", "Review email")
            : draft.id
              ? t("编辑草稿", "Edit draft")
              : t("新邮件", "New message")}
        </h1>
        {saved && (
          <span role="status">
            <Check size={15} />
            {t("已保存", "Saved")}
          </span>
        )}
        <div className="spacer" />
        <Button
          size="sm"
          variant="ghost"
          disabled={busy}
          onClick={() => (dirty ? setConfirm("discard") : onClose("chat", ""))}
        >
          <X size={15} />
          {t("关闭", "Close")}
        </Button>
      </div>
      <Surface className="mail-paper">
        <div className="address-row">
          <span>{t("发件人", "From")}</span>
          <Sender
            disabled={busy}
            session={{
              ...session,
              account: account ?? { ...session.account, email: draft.from },
              select(email) {
                if (email === draft.from) return
                change({ from: email, id: undefined })
                if (draft.id)
                  setWarning(
                    t(
                      "改用其他邮箱后将另存为新草稿，原件保留。",
                      "A new copy will be saved in this account. The original stays in Drafts.",
                    ),
                  )
              },
            }}
          />
        </div>
        <div className="address-row">
          <label htmlFor="to">{t("收件人", "To")}</label>
          <input
            ref={to}
            autoComplete="off"
            id="to"
            list="recipients"
            value={draft.to}
            disabled={busy}
            placeholder={t("填写邮箱地址，多个地址用逗号分隔", "Add recipients, separated by commas")}
            onChange={(e) => change({ to: e.target.value })}
          />
          {account && (
            <datalist id="recipients">
              {directory.contacts.map((c) => (
                <option key={c.email} value={c.email}>
                  {c.name}
                </option>
              ))}
            </datalist>
          )}
          <IconButton
            size="sm"
            variant="ghost"
            aria-label={chooseContacts}
            title={chooseContacts}
            aria-haspopup="dialog"
            disabled={busy || !account}
            onClick={() => setPicking(true)}
          >
            <BookUser size={17} />
          </IconButton>
          <button
            type="button"
            disabled={busy}
            className="copy-toggle"
            aria-expanded={cc}
            onClick={() => setCc(!cc)}
          >
            {cc ? t("收起", "Hide") : t("抄送 / 密送", "Cc / Bcc")}
          </button>
        </div>
        {cc &&
          (["cc", "bcc"] as const).map((key) => (
            <div className="address-row" key={key}>
              <label htmlFor={key}>{key === "cc" ? t("抄送", "Cc") : t("密送", "Bcc")}</label>
              <input
                id={key}
                disabled={busy}
                list="recipients"
                value={draft[key] ?? ""}
                onChange={(e) => change({ [key]: e.target.value })}
              />
            </div>
          ))}
        <div className="address-row">
          <label htmlFor="subject">{t("主题", "Subject")}</label>
          <input
            id="subject"
            disabled={busy}
            maxLength={250}
            placeholder={t("邮件主题", "Add a subject")}
            value={draft.subject}
            onChange={(e) => change({ subject: e.target.value })}
          />
        </div>
        {editor && active && (
          <EditorTools
            editor={editor}
            subject={draft.subject}
            session={session}
            busy={busy}
            image={insertImage}
          />
        )}
        <Surface finish="inset" className="manual-well">
          <EditorContent editor={editor} />
        </Surface>
        {files.length > 0 && (
          <div className="attachments">
            {files.map((file, i) => (
              <span key={i}>
                <FileText size={15} />
                <span>{file.name}</span>
                <button
                  title={t("移除附件", "Remove attachment")}
                  aria-label={t("移除附件 ", "Remove attachment ") + file.name}
                  disabled={busy}
                  onClick={() => change({ attachments: files.filter((_, j) => i !== j) })}
                >
                  <X size={14} />
                </button>
              </span>
            ))}
          </div>
        )}
        {error && <p role="alert">{error}</p>}
        {warning && (
          <p className="send-warning" role="status">
            {warning}
          </p>
        )}
        {!account && (
          <p role="alert">
            {t("原邮箱已移除，请重新选择发件人。", "Account removed. Choose another sender.")}
          </p>
        )}
        {disconnected && (
          <button className="send-warning" onClick={() => session.settings("accounts")}>
            <Settings2 size={15} />
            {t("配置 SMTP 后即可发送", "Configure SMTP to send mail")}
          </button>
        )}
        <div className="manual-actions">
          <input type="file" ref={fileInput} hidden multiple onChange={attach} />
          <Button
            size="sm"
            variant="ghost"
            title={t("添加附件（合计 5 MB）", "Attach files (5 MB total)")}
            aria-label={t("添加附件", "Attach files")}
            disabled={busy}
            loading={working === "attach"}
            onClick={() => fileInput.current?.click()}
          >
            <Paperclip size={17} />
            <span>{t("附件", "Attach")}</span>
          </Button>
          <div className="spacer" />
          <Button
            variant="ghost"
            className="save-close"
            disabled={busy || !account}
            onClick={() => void save(true)}
          >
            <ArrowLeft size={15} />
            {t("保存并关闭", "Save & close")}
          </Button>
          <Button
            disabled={busy || !account || saved}
            loading={working === "save"}
            onClick={() => void save()}
          >
            {t("保存草稿", "Save draft")}
          </Button>
          <Button variant="primary" disabled={busy || !account || disconnected} onClick={review}>
            <Send size={16} />
            {t("发送", "Send")}
          </Button>
        </div>
      </Surface>
      <p className="manual-note">
        <ShieldCheck size={14} />
        {reviewSend ? t("对话草稿 · ", "Chat draft · ") + sendNote : sendNote}
      </p>
      {picking && active && account && (
        <ContactPicker
          key={draft.from}
          title={chooseContacts}
          directory={directory}
          draft={draft}
          close={() => setPicking(false)}
          add={(field, value) => {
            change({ [field]: value })
            if (field !== "to") setCc(true)
            setPicking(false)
          }}
        />
      )}
      {confirm && (
        <Dialog
          open
          title={
            confirm === "send"
              ? account?.local
                ? t("模拟发送这封邮件？", "Simulate sending?")
                : t("确认发送邮件？", "Send this email?")
              : t("放弃未保存的修改？", "Discard unsaved changes?")
          }
          closeLabel={t("关闭", "Close")}
          onOpenChange={(v) => {
            if (!v && !busy) setConfirm(null)
          }}
        >
          {confirm === "send" ? (
            <>
              <dl className="send-check">
                <dt>{t("发件人", "From")}</dt>
                <dd>{draft.from}</dd>
                <dt>{t("收件人", "To")}</dt>
                <dd>{draft.to}</dd>
                {draft.cc && (
                  <>
                    <dt>{t("抄送", "Cc")}</dt>
                    <dd>{draft.cc}</dd>
                  </>
                )}
                {draft.bcc && (
                  <>
                    <dt>{t("密送", "Bcc")}</dt>
                    <dd>{draft.bcc}</dd>
                  </>
                )}
                <dt>{t("主题", "Subject")}</dt>
                <dd>{draft.subject}</dd>
                {files.length > 0 && (
                  <>
                    <dt>{t("附件", "Files")}</dt>
                    <dd>{files.map((f) => f.name).join(", ")}</dd>
                  </>
                )}
              </dl>
              {account?.local && (
                <p>
                  {t(
                    "这封邮件只会移到示例邮箱的「已发送」，不会发给收件人。",
                    "This moves the message to Sent in the demo mailbox. Nobody will receive it.",
                  )}
                </p>
              )}
            </>
          ) : (
            <p>{t("已保存的草稿不受影响。", "Previously saved drafts will be kept.")}</p>
          )}
          <div className="actions">
            <Button disabled={busy} onClick={() => setConfirm(null)}>
              {t("取消", "Cancel")}
            </Button>
            {confirm === "send" ? (
              <Button
                variant="primary"
                disabled={busy || !account || disconnected}
                onClick={(event) => confirmSend(event.currentTarget)}
              >
                <Send size={16} />
                {t("确认发送", "Confirm send")}
              </Button>
            ) : (
              <Button variant="danger" onClick={() => onClose("chat", "")}>
                <Trash2 size={16} />
                {t("放弃修改", "Discard changes")}
              </Button>
            )}
          </div>
        </Dialog>
      )}
    </section>
  )
}
