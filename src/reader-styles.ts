// Rebuild only local presentation values. Never transfer cssText, selectors,
// links, background images or other resource-loading properties to the page.
const color = /^(?:[a-z]+|#[a-f\d]{3,8}|rgba?\([\d., %/]+\))$/i
const length = /^(?:0|\d{1,4}(?:\.\d+)?(?:px|%))$/
const sides = ["Top", "Right", "Bottom", "Left"] as const

function dimension(value: string, attr: string | null) {
  if (!value && attr) value = /^\d+$/.test(attr) ? attr + "px" : attr
  if (value === "auto") return value
  if (!length.test(value) || parseFloat(value) > (value.endsWith("%") ? 100 : 2000)) return ""
  return value
}

export function applyReaderStyles(node: HTMLElement, el: HTMLElement) {
  if (!node.hasAttributes()) return
  const src = node.style
  const dest = el.style
  const bg = src.backgroundColor || node.getAttribute("bgcolor")
  if (bg && color.test(bg)) dest.backgroundColor = bg
  if (color.test(src.color)) dest.color = src.color
  if (/^(left|right|center|justify|start|end)$/.test(src.textAlign)) dest.textAlign = src.textAlign
  if (/^(top|middle|bottom|baseline|sub|super)$/.test(src.verticalAlign))
    dest.verticalAlign = src.verticalAlign
  if (/^(normal|bold|bolder|lighter|[1-9]\d{2})$/.test(src.fontWeight)) dest.fontWeight = src.fontWeight
  if (/^(normal|italic|oblique)$/.test(src.fontStyle)) dest.fontStyle = src.fontStyle
  if (/^[\p{L}\d ,'"_-]{1,240}$/u.test(src.fontFamily)) dest.fontFamily = src.fontFamily
  if (/^\d{1,2}(?:\.\d+)?(?:px|pt)$/.test(src.fontSize)) {
    const px = parseFloat(src.fontSize) * (src.fontSize.endsWith("pt") ? 4 / 3 : 1)
    if (px >= 8 && px <= 64) dest.fontSize = px > 24 ? `min(${px}px, max(24px, 25cqi - 60px))` : src.fontSize
  }
  if (/^(?:normal|[0-3](?:\.\d+)?(?:em)?|\d{1,2}(?:\.\d+)?px|\d{1,3}%)$/.test(src.lineHeight))
    dest.lineHeight = src.lineHeight
  if (/^-?\d(?:\.\d+)?(?:px|em)$/.test(src.letterSpacing)) dest.letterSpacing = src.letterSpacing
  if (/^(underline|line-through|none)$/.test(src.textDecorationLine))
    dest.textDecorationLine = src.textDecorationLine
  if (/^(pre-wrap|pre-line|pre)$/.test(src.whiteSpace)) dest.whiteSpace = "pre-wrap"
  if (
    /^(inline-block|block|inline)$/.test(src.display) &&
    !/^(?:table|t[hd]|tr|tbody|thead|tfoot)$/.test(node.localName)
  )
    dest.display = src.display

  const width = dimension(src.width, node.getAttribute("width"))
  if (width) dest.width = width
  const maxWidth = dimension(src.maxWidth, null)
  if (maxWidth && maxWidth !== "auto") dest.maxWidth = `min(100%, ${maxWidth})`
  const minWidth = dimension(src.minWidth, null)
  if (minWidth && minWidth !== "auto") dest.minWidth = `min(100%, ${minWidth})`
  if (node.localName !== "img") {
    const height = dimension(src.height, node.getAttribute("height"))
    if (height) dest.height = height
    const minHeight = dimension(src.minHeight, null)
    if (minHeight) dest.minHeight = minHeight
  }
  if (/^(fixed|auto)$/.test(src.tableLayout)) dest.tableLayout = src.tableLayout
  if (/^(collapse|separate)$/.test(src.borderCollapse)) dest.borderCollapse = src.borderCollapse
  if (/^\d{1,2}px(?: \d{1,2}px)?$/.test(src.borderSpacing)) dest.borderSpacing = src.borderSpacing
  if (/^\d{1,4}(?:px|%)(?: \d{1,4}(?:px|%)){0,3}$/.test(src.borderRadius))
    dest.borderRadius = src.borderRadius

  // A chain of single-cell tables can consume most of a narrow pane.
  // Limit only those repeated outer gutters, keeping real column insets.
  const shell =
    (el.classList.contains("reader-layout") && el.querySelector("table.reader-layout")) ||
    (node.localName === "td" &&
      el.childElementCount === 1 &&
      el.firstElementChild?.classList.contains("reader-layout") &&
      node.matches(":only-child"))
  const stacked = shell && (node.closest("table table") || node.querySelector("table table"))
  for (const side of sides) {
    const horizontal = side === "Left" || side === "Right"
    for (const property of ["margin", "padding"] as const) {
      const key = `${property}${side}` as const
      const value = src[key]
      if (value === "auto" && property === "margin") dest[key] = value
      if (!/^\d{1,2}(?:\.\d+)?px$/.test(value)) continue
      // Two nested table/cell pairs share the gutter outside a 620px column.
      // Giving each wrapper the full gutter would compound the inset.
      if (horizontal && stacked) dest[key] = `min(${value}, max(0.6cqi, (50cqi - 310px) / 4))`
      else if (horizontal && (node.localName === "div" || node.localName === "td"))
        dest[key] = `min(${value}, max(4.5cqi, 50cqi - 160px))`
      else dest[key] = value
    }
    const border = `border${side}` as const
    const line = src[`${border}Style`]
    const size = src[`${border}Width`]
    const ink = src[`${border}Color`]
    if (
      /^(none|solid|dashed|dotted|double)$/.test(line) &&
      (!size || /^\dpx$/.test(size)) &&
      (!ink || color.test(ink))
    )
      dest[border] = [size, line, ink].join(" ")
  }
}
