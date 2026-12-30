import "./reader-highlight.css"

export function clearQuote(root: HTMLElement) {
  const marks = root.querySelectorAll("mark.reader-highlight")
  for (const mark of marks) mark.replaceWith(...mark.childNodes)
  if (marks.length) root.normalize()
}

const block =
  /^(article|section|header|footer|div|p|br|hr|h[1-6]|center|pre|blockquote|ol|ul|li|dl|dt|dd|table|caption|tr|td|th|figure|figcaption)$/

// The reader owns a sanitized DOM, sometimes in a separate window. Keep the
// original elements (especially links) intact even when a quote spans them.
export function highlightQuote(root: HTMLElement, quote: string): boolean {
  clearQuote(root)
  const nodes: { text: Text; offset: number }[] = []
  let raw = ""
  function collect(parent: Element) {
    for (const node of parent.childNodes) {
      if (node.nodeType === Node.TEXT_NODE) {
        const text = node as Text
        nodes.push({ text, offset: raw.length })
        raw += text.data
      } else if (node.nodeType === Node.ELEMENT_NODE) {
        const el = node as HTMLElement
        const boundary = el.style.display ? el.style.display === "block" : block.test(el.localName)
        if (boundary) raw += "\n"
        collect(el)
        if (boundary) raw += "\n"
      }
    }
  }
  collect(root)

  // plainBody removes the first quote prefix when rendering a blockquote.
  if (!root.classList.contains("reader-formatted") && root.querySelector("blockquote"))
    quote = quote.replace(/^> ?/gm, "")
  const needle = quote.trim().replace(/\s+/g, " ")
  const content = raw.replace(/\s+/g, " ")
  let start = content.indexOf(needle)
  if (!needle || start < 0 || content.indexOf(needle, start + 1) >= 0) return false
  let end = start + needle.length
  // Translate the two offsets back to the original UTF-16 text nodes.
  for (const run of raw.matchAll(/\s{2,}/g)) {
    if (run.index >= end) break
    if (run.index < start) start += run[0].length - 1
    end += run[0].length - 1
  }

  let first: HTMLElement | undefined
  for (const { text, offset } of nodes) {
    if (offset >= end) break
    if (!text.length || offset + text.length <= start) continue
    const range = root.ownerDocument.createRange()
    range.setStart(text, Math.max(0, start - offset))
    range.setEnd(text, Math.min(text.length, end - offset))
    const mark = root.ownerDocument.createElement("mark")
    mark.className = "reader-highlight"
    range.surroundContents(mark)
    first ??= mark
  }
  if (!first) return false
  first.tabIndex = -1
  first.focus({ preventScroll: true })
  first.scrollIntoView({ block: "center", inline: "nearest" })
  return true
}
