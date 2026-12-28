import { useEffect, useEffectEvent, useRef, useState } from "react"
import { Button, IconButton, Surface } from "@openvibekit/ceraui"
import type { JSONContent } from "@tiptap/react"
import { Check, CircleAlert, Send, X } from "lucide-react"
import { unconfirmedSend, writeLetter, type Letter } from "./api"
import { feedback } from "./feedback"
import { useLocale } from "./locale"
import mark from "../assets/mark.png"
import "./outbox.css"

export type Submission = {
  letter: Letter
  content: JSONContent
  demo: boolean
  origin: { x: number; y: number }
}

export type Delivery = Submission & {
  key: number
  phase: "sending" | "sent" | "failed" | "unknown"
  message: string
}

// Lives above the editor: leaving the compose screen never cancels a confirmed
// send. The editor snapshot stays in memory for recovery, not in browser storage.
export function useOutbox(onSent: (letter: Letter) => void) {
  const [items, setItems] = useState<Delivery[]>([])
  const sequence = useRef(0)

  function dismiss(key: number) {
    setItems((current) => current.filter((item) => item.key !== key))
  }
  function send(submission: Submission) {
    const key = ++sequence.current
    const next: Delivery = { ...submission, key, phase: "sending", message: "" }
    setItems((current) => [next, ...current])
    function finish(phase: Delivery["phase"], message: string) {
      setItems((current) => current.map((item) => (item.key === key ? { ...item, phase, message } : item)))
    }
    // Give React a chance to close the dialog before encoding large attachments.
    window.setTimeout(() => {
      void writeLetter(submission.letter, true).then(
        (receipt) => {
          finish("sent", receipt.warning)
          onSent(submission.letter)
        },
        (error: unknown) => {
          const message = error instanceof Error ? error.message : unconfirmedSend
          finish(message === unconfirmedSend ? "unknown" : "failed", message)
        },
      )
    }, 0)
  }
  return { items, send, dismiss }
}

function SendFlight({ origin: { x, y } }: Pick<Submission, "origin">) {
  const [done, setDone] = useState(false)
  if (done) return null
  const dx = window.innerWidth - x
  const path = `M ${x} ${y} C ${x - 54} ${y * 0.49} ${x + dx * 0.62} ${y * 0.85} ${window.innerWidth - 35} -50`
  return (
    <div className="send-flight" aria-hidden="true">
      <svg width="100%" height="100%">
        <path d={path} fill="none" pathLength={1} />
      </svg>
      <img src={mark} alt="" style={{ offsetPath: `path("${path}")` }} onAnimationEnd={() => setDone(true)} />
    </div>
  )
}

type Props = {
  item: Delivery
  busy: boolean
  edit: () => void
  dismiss: () => void
}

export function SendStatus({ item, busy, edit, dismiss }: Props) {
  const { t, en } = useLocale()
  const { phase, message, demo, letter } = item
  const close = useEffectEvent(dismiss)
  useEffect(() => {
    if (phase !== "sent" || message) return
    const timer = window.setTimeout(() => close(), 4400)
    return () => window.clearTimeout(timer)
  }, [phase, message])
  const recover = phase === "failed" || phase === "unknown"
  const title = {
    sending: t("正在发送…", "Sending…"),
    sent: demo
      ? t("已模拟发送，未对外发送", "Saved to demo Sent. Nothing was delivered.")
      : t("邮件已发送", "Message sent"),
    failed: t("发送失败", "Couldn’t send"),
    unknown: t("发送结果待核实", "Delivery unconfirmed"),
  }[phase]
  return (
    <>
      <SendFlight origin={item.origin} />
      <Surface className="send-status" data-phase={phase}>
        <span className="send-symbol" aria-hidden>
          {phase === "sending" ? (
            <Send size={16} />
          ) : message ? (
            <CircleAlert size={19} />
          ) : (
            <Check size={18} />
          )}
        </span>
        <div className="send-copy" role={recover ? "alert" : "status"} aria-atomic="true">
          <strong>{title}</strong>
          <small title={letter.subject}>{letter.subject}</small>
          {message && <p>{feedback(message, en)}</p>}
        </div>
        {recover ? (
          <Button size="sm" disabled={busy} onClick={edit}>
            {t("重新编辑", "Edit again")}
          </Button>
        ) : (
          phase === "sent" && (
            <IconButton
              size="sm"
              variant="ghost"
              aria-label={t("关闭发送提示", "Dismiss send status")}
              onClick={dismiss}
            >
              <X size={14} />
            </IconButton>
          )
        )}
      </Surface>
    </>
  )
}
