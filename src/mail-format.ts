import { mergeAttributes, type Editor } from "@tiptap/core"
import StarterKit from "@tiptap/starter-kit"
import { Markdown } from "@tiptap/markdown"
import { TableKit } from "@tiptap/extension-table"
import TaskItem from "@tiptap/extension-task-item"
import TaskList from "@tiptap/extension-task-list"
import Highlight from "@tiptap/extension-highlight"
import Image from "@tiptap/extension-image"
import Placeholder from "@tiptap/extension-placeholder"

const embedded = /^data:image\/(?:png|jpeg|gif|webp);base64,[A-Za-z0-9+/]+=*$/i

// An external image URL in pasted text or a reopened draft must never act as
// an automatic tracking request. Only render images embedded in the message.
const MailImage = Image.extend({
  parseHTML() {
    return [
      {
        tag: "img[src]",
        getAttrs: (element) => (embedded.test(element.getAttribute("src") ?? "") ? {} : false),
      },
    ]
  },
  renderHTML({ HTMLAttributes }) {
    if (!embedded.test(HTMLAttributes.src)) return ["span", {}, HTMLAttributes.alt || "[image]"]
    return ["img", mergeAttributes(this.options.HTMLAttributes, HTMLAttributes)]
  },
  renderMarkdown(node) {
    const alt = String(node.attrs?.alt || "image").replace(/[\[\]\r\n]/g, " ")
    return embedded.test(node.attrs?.src) ? "![" + alt + "](" + node.attrs?.src + ")" : alt
  },
}).configure({ allowBase64: true })

export const extensions = [
  StarterKit.configure({
    underline: false,
    heading: { levels: [1, 2, 3, 4, 5, 6] },
    link: { openOnClick: false, defaultProtocol: "https", autolink: true },
  }),
  Markdown,
  TableKit.configure({ table: { resizable: false } }),
  TaskList,
  TaskItem.configure({ nested: true }),
  Highlight,
  MailImage,
  Placeholder.configure({ placeholder: " " }),
]

export function isMarkdown(text: string) {
  return /^(?:#{1,6} |\x60{3}|> |[-*+] |\d+\. |\|.+\|)|\*\*[^*]+\*\*|\[[^\]]+\]\(https?:/m.test(text)
}

function paragraphs(text: string) {
  // A blank line is a paragraph break in a plain email. Keep individual
  // newlines as hard breaks so addresses and signatures keep their shape.
  return text.split(/\r?\n\r?\n/).map((p) => ({
    type: "paragraph",
    content: p
      .split(/\r?\n/)
      .flatMap((line, i) => [
        ...(i ? [{ type: "hardBreak" }] : []),
        ...(line ? [{ type: "text", text: line }] : []),
      ]),
  }))
}

export function initialBody(markdown: string | undefined, text: string) {
  if (markdown) return { content: markdown, contentType: "markdown" as const }
  // Keep the quoted original as literal text, even if it contains markup.
  const quoted =
    text.startsWith("\n\n> ") &&
    text
      .slice(2)
      .split("\n")
      .every((line) => line.startsWith("> "))
  const content = quoted
    ? [{ type: "paragraph" }, { type: "blockquote", content: paragraphs(text.slice(2).replace(/^> /gm, "")) }]
    : paragraphs(text)
  return { content: { type: "doc", content }, contentType: "json" as const }
}

// Mail clients do not load the editor stylesheet. Inline a small set of
// presentation rules, and turn interactive checkboxes into printable marks.
export function mailBody(editor: Editor) {
  const doc = new DOMParser().parseFromString(editor.getHTML(), "text/html")
  const css: Record<string, string> = {
    p: "margin:0 0 12px",
    h1: "font-size:26px",
    h2: "font-size:22px",
    h3: "font-size:18px",
    blockquote: "padding-left:14px;border-left:3px solid #d1cdc6;color:#625f5b",
    table: "border-collapse:collapse;width:100%;margin:12px 0",
    th: "background:#f1efeb",
    pre: "white-space:pre-wrap;background:#f4f2ee;padding:12px",
    img: "max-width:100%;height:auto",
    mark: "background:#ffedb0;color:#2e2b27",
    a: "color:#426590",
  }
  doc
    .querySelectorAll("input[type=checkbox]")
    .forEach((input) => input.replaceWith(input.hasAttribute("checked") ? "☑ " : "☐ "))
  doc.querySelectorAll("li[data-type=taskItem]").forEach((item) => {
    item.querySelector("label")?.remove()
    item.querySelector("p")?.prepend(item.getAttribute("data-checked") === "true" ? "☑ " : "☐ ")
  })
  doc
    .querySelectorAll("th,td")
    .forEach((cell) =>
      cell.setAttribute("style", "border:1px solid #d8d5cf;padding:6px 10px;text-align:left"),
    )
  doc.querySelectorAll<HTMLElement>("*").forEach((el) => {
    const style = css[el.localName]
    if (style) el.style.cssText += ";" + style
  })
  const html =
    '<div style="font-family:-apple-system,BlinkMacSystemFont,Segoe UI,sans-serif;font-size:15px;line-height:1.7">' +
    doc.body.innerHTML +
    "</div>"
  doc.querySelectorAll("a[href]").forEach((a) => {
    const address = a.getAttribute("href")
    if (address && a.textContent !== address) a.append(" (" + address + ")")
  })
  doc.querySelectorAll("br").forEach((br) => br.replaceWith("\n"))
  doc.querySelectorAll("img").forEach((img) => img.replaceWith("[" + (img.alt || "image") + "]"))
  doc.querySelectorAll("li").forEach((li, i) => {
    if (li.dataset.type !== "taskItem")
      li.prepend(li.parentElement?.localName === "ol" ? String(i + 1) + ". " : "• ")
  })
  doc.querySelectorAll("th,td").forEach((cell) => cell.append("\t"))
  doc
    .querySelectorAll("h1,h2,h3,h4,h5,h6,p,li,tr,pre,blockquote")
    .forEach((el) => el.append(el.closest("td,th") ? "" : el.closest("li") ? "\n" : "\n\n"))
  Array.from(doc.querySelectorAll("blockquote"))
    .reverse()
    .forEach((quote) => {
      quote.textContent = (quote.textContent ?? "").trimEnd().replace(/^/gm, "> ") + "\n\n"
    })
  const body = (doc.body.textContent ?? "").replace(/\n{3,}/g, "\n\n").trim()
  return { body, html, markdown: editor.getMarkdown() }
}
