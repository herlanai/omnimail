import { useLayoutEffect, useMemo, type ReactNode, type RefObject } from "react"
import { useLocale } from "./locale"
import { applyReaderStyles } from "./reader-styles"
import { appendLinks, bindReaderLinks, readerLink, webURL } from "./reader-links"
import { Popover } from "@openvibekit/ceraui"
import { Ellipsis } from "lucide-react"
import { isReaderImage } from "./ReaderImages"
import { call, getError } from "./api"
import { clearQuote, highlightQuote } from "./reader-highlight"
import "./reader-html.css"

const tags = new Set(
  "a article section header footer div p span br hr h1 h2 h3 h4 h5 h6 b strong i em s strike del u small mark sub sup center abbr pre code kbd blockquote ol ul li dl dt dd table caption colgroup col thead tbody tfoot tr td th figure figcaption".split(
    " ",
  ),
)
const drop = new Set(
  "script style title noscript template iframe object embed form button textarea input select audio video canvas".split(
    " ",
  ),
)

function hasContent(cell: HTMLTableCellElement) {
  return (
    cell.hasAttribute("data-reader-anchor") ||
    !!cell.querySelector("img, hr, .reader-table, [data-reader-anchor]") ||
    /[^\s\u200b-\u200d\u2060\ufeff]/u.test(cell.textContent ?? "")
  )
}

// Check only the source table's own headers. Nested data tables inside a
// newsletter still need their own grid, even when their parent is stacked.
function layoutTable(source: HTMLTableElement, table: HTMLTableElement, reflow: boolean) {
  const role = source.getAttribute("role")?.toLowerCase()
  const presentation = role === "presentation" || role === "none"
  if (role === "table" || (!presentation && (source.caption || source.tHead))) return false
  const rows = Array.from(source.rows)
  if (!presentation && rows.some((row) => row.querySelector(":scope > th"))) return false
  const layout =
    presentation ||
    !!source.querySelector("table") ||
    rows.every((row) => row.cells.length <= 1) ||
    (rows.length === 1 && !!source.closest("td"))
  return reflow ? reflowTable(table, layout) : layout
}

function reflowTable(table: HTMLTableElement, layout: boolean) {
  // Count occupied columns after rendering nested tables. A spacer row and
  // two empty gutters must not force newsletter text into a third of the pane.
  let first = Infinity,
    last = -1,
    spans = false
  const rows = Array.from(table.rows, (row) => {
    const cells = Array.from(row.cells)
    const filled = cells.map(hasContent)
    cells.forEach((cell, i) => {
      if (cell.colSpan > 1 || cell.rowSpan > 1) spans = true
      if (filled[i]) {
        first = Math.min(first, i)
        last = Math.max(last, i)
      }
    })
    return { row, cells, filled, visible: filled.includes(true) }
  })
  const width = rows[0]?.cells.length ?? 0
  const regular = !spans && rows.every(({ cells }) => cells.length === width)
  // Legacy newsletters can lack a role. Only infer a wrapper when all
  // content sits in the same column between two empty margins.
  if (!layout && !(regular && first === last && first > 0 && last < width - 1)) return false

  // Spans can shift cell indices. Preserve their grid, including blank slots.
  const aligned = spans
    ? rows.filter(({ cells }) => cells.length > 1).length >= 2 && rows.filter((r) => r.visible).length >= 2
    : first < last && rows.filter(({ cells, visible }) => visible && cells.length > 1).length >= 2
  table.classList.add(aligned ? "reader-columns" : "reader-stack")
  if (aligned && !regular) return true
  for (const { row, cells, filled, visible } of rows) {
    if (!visible) {
      row.remove()
      continue
    }
    cells.forEach((cell, i) => {
      if (aligned ? i < first || i > last : !filled[i]) cell.remove()
    })
  }
  return true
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

// The server sends a cleaned, read-only fragment. Parse it in an inert template,
// then build fresh elements. No source nodes, events or unvalidated URLs enter the UI.
export function formattedBody(source: string | undefined, dark: boolean, reflow = false) {
  if (!source || source.length > 2 * 1024 * 1024) return null
  const template = document.createElement("template")
  template.innerHTML = source
  const fragment = document.createDocumentFragment()
  let remaining = 16000
  let remoteCount = 0
  function render(parent: ParentNode, into: HTMLElement | DocumentFragment, depth: number) {
    if (depth > 64) return false
    for (const node of parent.childNodes) {
      if (--remaining < 0) return false
      if (node.nodeType === Node.TEXT_NODE) {
        const text = node.textContent ?? ""
        if (!node.parentElement?.closest("a, code, pre") && /https?:\/\//i.test(text))
          remaining -= appendLinks(into, text, remaining)
        else into.append(text)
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
        const remote = !src && node.dataset.readerImage
        if (isReaderImage(src) || (remote && remoteCount < 32 && webURL(remote))) {
          const img = document.createElement("img")
          if (remote) {
            remoteCount++
            img.dataset.readerImage = remote
          } else img.src = src
          img.alt = alt
          if (node.dataset.readerAnchor) img.dataset.readerAnchor = node.dataset.readerAnchor
          img.decoding = "async"
          img.referrerPolicy = "no-referrer"
          const width = Number(node.getAttribute("width"))
          if (width > 0 && width <= 2000) img.width = width
          if (!reflow) applyReaderStyles(node, img)
          into.append(img)
          if (remote && alt) {
            const fallback = document.createElement("span")
            fallback.className = "reader-image-alt"
            fallback.textContent = alt
            into.append(fallback)
          }
        } else if (alt) into.append(alt)
        continue
      }
      if (!tags.has(tag)) {
        if (!render(node, into, depth + 1)) return false
        continue
      }
      const el =
        tag === "a"
          ? (readerLink(node.getAttribute("href")?.trim() ?? "") ?? document.createElement("span"))
          : document.createElement(tag)
      const anchor = node.dataset.readerAnchor
      if (anchor && anchor.length <= 512) el.dataset.readerAnchor = anchor
      if (node.dir === "rtl" || node.dir === "ltr" || node.dir === "auto") el.dir = node.dir
      if (tag === "col" || tag === "colgroup") {
        const span = Number(node.getAttribute("span"))
        if (Number.isInteger(span) && span > 1 && span <= 64) el.setAttribute("span", String(span))
      }
      if (tag === "td" || tag === "th") {
        for (const attr of ["rowspan", "colspan"]) {
          const n = Number(node.getAttribute(attr))
          if (Number.isInteger(n) && n > 1 && n <= 64) el.setAttribute(attr, String(n))
        }
      }
      if (!render(node, el, depth + 1)) return false
      const layout = el instanceof HTMLTableElement && layoutTable(node as HTMLTableElement, el, reflow)
      if (layout) {
        el.classList.add("reader-layout")
        el.setAttribute("role", "presentation")
        for (const row of el.rows) {
          row.className = "reader-layout-row"
          for (const cell of row.cells) cell.className = "reader-layout-cell"
        }
      }
      if (!reflow) applyReaderStyles(node, el)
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
  // Colored HTML assumes the browser's light canvas unless a sender sets
  // its own colors. Do not invert one half of a foreground/background pair.
  const paper = document.createElement("div")
  paper.className = reflow ? "reader-reflow" : "reader-original"
  // Use the same defaults as plain text for basic HTML. A styled message
  // or a newsletter with layout tables keeps the sender's own typography.
  if (reflow || !fragment.querySelector("[style], .reader-layout")) paper.classList.add("reader-prose")
  if (!reflow && dark && fragment.querySelector('[style*="color:"]')) paper.classList.add("reader-paper")
  paper.append(fragment)
  fragment.append(paper)
  return fragment.textContent?.trim() || fragment.querySelector("img") ? fragment : null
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

export function ReaderBody({
  rich,
  article,
  text,
  desktop,
  onError,
  highlight,
  onPlain,
}: {
  rich: DocumentFragment | null
  article: RefObject<HTMLElement | null>
  text: string
  desktop: boolean
  onError: (message: string) => void
  highlight?: { quote: string }
  onPlain: (plain: boolean) => void
}) {
  const { t, en } = useLocale()
  const fallback = text || t("（没有可显示的纯文本内容）", "(No plain text to display)")
  const mount = useMemo(() => {
    const fragment = rich || plainBody(fallback)
    return (el: HTMLElement | null) => {
      if (!el) return
      article.current = el
      el.replaceChildren(fragment.cloneNode(true))
      return bindReaderLinks(
        el,
        desktop
          ? (url) => {
              onError("")
              void call("mail.openLink", { url }).catch((e) => onError(getError(e)))
            }
          : undefined,
      )
    }
  }, [rich, fallback, desktop, onError, article])
  useLayoutEffect(() => {
    const el = article.current
    if (!el || !highlight) return
    // Wait for the assistant dialog to restore focus before moving to the quote.
    const frame = requestAnimationFrame(() => {
      if (highlightQuote(el, highlight.quote)) return
      if (rich) onPlain(true)
      else
        onError(en ? "Couldn’t locate the exact passage in this message." : "无法在这封邮件中准确定位原文。")
    })
    return () => {
      cancelAnimationFrame(frame)
      clearQuote(el)
    }
  }, [highlight, mount, rich, en, onPlain, onError])
  return (
    <article
      ref={mount}
      aria-label={t("邮件正文", "Message body")}
      className={"message-body reader-body " + (rich ? "reader-formatted" : "reader-prose")}
    />
  )
}

export function ReaderMenu({
  disabled,
  children,
}: {
  disabled?: boolean
  children: (close: () => void) => ReactNode
}) {
  const { t } = useLocale()
  return (
    <Popover
      role="menu"
      align="end"
      className="mail-menu reader-menu"
      aria-label={t("邮件菜单", "Message menu")}
      triggerProps={{
        variant: "ghost",
        size: "sm",
        disabled,
        "aria-label": t("更多操作", "More actions"),
        title: t("更多操作", "More actions"),
      }}
      trigger={<Ellipsis size={19} />}
    >
      {children}
    </Popover>
  )
}
