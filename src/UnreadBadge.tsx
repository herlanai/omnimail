import { useEffect, useState } from "react"
import { createPortal } from "react-dom"
import { MailCheck } from "lucide-react"
import { useLocale } from "./locale"

const releaseDistance = 48

type Drag = {
  pointer: number
  startX: number
  startY: number
  host: Element
  point?: { x: number; y: number; ready: boolean }
}

export function UnreadBadge({
  count,
  disabled,
  onDrag,
  onRead,
}: {
  count: number
  disabled: boolean
  onDrag: () => void
  onRead: () => void
}) {
  const { t } = useLocale()
  const [drag, setDrag] = useState<Drag>()
  const active = !!drag
  const point = drag?.point
  useEffect(() => {
    if (!active) return
    const cancel = () => setDrag(undefined)
    if (disabled) return cancel()
    function key(event: KeyboardEvent) {
      if (event.key !== "Escape") return
      event.preventDefault()
      event.stopPropagation()
      cancel()
    }
    window.addEventListener("keydown", key, true)
    window.addEventListener("blur", cancel)
    return () => {
      window.removeEventListener("keydown", key, true)
      window.removeEventListener("blur", cancel)
    }
  }, [active, disabled])

  return (
    <span
      className="count"
      data-kind="unread"
      data-pulled={!!point || undefined}
      aria-disabled={disabled || undefined}
      title={t(`${count} 封未读 · 拖动数字全部标为已读`, `${count} unread · Drag to mark all as read`)}
      onPointerDown={(e) => {
        if (disabled || !e.isPrimary || e.button !== 0 || e.ctrlKey) return
        // Keep custom folders' native reorder gesture off the badge.
        e.preventDefault()
        e.currentTarget.setPointerCapture(e.pointerId)
        setDrag({
          pointer: e.pointerId,
          startX: e.clientX,
          startY: e.clientY,
          host: e.currentTarget.closest("[data-cera]") ?? document.body,
        })
      }}
      onPointerMove={(e) => {
        if (!drag || drag.pointer !== e.pointerId) return
        const x = e.clientX,
          y = e.clientY
        const distance = Math.hypot(x - drag.startX, y - drag.startY)
        if (!point) {
          if (distance < 6) return
          onDrag()
        }
        setDrag({ ...drag, point: { x, y, ready: distance >= releaseDistance } })
      }}
      onPointerUp={(e) => {
        if (!drag || drag.pointer !== e.pointerId) return
        setDrag(undefined)
        if (
          point?.ready &&
          !disabled &&
          Math.hypot(e.clientX - drag.startX, e.clientY - drag.startY) >= releaseDistance
        )
          onRead()
      }}
      onPointerCancel={() => setDrag(undefined)}
      onLostPointerCapture={() => setDrag(undefined)}
    >
      {count}
      {drag &&
        point &&
        createPortal(
          <span
            aria-hidden="true"
            className="unread-drag"
            data-ready={point.ready}
            style={{ left: point.x, top: point.y }}
          >
            <span className="unread-token">{count}</span>
            <span
              className="unread-hint"
              style={{
                left: `clamp(108px, ${point.x}px, 100vw - 108px)`,
                top: point.y < 62 ? point.y + 22 : point.y - 55,
              }}
            >
              <MailCheck size={16} />
              {point.ready
                ? t("松开全部标为已读", "Release to mark all as read")
                : t("继续拖动", "Drag farther")}
            </span>
          </span>,
          drag.host,
        )}
    </span>
  )
}
