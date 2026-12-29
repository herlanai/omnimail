import { call, type Letter, type Message } from "./api"
import { isInboxView, type Folder } from "./folders"

export type MailAction =
  | "read"
  | "unread"
  | "star"
  | "unstar"
  | "pin"
  | "unpin"
  | "promotions"
  | "subscriptions"
  | "inbox"
  | "trash"
  | "junk"

export function destinations(folder: Folder) {
  const category = isInboxView(folder)
  return {
    move: category,
    promotions: category && folder !== "promotions",
    subscriptions: category && folder !== "subscriptions",
    inbox: folder === "junk" || folder === "trash" || (category && folder !== "inbox"),
    junk: category || folder === "starred",
    trash: folder !== "trash",
  }
}

export type ComposeAction = "reply" | "replyAll" | "forward" | "edit"

export function messageLetter(
  m: Message,
  email: string,
  action: ComposeAction,
  en: boolean,
  suggestion = "",
): Letter {
  if (action === "edit") {
    const { id, to, cc, bcc, subject, body, markdown, attachments } = m
    return { from: email, id, to, cc, bcc, subject, body, markdown, attachments }
  }
  const forward = action === "forward"
  const outgoing = m.folder === "sent" || m.from.toLowerCase() === email.toLowerCase()
  let to = forward ? "" : outgoing ? m.to : m.from
  let cc: string | undefined
  if (action === "replyAll") {
    // Received headers are normalized to comma-separated addresses by the
    // mailbox parsers. Never include Bcc, our own address or a duplicate.
    const seen = new Set([email.toLowerCase()])
    const unique = (addresses: string) =>
      addresses
        .split(/[,;，；]/)
        .map((s) => s.trim())
        .filter((address) => {
          const key = (address.match(/<([^>]+)>/)?.[1] ?? address).trim().toLowerCase()
          if (!key || seen.has(key)) return false
          seen.add(key)
          return true
        })
        .join(", ")
    to = unique(to)
    cc = unique([outgoing ? "" : m.to, m.cc].filter(Boolean).join(", "))
    if (!to) {
      to = cc
      cc = ""
    }
  }
  const date = new Date(m.date).toLocaleString(en ? "en" : "zh-CN", {
    dateStyle: "medium",
    timeStyle: "short",
  })
  const subject = m.subject || (en ? "No subject" : "无主题")
  const caption = forward ? (en ? "Forwarded message" : "转发邮件") : en ? "Original message" : "原邮件"
  const original = [caption, m.from + " · " + date, subject, "", m.body || m.preview]
    .join("\n")
    .split("\n")
    .map((line) => "> " + line)
    .join("\n")
  return {
    from: email,
    to,
    cc,
    subject: (forward ? /^(fwd?|转发)[:：]/i : /^(re|回复)[:：]/i).test(subject)
      ? subject
      : (forward ? "Fwd: " : "Re: ") + subject,
    body: suggestion + "\n\n" + original,
    attachments: forward ? m.attachments : undefined,
  }
}

export async function exportMessage(email: string, folder: Folder, id: string) {
  const { key, done } = await call("mail.export", { email, folder, id })
  if (!key) return done
  const parts: Uint8Array<ArrayBuffer>[] = []
  let offset = 0
  while (true) {
    const part = await call("mail.download", { key, offset })
    if (!part.data) throw new Error("邮件传输已中断，请重新打开邮件或重试")
    const bytes = Uint8Array.from(atob(part.data), (c) => c.charCodeAt(0))
    parts.push(bytes)
    offset += bytes.length
    if (part.done) break
  }
  const link = document.createElement("a")
  link.href = URL.createObjectURL(new Blob(parts, { type: "message/rfc822" }))
  link.download = "OmniMail.eml"
  link.click()
  setTimeout(() => URL.revokeObjectURL(link.href), 30000)
  return true
}
