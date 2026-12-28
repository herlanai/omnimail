import { useEffect, useMemo, useRef, useState } from "react"
import type { Editor } from "@tiptap/core"
import { BubbleMenu } from "@tiptap/react/menus"
import { Button, IconButton, Dialog, Input, Popover } from "@openvibekit/ceraui"
import {
  Bold,
  Italic,
  Highlighter,
  Strikethrough,
  Link,
  ImagePlus,
  List,
  ListOrdered,
  ListTodo,
  Code,
  CodeXml,
  Table2,
  Sparkles,
  Undo2,
  Redo2,
  TextQuote,
  ChevronDown,
  Minus,
  Plus,
  Type,
  Heading1,
  Heading2,
  Heading3,
} from "lucide-react"
import { useLocale } from "./locale"
import type { Session } from "./api"
import { WritingAssist } from "./WritingAssist"
import { mailQuote } from "./mail-format"

type Props = {
  editor: Editor
  subject: string
  session: Session
  busy: boolean
  image: (file: File) => void
}

const bubbleOptions = { placement: "top", offset: 9 } as const
const levels = [1, 2, 3, 4, 5, 6] as const
export function EditorTools({ editor, subject, session, busy, image }: Props) {
  const { t } = useLocale()
  const { doc, selection } = editor.state
  const quote = useMemo(() => mailQuote(doc, subject), [doc, subject])
  const label =
    selection.empty && quote?.empty && quote.original ? t("AI 回复", "AI reply") : t("AI 写作", "AI writing")
  const [url, setUrl] = useState<string | null>(null)
  const [assist, setAssist] = useState(false)
  const [slash, setSlash] = useState<{ from: number; to: number; x: number; y: number; q: string }>()
  const [cursor, setCursor] = useState(0)
  const menu = useRef<HTMLDivElement>(null)
  const pick = useRef<HTMLInputElement>(null)
  const inline = [
    {
      title: t("加粗", "Bold"),
      icon: Bold,
      mark: "bold",
      run: () => editor.chain().focus().toggleBold().run(),
    },
    {
      title: t("斜体", "Italic"),
      icon: Italic,
      mark: "italic",
      run: () => editor.chain().focus().toggleItalic().run(),
    },
    {
      title: t("删除线", "Strikethrough"),
      icon: Strikethrough,
      mark: "strike",
      run: () => editor.chain().focus().toggleStrike().run(),
    },
    {
      title: t("高亮", "Highlight"),
      icon: Highlighter,
      mark: "highlight",
      run: () => editor.chain().focus().toggleHighlight().run(),
    },
    {
      title: t("行内代码", "Inline code"),
      icon: Code,
      mark: "code",
      run: () => editor.chain().focus().toggleCode().run(),
    },
    {
      title: t("链接", "Link"),
      icon: Link,
      mark: "link",
      run: () => setUrl(editor.getAttributes("link").href || ""),
    },
  ]
  const paragraphs = [
    {
      title: t("正文段落", "Paragraph"),
      key: "p",
      icon: Type,
      run: () => editor.chain().focus().setParagraph().run(),
    },
    ...levels.map((level, i) => ({
      title: t(level + " 级标题", "Heading " + level),
      key: "h" + level,
      icon: [Heading1, Heading2, Heading3][i] ?? Type,
      run: () => editor.chain().focus().setHeading({ level }).run(),
    })),
  ]
  const blocks = [
    {
      title: t("无序列表", "Bullet list"),
      key: "bullet",
      icon: List,
      run: () => editor.chain().focus().toggleBulletList().run(),
    },
    {
      title: t("编号列表", "Numbered list"),
      key: "ordered",
      icon: ListOrdered,
      run: () => editor.chain().focus().toggleOrderedList().run(),
    },
    {
      title: t("任务列表", "Task list"),
      key: "tasks todo",
      icon: ListTodo,
      run: () => editor.chain().focus().toggleTaskList().run(),
    },
    {
      title: t("引用", "Quote"),
      key: "quote",
      icon: TextQuote,
      run: () => editor.chain().focus().toggleBlockquote().run(),
    },
    {
      title: t("代码块", "Code block"),
      key: "code",
      icon: CodeXml,
      run: () => editor.chain().focus().toggleCodeBlock().run(),
    },
    {
      title: t("表格", "Table"),
      key: "table",
      icon: Table2,
      run: () => editor.chain().focus().insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run(),
    },
    {
      title: t("分隔线", "Divider"),
      key: "hr divider",
      icon: Minus,
      run: () => editor.chain().focus().setHorizontalRule().run(),
    },
    { title: t("插入图片", "Insert image"), key: "image", icon: ImagePlus, run: () => pick.current?.click() },
  ]
  const table = [
    {
      title: t("下方插行", "Add row"),
      key: "row",
      icon: Plus,
      run: () => editor.chain().focus().addRowAfter().run(),
    },
    {
      title: t("右侧插列", "Add column"),
      key: "col",
      icon: Plus,
      run: () => editor.chain().focus().addColumnAfter().run(),
    },
    {
      title: t("删除行", "Delete row"),
      key: "delete row",
      icon: Minus,
      run: () => editor.chain().focus().deleteRow().run(),
    },
    {
      title: t("删除列", "Delete column"),
      key: "delete column",
      icon: Minus,
      run: () => editor.chain().focus().deleteColumn().run(),
    },
    {
      title: t("删除表格", "Delete table"),
      key: "delete",
      icon: Minus,
      run: () => editor.chain().focus().deleteTable().run(),
    },
  ]
  const choices = [...paragraphs, ...blocks].filter((a) =>
    (a.title + " " + a.key).toLowerCase().includes(slash?.q ?? ""),
  )
  function insert(action: (typeof choices)[number]) {
    if (slash) editor.chain().focus().deleteRange({ from: slash.from, to: slash.to }).run()
    setSlash(undefined)
    action.run()
  }
  useEffect(() => {
    if (busy) return
    const dismiss = () => setSlash(undefined)
    const update = () => {
      const { from, to, $from } = editor.state.selection
      const text = $from.parent.textBetween(0, $from.parentOffset)
      if (
        !editor.isFocused ||
        from !== to ||
        $from.parent.type.name !== "paragraph" ||
        !/^\/[^/\s]{0,24}$/.test(text)
      ) {
        dismiss()
        return
      }
      const pos = editor.view.coordsAtPos(from)
      setSlash({
        from: from - text.length,
        to,
        x: Math.min(innerWidth - 220, Math.max(12, pos.left)),
        y: pos.bottom + 260 > innerHeight ? Math.max(12, pos.top - 244) : pos.bottom + 6,
        q: text.slice(1).toLowerCase(),
      })
      setCursor(0)
    }
    editor.on("update", update).on("selectionUpdate", update).on("blur", dismiss)
    const scroll = (e: Event) => {
      if (!menu.current?.contains(e.target as Node)) dismiss()
    }
    document.addEventListener("scroll", scroll, true)
    return () => {
      editor.off("update", update).off("selectionUpdate", update).off("blur", dismiss)
      document.removeEventListener("scroll", scroll, true)
    }
  }, [editor, busy])
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      if (e.isComposing || !editor.isFocused || busy) return
      if (e.key.toLowerCase() === "k" && (e.metaKey || e.ctrlKey))
        setUrl(editor.getAttributes("link").href || "")
      else if (slash && e.key === "Escape") setSlash(undefined)
      else if (slash && choices.length && e.key === "Enter") insert(choices[cursor] ?? choices[0])
      else if (slash && choices.length && (e.key === "ArrowDown" || e.key === "ArrowUp")) {
        const i = (cursor + (e.key === "ArrowDown" ? 1 : -1) + choices.length) % choices.length
        setCursor(i)
        menu.current?.children[i]?.scrollIntoView({ block: "nearest" })
      } else return
      e.preventDefault()
      e.stopPropagation()
    }
    document.addEventListener("keydown", key, true)
    return () => document.removeEventListener("keydown", key, true)
  })
  const renderInline = () =>
    inline.map(({ icon: Icon, title, mark, run }) => (
      <IconButton
        key={mark}
        title={title}
        aria-label={title}
        aria-pressed={editor.isActive(mark)}
        variant="ghost"
        size="sm"
        disabled={busy}
        onMouseDown={(e) => e.preventDefault()}
        onClick={run}
      >
        <Icon size={16} />
      </IconButton>
    ))
  function dropdown(label: string, trigger: React.ReactNode, items: typeof choices) {
    return (
      <Popover
        align="start"
        className="editor-menu"
        triggerProps={{ "aria-label": label, disabled: busy, variant: "ghost", size: "sm" }}
        trigger={trigger}
      >
        {(close) =>
          items.map(({ key, title, icon: Icon, run }) => (
            <button
              key={key}
              className="menu-option"
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => {
                close()
                run()
              }}
            >
              <Icon size={16} />
              {title}
            </button>
          ))
        }
      </Popover>
    )
  }
  const link = url?.trim() || ""
  const valid = !link || /^(?:https?:\/\/|mailto:|#)\S+$/i.test(link)
  function saveLink(value: string) {
    const chain = editor.chain().focus().extendMarkRange("link")
    if (!value) chain.unsetLink().run()
    else if (editor.state.selection.empty && !editor.isActive("link"))
      chain
        .insertContent({ type: "text", text: value, marks: [{ type: "link", attrs: { href: value } }] })
        .run()
    else chain.setLink({ href: value }).run()
    setUrl(null)
  }
  return (
    <>
      <div className="manual-tools" role="toolbar" aria-label={t("正文格式", "Formatting")}>
        <div className="tool-group history-tools">
          <IconButton
            size="sm"
            variant="ghost"
            title={t("撤销", "Undo")}
            aria-label={t("撤销", "Undo")}
            disabled={busy || !editor.can().undo()}
            onClick={() => editor.chain().focus().undo().run()}
          >
            <Undo2 size={16} />
          </IconButton>
          <IconButton
            size="sm"
            variant="ghost"
            title={t("重做", "Redo")}
            aria-label={t("重做", "Redo")}
            disabled={busy || !editor.can().redo()}
            onClick={() => editor.chain().focus().redo().run()}
          >
            <Redo2 size={16} />
          </IconButton>
        </div>
        {dropdown(
          t("段落样式", "Paragraph style"),
          <>
            {editor.isActive("heading") ? "H" + editor.getAttributes("heading").level : t("正文", "Text")}
            <ChevronDown size={13} />
          </>,
          paragraphs,
        )}
        <div className="tool-group format-tools">{renderInline()}</div>
        {dropdown(
          t("插入", "Insert"),
          <>
            <Plus size={15} />
            <span>{t("插入", "Insert")}</span>
            <ChevronDown size={12} />
          </>,
          blocks,
        )}
        {editor.isActive("table") &&
          dropdown(
            t("编辑表格", "Edit table"),
            <>
              <Table2 size={16} />
              <ChevronDown size={12} />
            </>,
            table,
          )}
        <input
          type="file"
          accept="image/png,image/jpeg,image/gif,image/webp"
          ref={pick}
          hidden
          onChange={(e) => {
            const file = e.target.files?.[0]
            e.target.value = ""
            if (file) image(file)
          }}
        />
        <div className="spacer" />
        <Button
          size="sm"
          className="writing-button"
          aria-label={label}
          title={label}
          disabled={busy}
          onClick={() => setAssist(true)}
        >
          <Sparkles size={15} />
          <span>{label}</span>
        </Button>
      </div>
      {!busy && url === null && !assist && (
        <BubbleMenu editor={editor} className="floating-format" options={bubbleOptions}>
          {renderInline()}
        </BubbleMenu>
      )}
      {slash && !!choices.length && (
        <div
          ref={menu}
          className="slash-menu"
          role="listbox"
          aria-label={t("快速插入", "Quick insert")}
          style={{ top: slash.y, left: slash.x }}
        >
          {choices.map((action, i) => (
            <button
              key={action.key}
              role="option"
              aria-selected={cursor === i}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => insert(action)}
            >
              <action.icon size={16} />
              {action.title}
            </button>
          ))}
        </div>
      )}
      {url !== null && (
        <Dialog
          open
          title={t("编辑链接", "Edit link")}
          closeLabel={t("关闭", "Close")}
          onOpenChange={(open) => {
            if (!open) setUrl(null)
          }}
        >
          <form
            className="form-stack"
            onSubmit={(e) => {
              e.preventDefault()
              if (valid) saveLink(link)
            }}
          >
            <Input
              aria-label={t("链接地址", "URL")}
              data-ce-autofocus=""
              value={url}
              onValueChange={setUrl}
              placeholder="https://"
            />
            {!valid && (
              <p role="alert">
                {t("请使用 https://、http://、mailto: 或 # 链接。", "Use https://, http://, mailto: or #.")}
              </p>
            )}
            <div className="actions">
              {editor.isActive("link") && (
                <Button onClick={() => saveLink("")}>{t("移除链接", "Remove link")}</Button>
              )}
              <Button type="submit" variant="primary" disabled={!valid || !link}>
                {t("应用", "Apply")}
              </Button>
            </div>
          </form>
        </Dialog>
      )}
      {assist && (
        <WritingAssist editor={editor} quote={quote} session={session} close={() => setAssist(false)} />
      )}
    </>
  )
}
