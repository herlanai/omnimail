import { useLayoutEffect, useRef, type KeyboardEvent, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { Surface } from "@openvibekit/ceraui"
import type { LucideIcon } from "lucide-react"
import "./context-menu.css"

export type MenuTarget = {
  id: string
  x: number
  y: number
  row: HTMLButtonElement
  keyboard: boolean
  toggle?: boolean
}

export function ContextMenu({
  target,
  close,
  label,
  children,
}: {
  target: MenuTarget
  close: () => void
  label: string
  children: ReactNode
}) {
  const menu = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const panel = menu.current!
    const { offsetWidth: width, offsetHeight: height } = panel
    const { x, y } = target
    const left = Math.max(8, x + width + 16 <= innerWidth ? x : x - width)
    const top = Math.max(8, Math.min(y, innerHeight - height - 24))
    panel.style.left = left + "px"
    panel.style.top = top + "px"
    panel.style.transformOrigin = `${x - left}px ${y - top}px`
    const focus = target.keyboard
      ? (panel.querySelector<HTMLButtonElement>("button:not(:disabled)") ?? panel)
      : panel
    focus.focus({ preventScroll: true })
    function outside(e: Event) {
      if (
        e.target instanceof Node &&
        (panel.contains(e.target) || (target.toggle && target.row.contains(e.target)))
      )
        return
      close()
    }
    // Scroll and resize events queued before the right click may arrive
    // after the menu opens. Only dismiss when its anchor actually moves.
    const anchor = target.row.getBoundingClientRect()
    const viewport = { width: innerWidth, height: innerHeight }
    function moved() {
      const row = target.row.getBoundingClientRect()
      if (
        row.top !== anchor.top ||
        row.left !== anchor.left ||
        innerWidth !== viewport.width ||
        innerHeight !== viewport.height
      )
        close()
    }
    document.addEventListener("pointerdown", outside, true)
    document.addEventListener("focusin", outside, true)
    document.addEventListener("scroll", moved, true)
    window.addEventListener("blur", close)
    window.addEventListener("resize", moved)
    return () => {
      document.removeEventListener("pointerdown", outside, true)
      document.removeEventListener("focusin", outside, true)
      document.removeEventListener("scroll", moved, true)
      window.removeEventListener("blur", close)
      window.removeEventListener("resize", moved)
    }
  }, [target, close])
  function key(e: KeyboardEvent<HTMLDivElement>) {
    if (e.key === "Escape" || e.key === "Tab") {
      if (e.key === "Escape") {
        e.preventDefault()
        e.stopPropagation()
      }
      target.row.focus({ preventScroll: true })
      close()
      return
    }
    const items = Array.from(menu.current!.querySelectorAll<HTMLButtonElement>("button:not(:disabled)"))
    if (!items.length) return
    const index = items.findIndex((item) => item === document.activeElement)
    let next: number
    switch (e.key) {
      case "ArrowDown":
        next = (index + 1) % items.length
        break
      case "ArrowUp":
        next = index <= 0 ? items.length - 1 : index - 1
        break
      case "Home":
        next = 0
        break
      case "End":
        next = items.length - 1
        break
      default:
        return
    }
    e.preventDefault()
    items[next].focus()
  }
  // WebKit can paint scrolling mail rows over a popover nested in the sidebar.
  // Keep CeraUI's theme, but mount the popup outside both scroll containers.
  return createPortal(
    <Surface
      className="ce-popup mail-menu mail-context"
      ref={menu}
      role="menu"
      tabIndex={-1}
      aria-label={label}
      onKeyDown={key}
      onContextMenu={(e) => e.preventDefault()}
    >
      {children}
    </Surface>,
    target.row.closest("[data-cera]") ?? document.body,
  )
}

export function MenuItem({
  icon: Icon,
  label,
  hint,
  disabled,
  danger,
  choose,
}: {
  icon: LucideIcon
  label: string
  hint?: string
  disabled?: boolean
  danger?: boolean
  choose: () => void
}) {
  return (
    <button
      type="button"
      role="menuitem"
      className="menu-option"
      data-destructive={danger || undefined}
      tabIndex={-1}
      disabled={disabled}
      onPointerMove={(event) => {
        if (!disabled && event.pointerType === "mouse" && event.currentTarget !== document.activeElement)
          event.currentTarget.focus({ preventScroll: true })
      }}
      onClick={choose}
    >
      <Icon size={16} aria-hidden="true" />
      <span>{label}</span>
      {hint && <small aria-hidden="true">{hint}</small>}
    </button>
  )
}
