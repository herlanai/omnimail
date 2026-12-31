// Only rebuild web links. A relative URL must never resolve against the app's
// own loopback server, and a sender cannot choose a different OS handler.
export function webURL(raw: string) {
  const authority = /^https?:\/\/([^/?#]+)/i.exec(raw)?.[1]
  if (
    !authority ||
    authority.includes("@") ||
    authority.endsWith(":") ||
    raw.length > 8192 ||
    /[\s\p{Cc}\p{Bidi_Control}\\<>"]/u.test(raw)
  )
    return
  try {
    const dest = new URL(raw)
    if (!dest.hostname || dest.username || dest.password || dest.port === "0" || dest.href.length > 8192)
      return
    return dest.href
  } catch {
    return
  }
}

function fragmentName(href: string) {
  if (!href.startsWith("#") || href.length > 1537) return
  try {
    const name = decodeURIComponent(href.slice(1))
    if (name && name.length <= 512 && !/\p{Cc}/u.test(name)) return name
  } catch {
    return
  }
}

export function readerLink(href: string) {
  const link = document.createElement("a")
  if (fragmentName(href)) {
    link.setAttribute("href", href)
    return link
  }
  const url = webURL(href)
  if (!url) return
  link.href = url
  link.title = url
  link.target = "_blank"
  link.rel = "noopener noreferrer nofollow"
  link.referrerPolicy = "no-referrer"
  return link
}

// The separate web reader imports a copy of the fragment into a different
// document. Delegate to its own body after cloning, including nested CTA text.
export function bindReaderLinks(body: HTMLElement, openExternal?: (url: string) => void) {
  function activate(event: MouseEvent) {
    const link = (event.target as Element)?.closest?.("a")
    const href = link?.getAttribute("href")
    if (!href || event.defaultPrevented || event.button > 1) return
    if (href.startsWith("#")) {
      event.preventDefault()
      const name = fragmentName(href)
      if (!name) return
      for (const target of body.querySelectorAll<HTMLElement>("[data-reader-anchor]")) {
        if (target.dataset.readerAnchor === name) {
          target.scrollIntoView({ block: "start" })
          break
        }
      }
    } else if (openExternal) {
      event.preventDefault()
      const url = webURL(href)
      if (event.isTrusted && url) openExternal(url)
    }
  }
  body.addEventListener("click", activate)
  body.addEventListener("auxclick", activate)
  return () => {
    body.removeEventListener("click", activate)
    body.removeEventListener("auxclick", activate)
  }
}

export function appendLinks(parent: HTMLElement | DocumentFragment, text: string, limit = 16000) {
  let count = 0
  let offset = 0
  for (const match of text.matchAll(/https?:\/\/[^\s<>"'\u0000-\u001f]+/gi)) {
    if (count >= limit) break
    const url = match[0].replace(/[.,;:!?)，。；：！？）]+$/u, "")
    const link = readerLink(url)
    if (!link) continue
    link.textContent = url
    link.className = "reader-url"
    parent.append(text.slice(offset, match.index), link)
    count++
    offset = match.index + url.length
  }
  parent.append(text.slice(offset))
  return count
}
