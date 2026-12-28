import { useMemo } from "react"
import { useLocale } from "./locale"
import "./reader-html.css"

const tags = new Set(
  "article section header footer div p span br hr h1 h2 h3 h4 h5 h6 b strong i em s strike del u small mark sub sup center abbr pre code kbd blockquote ol ul li dl dt dd table caption thead tbody tfoot tr td th figure figcaption".split(
    " ",
  ),
)
const drop = new Set(
  "script style title noscript template iframe object embed form button textarea input select audio video canvas".split(
    " ",
  ),
)

export function imageType(data: string) {
  if (data.startsWith("iVBORw0KGgo")) return "png"
  if (data.startsWith("/9j/")) return "jpeg"
  if (/^R0lGOD[ld]h/.test(data)) return "gif"
  if (/^UklGR.{6}XRUJQ/.test(data)) return "webp"
}

// Older cached fragments have no role attributes. Inspect only this table's
// own rows so a real data table inside a newsletter keeps its headings.
function layoutTable(table: HTMLTableElement) {
  const role = table.getAttribute("role")?.toLowerCase()
  if (role === "presentation" || role === "none") return true
  if (role === "table" || table.caption || table.tHead) return false
  const rows = Array.from(table.rows)
  if (rows.some((row) => row.querySelector(":scope > th"))) return false
  return (
    !!table.querySelector("table") ||
    rows.every((row) => row.cells.length <= 1) ||
    (rows.length === 1 && !!table.closest("td"))
  )
}

// v0.2.8 stripped the hidden styles but kept the preview text. Only remove
// a standalone leading copy that is repeated in the newsletter itself.
function removeRepeatedPreview(fragment: DocumentFragment) {
  const layout = fragment.querySelector(".reader-layout")
  if (!layout) return
  const range = document.createRange()
  range.selectNodeContents(fragment)
  range.setEndBefore(layout)
  const before = range.cloneContents()
  if (before.querySelector("img, table, h1, h2, h3, ul, ol, blockquote")) return
  const normalize = (text: string) =>
    text
      .replace(/[\u200b-\u200d\u2060\ufeff]/gu, "")
      .replace(/\s+/gu, " ")
      .trim()
  const lead = normalize(before.textContent ?? "")
  if (
    lead.length >= 20 &&
    lead.length <= 512 &&
    normalize((layout.textContent ?? "").slice(0, 4096)).includes(lead)
  )
    range.deleteContents()
}

const layoutParts = new Set(["table", "thead", "tbody", "tfoot", "tr", "td", "th", "caption"])

// The server sends a cleaned, read-only fragment. Parse it in an inert template,
// then build fresh elements. No source nodes, selectors, events or URLs enter the UI.
export function formattedBody(source: string | undefined, dark: boolean) {
  if (!source || source.length > 2 * 1024 * 1024) return null
  const template = document.createElement("template")
  template.innerHTML = source
  const fragment = document.createDocumentFragment()
  let remaining = 16000
  function render(parent: ParentNode, into: HTMLElement | DocumentFragment, depth: number, inLayout = false) {
    if (depth > 64) return false
    for (const node of parent.childNodes) {
      if (--remaining < 0) return false
      if (node.nodeType === Node.TEXT_NODE) {
        into.append(node.textContent ?? "")
        continue
      }
      if (!(node instanceof HTMLElement)) continue
      const tag = node.localName
      const style = node.style
      if (
        drop.has(tag) ||
        node.hidden ||
        style.display === "none" ||
        style.visibility === "hidden" ||
        style.opacity === "0" ||
        (style.maxHeight === "0px" && style.overflowY === "hidden")
      )
        continue
      if (tag === "img") {
        const src = node.getAttribute("src") || ""
        const alt = node.getAttribute("alt") || ""
        const match = /^data:image\/(png|jpeg|gif|webp);base64,([A-Za-z0-9+/]+={0,2})$/.exec(src)
        if (match && imageType(match[2]) === match[1]) {
          const img = document.createElement("img")
          img.src = src
          img.alt = alt
          img.decoding = "async"
          img.referrerPolicy = "no-referrer"
          const width = Number(node.getAttribute("width"))
          if (width > 0 && width <= 2000) img.width = width
          into.append(img)
        } else if (alt) into.append(alt)
        continue
      }
      if (!tags.has(tag)) {
        if (!render(node, into, depth + 1, inLayout)) return false
        continue
      }
      const layout = tag === "table" ? layoutTable(node as HTMLTableElement) : inLayout
      const part = layout && layoutParts.has(tag)
      const el = document.createElement(part ? "div" : tag)
      if (part) {
        if (tag === "table") el.className = "reader-layout"
        if (tag === "tr") el.className = "reader-layout-row"
        if (tag === "td" || tag === "th") el.className = "reader-layout-cell"
      }
      if (node.dir === "rtl" || node.dir === "ltr" || node.dir === "auto") el.dir = node.dir
      if (!layout && (tag === "td" || tag === "th")) {
        for (const attr of ["rowspan", "colspan"]) {
          const n = Number(node.getAttribute(attr))
          if (Number.isInteger(n) && n > 1 && n <= 64) el.setAttribute(attr, String(n))
        }
      }
      if (!dark) {
        const color = /^(?:[a-z]+|#[a-f\d]{3,8}|rgba?\([\d., %/]+\))$/i
        if (color.test(style.color)) el.style.color = style.color
        if (color.test(style.backgroundColor)) el.style.backgroundColor = style.backgroundColor
      }
      if (/^(left|right|center|justify|start|end)$/.test(style.textAlign))
        el.style.textAlign = style.textAlign
      if (/^(normal|bold|[1-9]00)$/.test(style.fontWeight)) el.style.fontWeight = style.fontWeight
      if (style.fontStyle === "italic") el.style.fontStyle = "italic"
      if (/^(top|middle|bottom|baseline|sub|super)$/.test(style.verticalAlign))
        el.style.verticalAlign = style.verticalAlign
      if (/^(sans-serif|serif|monospace)$/.test(style.fontFamily)) el.style.fontFamily = style.fontFamily
      if (/^(pre-wrap|pre-line|pre)$/.test(style.whiteSpace)) el.style.whiteSpace = "pre-wrap"
      // Structural wrappers must not stack four sets of desktop gutters
      // around the same article. Keep bounded spacing on the content itself.
      const shell =
        part &&
        (tag !== "td" || (node.childElementCount === 1 && node.firstElementChild?.localName === "table"))
      for (const property of ["margin", "padding", "borderRadius"] as const) {
        const value = style[property]
        if (!/^\d{1,2}px(?: \d{1,2}px){0,3}$/.test(value)) continue
        if (property === "borderRadius") el.style.borderRadius = value
        else if (!shell)
          el.style[property] = value.replace(
            /\d+px/g,
            (size) => `min(${Math.min(22, parseInt(size))}px, 4cqi)`,
          )
      }
      if (/^(underline|line-through)$/.test(style.textDecorationLine))
        el.style.textDecorationLine = style.textDecorationLine
      if (/^\d{1,2}px$/.test(style.fontSize)) {
        const size = parseInt(style.fontSize)
        if (size >= 22) {
          el.style.fontSize = "clamp(18px, 3.4cqi, 22px)"
          el.style.lineHeight = "1.35"
        } else el.style.fontSize = Math.max(12, Math.min(16, size)) + "px"
      }
      if (!render(node, el, depth + 1, layout)) return false
      if (tag === "table" && !layout) {
        const scroller = document.createElement("div")
        scroller.className = "reader-table"
        scroller.append(el)
        into.append(scroller)
      } else into.append(el)
    }
    return true
  }
  if (!render(template.content, fragment, 0)) return null
  removeRepeatedPreview(fragment)
  return fragment.textContent?.trim() || fragment.querySelector("img") ? fragment : null
}

function appendLinks(parent: HTMLElement, text: string) {
  let offset = 0
  for (const match of text.matchAll(/https?:\/\/[^\s<>"'\u0000-\u001f]+/gi)) {
    if (match[0].length > 2048 || /[\\\u202a-\u202e\u2066-\u2069]/.test(match[0])) continue
    const url = match[0].replace(/[.,;:!?)，。；：！？）]+$/u, "")
    try {
      const dest = new URL(url)
      if (dest.username || dest.password) continue
      const link = document.createElement("a")
      link.href = dest.href
      link.textContent = url
      link.target = "_blank"
      link.rel = "noopener noreferrer nofollow"
      link.referrerPolicy = "no-referrer"
      parent.append(text.slice(offset, match.index), link)
      offset = match.index + url.length
    } catch {
      // Malformed URLs stay literal.
    }
  }
  parent.append(text.slice(offset))
}

export function plainBody(text: string) {
  const fragment = document.createDocumentFragment()
  const paragraphs = text.replace(/\r\n?/g, "\n").split(/\n[ \t]*\n+/)
  if (paragraphs.length > 2000 || text.length > 256 * 1024) {
    fragment.append(text)
    return fragment
  }
  for (const paragraph of paragraphs) {
    const quote = paragraph.startsWith(">") && paragraph.split("\n").every((line) => line.startsWith(">"))
    const el = document.createElement(quote ? "blockquote" : "p")
    el.dir = "auto"
    appendLinks(el, quote ? paragraph.replace(/^> ?/gm, "") : paragraph)
    fragment.append(el)
  }
  return fragment
}

export function ReaderBody({ rich, text }: { rich: DocumentFragment | null; text: string }) {
  const { t } = useLocale()
  const fallback = text || t("（没有可显示的纯文本内容）", "(No plain text to display)")
  const mount = useMemo(() => {
    const fragment = rich || plainBody(fallback)
    return (el: HTMLElement | null) => {
      if (el) el.replaceChildren(fragment.cloneNode(true))
    }
  }, [rich, fallback])
  return (
    <article
      ref={mount}
      aria-label={t("邮件正文", "Message body")}
      className={"message-body reader-body" + (rich ? " reader-formatted" : "")}
    />
  )
}
