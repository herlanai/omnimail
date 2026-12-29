import { useLayoutEffect, useRef, type KeyboardEvent } from "react"
import { Surface } from "@openvibekit/ceraui"
import {
  Download,
  ExternalLink,
  Flag,
  FlagOff,
  Forward,
  Inbox,
  Mail,
  MailOpen,
  Megaphone,
  PenLine,
  Pin,
  PinOff,
  Reply,
  ReplyAll,
  Rss,
  ShieldAlert,
  Trash2,
} from "lucide-react"
import type { Message } from "./api"
import { useLocale } from "./locale"
import { destinations, type ComposeAction, type MailAction } from "./mail-actions"
import type { Folder } from "./MailPane"

export type MenuTarget = { id: string; x: number; y: number; row: HTMLButtonElement; keyboard: boolean }
export type MenuAction = MailAction | ComposeAction | "export" | "window"

// Share the menu row with the reader's CeraUI Popover. The list keeps its
// own trigger so a normal click still opens the message.
export function MailMenuItem({
  icon: Icon,
  label,
  hint,
  destructive,
  onSelect,
}: {
  icon: typeof Reply
  label: string
  hint?: string
  destructive?: boolean
  onSelect: () => void
}) {
  return (
    <button
      type="button"
      role="menuitem"
      className="menu-option"
      tabIndex={-1}
      data-destructive={destructive || undefined}
      onPointerMove={(event) => {
        if (event.pointerType === "mouse" && event.currentTarget !== document.activeElement)
          event.currentTarget.focus({ preventScroll: true })
      }}
      onClick={onSelect}
    >
      <Icon size={16} aria-hidden="true" />
      <span>{label}</span>
      {hint && <small aria-hidden="true">{hint}</small>}
    </button>
  )
}

export function MailContextMenu({
  target,
  message,
  folder,
  close,
  choose,
}: {
  target: MenuTarget
  message: Message
  folder: Folder
  close: () => void
  choose: (action: MenuAction) => void
}) {
  const { t } = useLocale()
  const menu = useRef<HTMLDivElement>(null)
  const moves = destinations(folder)
  useLayoutEffect(() => {
    const panel = menu.current!
    // OpenVibeKit's manual popover escapes the split pane's clipping while
    // inheriting its glaze. Measure before the popup animation scales it.
    if (panel.showPopover && !panel.matches(":popover-open")) panel.showPopover()
    const { offsetWidth: width, offsetHeight: height } = panel
    const { x, y } = target
    // Leave room for the bevel and the shadow below the panel.
    const left = Math.max(8, x + width + 16 <= innerWidth ? x : x - width)
    const top = Math.max(8, Math.min(y, innerHeight - height - 24))
    panel.style.left = left + "px"
    panel.style.top = top + "px"
    panel.style.transformOrigin = `${x - left}px ${y - top}px`
    const focus = target.keyboard ? panel.querySelector("button")! : panel
    focus.focus({ preventScroll: true })
    function outside(e: Event) {
      if (!(e.target instanceof Node && panel.contains(e.target))) close()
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
    const items = Array.from(menu.current!.querySelectorAll("button"))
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
  function item(action: MenuAction, Icon: typeof Reply, label: string, hint?: string) {
    return (
      <MailMenuItem
        icon={Icon}
        label={label}
        hint={hint}
        destructive={action === "trash"}
        onSelect={() => choose(action)}
      />
    )
  }
  return (
    <Surface
      className="ce-popup mail-menu mail-context"
      popover="manual"
      ref={menu}
      role="menu"
      tabIndex={-1}
      aria-label={t("邮件菜单", "Message menu")}
      onKeyDown={key}
      onContextMenu={(e) => e.preventDefault()}
    >
      {folder === "drafts" ? (
        item("edit", PenLine, t("编辑草稿", "Edit draft"))
      ) : (
        <>
          {item("reply", Reply, t("回复", "Reply"))}
          {item("replyAll", ReplyAll, t("回复全部", "Reply all"))}
          {item("forward", Forward, t("转发", "Forward"))}
        </>
      )}
      <hr />
      {message.pinned ? item("unpin", PinOff, t("取消置顶", "Unpin")) : item("pin", Pin, t("置顶", "Pin"))}
      {message.unread
        ? item("read", MailOpen, t("标为已读", "Mark as read"))
        : item("unread", Mail, t("标为未读", "Mark as unread"))}
      {message.starred
        ? item("unstar", FlagOff, t("取消红旗", "Unflag"))
        : item("star", Flag, t("标为红旗", "Flag"))}
      <hr />
      {moves.promotions && item("promotions", Megaphone, t("移入广告邮件", "Move to Promotions"))}
      {moves.subscriptions && item("subscriptions", Rss, t("移入订阅", "Move to Subscriptions"))}
      {moves.inbox && item("inbox", Inbox, t("移回普通收件箱", "Move to Inbox"))}
      {moves.junk && item("junk", ShieldAlert, t("这是垃圾邮件", "Mark as spam"))}
      {moves.trash && item("trash", Trash2, t("删除邮件", "Delete"), t("移入已删除", "Move to Trash"))}
      <hr />
      {item("export", Download, t("导出邮件", "Export message"), ".eml")}
      {item("window", ExternalLink, t("独立窗口打开", "Open in new window"))}
    </Surface>
  )
}
