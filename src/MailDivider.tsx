import { useLayoutEffect, useRef, useState } from "react"
import { useLocale } from "./locale"

const initial = 318
const minimum = 256
const readerMinimum = 460

// Measure the actual mail area, which also changes when the sidebar toggles.
export function useMailSplit(savedWidth: number | undefined, saveWidth: (width: number) => void) {
  const pane = useRef<HTMLElement>(null)
  const [available, setAvailable] = useState(0)
  const [preferred, setPreferred] = useState(savedWidth || initial)
  useLayoutEffect(() => {
    const element = pane.current!
    const measure = () => setAvailable(element.clientWidth)
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    measure()
    return () => observer.disconnect()
  }, [])
  const max = Math.min(540, available - readerMinimum - 12)
  function resize(width: number, save = false) {
    const value = Math.max(minimum, Math.min(max, Math.round(width)))
    setPreferred(value)
    if (save && value !== (savedWidth || initial)) saveWidth(value)
  }
  return { pane, split: max >= minimum, width: Math.max(minimum, Math.min(preferred, max)), max, resize }
}

export function MailDivider({ width, max, resize }: ReturnType<typeof useMailSplit>) {
  const { t } = useLocale()
  const drag = useRef<{ x: number; width: number } | null>(null)
  return (
    <div
      role="separator"
      className="mail-divider"
      tabIndex={0}
      aria-label={t("调整邮件列表宽度", "Resize message list")}
      aria-orientation="vertical"
      aria-controls="mail-list-panel"
      aria-valuemin={minimum}
      aria-valuemax={max}
      aria-valuenow={width}
      title={t("拖动调整宽度，双击恢复默认", "Drag to resize, double-click to reset")}
      onPointerDown={(event) => {
        if (!event.isPrimary || event.button !== 0) return
        event.currentTarget.setPointerCapture(event.pointerId)
        drag.current = { x: event.clientX, width }
      }}
      onPointerMove={(event) => {
        if (drag.current && event.currentTarget.hasPointerCapture(event.pointerId))
          resize(drag.current.width + event.clientX - drag.current.x)
      }}
      onPointerUp={(event) => {
        if (drag.current && event.currentTarget.hasPointerCapture(event.pointerId))
          resize(drag.current.width + event.clientX - drag.current.x, true)
      }}
      onLostPointerCapture={() => {
        drag.current = null
      }}
      onDoubleClick={() => resize(initial, true)}
      onKeyDown={(event) => {
        const step = event.shiftKey ? 40 : 12
        const keys: Record<string, number> = {
          ArrowLeft: width - step,
          ArrowRight: width + step,
          Home: minimum,
          End: max,
          Enter: initial,
        }
        if (!Object.hasOwn(keys, event.key)) return
        event.preventDefault()
        resize(keys[event.key], true)
      }}
    />
  )
}
