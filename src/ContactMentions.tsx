import { useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent, type RefObject } from "react"
import { createPortal } from "react-dom"
import { Surface } from "@openvibekit/ceraui"
import { BookUser, CornerDownLeft, Star } from "lucide-react"
import { useLocale } from "./locale"
import { ContactAvatar } from "./ContactAvatar"
import { filterContacts, useContacts, type Contact } from "./contacts"
import type { Session } from "./api"
import "./contact-mentions.css"

// A Chinese word can immediately precede @. An email's ASCII local part cannot.
// Permit an inner @ so that a search can also include the address's domain.
const mention =
  /(?:^|[^\w.+@＠-])[@＠]([\p{L}\p{M}\p{N}._+'-]*(?:@[\w.-]*|(?: [\p{L}\p{M}\p{N}.'-]+){1,4})?)$/u

// A textarea doesn't expose the caret's DOM range. Mirror the current text
// briefly to locate the trigger, including wrapped lines and textarea scrolling.
function position(menu: HTMLElement, field: HTMLTextAreaElement, start: number) {
  const mirror = document.createElement("div")
  const style = getComputedStyle(field)
  Object.assign(mirror.style, {
    position: "fixed",
    visibility: "hidden",
    pointerEvents: "none",
    top: "0",
    left: "0",
    whiteSpace: "pre-wrap",
    overflowWrap: "break-word",
    padding: style.padding,
    width: field.clientWidth + "px",
    font: style.font,
    lineHeight: style.lineHeight,
    letterSpacing: style.letterSpacing,
    tabSize: style.tabSize,
  })
  const token = document.createElement("span")
  token.textContent = field.value.slice(start, field.selectionStart)
  mirror.append(field.value.slice(0, start), token, field.value.slice(field.selectionStart))
  document.body.append(mirror)
  const lines = token.getClientRects()
  const first = lines[0]
  const last = lines[lines.length - 1]
  mirror.remove()
  if (!last) return
  const box = field.getBoundingClientRect()
  const top = box.top + last.top - field.scrollTop
  const bottom = top + last.height
  const minY = Math.max(10, field.closest("main")!.getBoundingClientRect().top + 8)
  const below = innerHeight - bottom - 18
  const above = top - minY - 8
  const up = below < 290 && above > below
  const x = box.left + (first === last ? first.left : last.left) - field.scrollLeft - 12
  menu.style.left = Math.max(8, Math.min(x, innerWidth - menu.offsetWidth - 8)) + "px"
  menu.style.maxHeight = Math.max(0, Math.min(310, up ? above : below)) + "px"
  menu.style.top = (up ? top - menu.offsetHeight - 8 : bottom + 8) + "px"
  menu.style.visibility = bottom < box.top || top > box.bottom ? "hidden" : "visible"
}

export function useContactMentions(
  area: RefObject<HTMLTextAreaElement | null>,
  session: Session,
  owner: string,
  text: string,
  setText: (value: string) => void,
) {
  const { t } = useLocale()
  const id = useId()
  const menu = useRef<HTMLDivElement>(null)
  const composing = useRef(false)
  const [cursor, setCursor] = useState<number>()
  const [index, setIndex] = useState(0)
  const { contacts, loading, error } = useContacts(session, owner)
  const query = cursor == null ? undefined : mention.exec(text.slice(0, cursor))?.[1]
  const start = query == null ? -1 : cursor! - query.length - 1
  const matches = useMemo(() => (query == null ? [] : filterContacts(contacts, query)), [contacts, query])
  const current = index < matches.length ? index : 0
  const close = () => setCursor(undefined)
  function track(field: HTMLTextAreaElement) {
    if (composing.current || field.selectionStart !== field.selectionEnd) return close()
    setCursor(field.selectionStart)
    setIndex(0)
  }
  function choose(person: Contact) {
    const field = area.current
    if (!field || cursor == null || field.selectionStart !== cursor || field.selectionEnd !== cursor) return
    const suffix = text.slice(cursor)
    const insertion = person.email + (!suffix || /^[\w.-]/.test(suffix) ? " " : "")
    if (start + insertion.length + suffix.length > field.maxLength) return
    close()
    field.setRangeText(insertion, start, cursor, "end")
    setText(field.value)
  }
  function handleKey(e: KeyboardEvent<HTMLTextAreaElement>) {
    if (composing.current || e.nativeEvent.isComposing || e.keyCode === 229) return true
    if (query == null) return false
    if (e.key === "Escape") {
      e.preventDefault()
      e.stopPropagation()
      close()
      return true
    }
    if (e.shiftKey || e.metaKey || e.altKey || e.ctrlKey) return false
    if (matches.length && (e.key === "ArrowDown" || e.key === "ArrowUp")) {
      e.preventDefault()
      setIndex((current + (e.key === "ArrowDown" ? 1 : -1) + matches.length) % matches.length)
      return true
    }
    if (e.key === "Enter" || (matches.length && e.key === "Tab")) {
      e.preventDefault()
      if (matches[current]) choose(matches[current])
      else close()
      return true
    }
    return false
  }
  useLayoutEffect(() => {
    close()
  }, [owner])
  useLayoutEffect(() => {
    const panel = menu.current
    const field = area.current
    if (!panel || !field) return
    const place = () => position(panel, field, start)
    const scroll = (e: Event) => {
      if (!panel.contains(e.target as Node)) place()
    }
    place()
    const observer = new ResizeObserver(place)
    observer.observe(field)
    window.addEventListener("resize", place)
    document.addEventListener("scroll", scroll, true)
    return () => {
      observer.disconnect()
      window.removeEventListener("resize", place)
      document.removeEventListener("scroll", scroll, true)
    }
  }, [area, start, cursor, text, matches])
  useLayoutEffect(() => {
    menu.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" })
  }, [current, matches])
  const option = (i: number) => id + "-" + i
  const label = t("通讯录", "Contacts")
  return {
    handleKey,
    input: {
      "aria-autocomplete": "list" as const,
      "aria-controls": query != null ? id : undefined,
      "aria-activedescendant": matches.length ? option(current) : undefined,
      onBlur: close,
      onClick: (e: React.MouseEvent<HTMLTextAreaElement>) => track(e.currentTarget),
      onKeyUp: (e: KeyboardEvent<HTMLTextAreaElement>) => {
        if (["ArrowLeft", "ArrowRight", "Home", "End"].includes(e.key)) track(e.currentTarget)
      },
      onSelect: (e: React.SyntheticEvent<HTMLTextAreaElement>) => {
        if (e.currentTarget.selectionStart !== e.currentTarget.selectionEnd) close()
      },
      onChange: (e: React.ChangeEvent<HTMLTextAreaElement>) => {
        setText(e.currentTarget.value)
        track(e.currentTarget)
      },
      onCompositionStart: () => {
        composing.current = true
        close()
      },
      onCompositionEnd: (e: React.CompositionEvent<HTMLTextAreaElement>) => {
        composing.current = false
        track(e.currentTarget)
      },
    },
    menu:
      query != null &&
      area.current &&
      createPortal(
        <Surface ref={menu} className="ce-popup mentions" onMouseDown={(e) => e.preventDefault()}>
          <div className="mentions-head" aria-hidden="true">
            <BookUser size={14} />
            {label}
            <div className="spacer" />
            {!!matches.length && (
              <>
                <span>↑ ↓</span>
                {t("切换", "Navigate")}
                <CornerDownLeft size={12} />
                {t("选择", "Select")}
              </>
            )}
          </div>
          <div id={id} role="listbox" aria-label={label}>
            {matches.map((p, i) => (
              <div
                role="option"
                key={p.email}
                id={option(i)}
                aria-selected={i === current}
                onPointerMove={(e) => {
                  if (e.pointerType === "mouse") setIndex(i)
                }}
                onClick={() => choose(p)}
              >
                <ContactAvatar name={p.name} />
                <span className="mention-name">
                  <strong dir="auto">{p.name}</strong>
                  <bdi dir="ltr">{p.email}</bdi>
                </span>
                {p.favorite && <Star size={13} fill="currentColor" />}
                {(p.example || p.group) && <small>{p.example ? t("示例", "Demo") : p.group}</small>}
              </div>
            ))}
          </div>
          {!matches.length && (
            <p role="status">
              {error ||
                (loading
                  ? t("正在加载…", "Loading…")
                  : contacts.length
                    ? t("没有匹配的联系人", "No matching contacts")
                    : t("此邮箱暂无联系人", "No contacts in this account"))}
            </p>
          )}
        </Surface>,
        area.current.closest("[data-cera]") ?? document.body,
      ),
  }
}
