import { useEffect, useId, useRef, useState } from "react"
import { Ellipsis, Image, ImageOff, RefreshCw } from "lucide-react"
import { MenuItem } from "./ContextMenu"
import { call } from "./api"
import type { Services } from "./services.gen"

export type ImageSource = Omit<Services["mail.image"]["input"], "url">

export function imageType(data: string) {
  if (data.startsWith("iVBORw0KGgo")) return "png"
  if (data.startsWith("/9j/")) return "jpeg"
  if (/^R0lGOD[ld]h/.test(data)) return "gif"
  if (/^UklGR.{6}XRUJQ/.test(data)) return "webp"
}

export function isReaderImage(src: string) {
  const match = /^data:image\/(png|jpeg|gif|webp);base64,([A-Za-z0-9+/]+={0,2})$/.exec(src)
  return !!match && imageType(match[2]) === match[1]
}

async function loadImages(
  article: HTMLElement,
  query: ImageSource,
  images: Map<string, string>,
  signal: AbortSignal,
) {
  const groups = new Map<string, HTMLImageElement[]>()
  for (const img of article.querySelectorAll<HTMLImageElement>("img[data-reader-image]")) {
    const url = img.dataset.readerImage!
    const group = groups.get(url)
    if (group) group.push(img)
    else groups.set(url, [img])
  }
  let remaining = 12 * 1024 * 1024
  for (const data of images.values()) remaining -= data.length
  let failed = 0
  const queue = groups.entries()
  async function worker() {
    for (const [url, targets] of queue) {
      if (signal.aborted) return
      try {
        let src = images.get(url)
        if (!src) {
          if (remaining <= 0) throw new Error()
          const { data } = await call("mail.image", { ...query, url }, signal)
          if (signal.aborted) return
          if (!data || !isReaderImage(data) || data.length > remaining) throw new Error()
          const probe = document.createElement("img")
          probe.src = data
          await probe.decode()
          if (signal.aborted) return
          if (data.length > remaining) throw new Error()
          remaining -= data.length
          images.set(url, data)
          src = data
        }
        for (const target of targets) target.src = src
      } catch {
        failed += targets.length
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(groups.size, 4) }, worker))
  return failed
}

const loading = { loading: true, failed: 0 }

// Each reader owns its visibility choice and cached images for one message.
// Reapplying a layout or switching to plain text must not undo a manual hide.
export function useReaderImages(
  { email, folder, id }: ImageSource,
  rich: DocumentFragment | null,
  en: boolean,
  body: HTMLElement | null = null,
) {
  const article = useRef(body)
  const [visible, setVisible] = useState(folder !== "drafts")
  const [progress, setProgress] = useState(loading)
  const [retry, setRetry] = useState(0)
  const cache = useRef(new Map<string, string>())
  const available = !!rich?.querySelector("img[data-reader-image]")

  useEffect(() => {
    const root = article.current
    if (!root || !available) return
    if (!visible) {
      root.querySelectorAll("img[data-reader-image]").forEach((img) => img.removeAttribute("src"))
      return
    }
    const controller = new AbortController()
    const { signal } = controller
    setProgress(loading)
    // Wait for the body to mount and skip any immediately discarded effect.
    queueMicrotask(async () => {
      if (signal.aborted) return
      const failed = await loadImages(root, { email, folder, id }, cache.current, signal)
      if (!signal.aborted) setProgress({ loading: false, failed })
    })
    return () => controller.abort()
  }, [email, folder, id, rich, available, visible, retry])

  function items(close: () => void) {
    return (
      <>
        <MenuItem
          icon={visible ? ImageOff : Image}
          label={visible ? (en ? "Hide images" : "隐藏图片") : en ? "Load images" : "加载图片"}
          hint={visible && progress.loading ? (en ? "Loading…" : "加载中…") : undefined}
          choose={() => {
            close()
            setVisible(!visible)
          }}
        />
        {visible && progress.failed > 0 && (
          <MenuItem
            icon={RefreshCw}
            label={en ? "Retry images" : "重试图片"}
            hint={en ? `${progress.failed} failed` : `${progress.failed} 张失败`}
            choose={() => {
              close()
              setRetry((n) => n + 1)
            }}
          />
        )}
      </>
    )
  }
  return { article, imageItems: available ? items : null }
}

// A web popup has a separate document. Keep its menu and focus in that window.
export function PreviewImageMenu({
  body,
  query,
  rich,
  en,
}: {
  body: HTMLElement
  query: ImageSource
  rich: DocumentFragment
  en: boolean
}) {
  const { imageItems } = useReaderImages(query, rich, en, body)
  const menu = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const id = useId()
  const more = en ? "More actions" : "更多操作"
  if (!imageItems) return null
  function close() {
    menu.current?.hidePopover()
    trigger.current?.focus({ preventScroll: true })
  }
  return (
    <>
      <button
        type="button"
        ref={trigger}
        aria-label={more}
        title={more}
        aria-haspopup="menu"
        popoverTarget={id}
      >
        <Ellipsis size={19} aria-hidden />
      </button>
      <div
        ref={menu}
        id={id}
        role="menu"
        popover="auto"
        aria-label={en ? "Message menu" : "邮件菜单"}
        onToggle={(event) => {
          const panel = event.currentTarget
          if (!panel.matches(":popover-open") || !trigger.current) return
          const rect = trigger.current.getBoundingClientRect()
          panel.style.left = Math.max(8, rect.right - panel.offsetWidth) + "px"
          panel.style.top = rect.bottom + 6 + "px"
          panel.querySelector("button")?.focus({ preventScroll: true })
        }}
        onKeyDown={(event) => {
          if (event.key === "Tab") return close()
          const buttons = event.currentTarget.querySelectorAll("button")
          if (event.key === "ArrowUp" || event.key === "ArrowDown") {
            event.preventDefault()
            const current = event.currentTarget.ownerDocument.activeElement
            const next = buttons[0] === current ? buttons.length - 1 : 0
            buttons[next]?.focus()
          }
        }}
      >
        {imageItems(close)}
      </div>
    </>
  )
}
