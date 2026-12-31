import { useEffect, useMemo, useState, type ReactNode } from "react"
import { Dialog, Spinner } from "@openvibekit/ceraui"
import { readMessage, type Message, type Session } from "./api"
import { useLocale } from "./locale"
import { formattedBody, ReaderBody, ReaderMenu } from "./ReaderBody"
import { useReaderImages } from "./ReaderImages"
import type { Services } from "./services.gen"

export type EarlierMail = NonNullable<Services["mail.summarySources"]["output"]["messages"]>[number]
export type Summary = NonNullable<Message["aiSummary"]>
export type SummaryLink = NonNullable<Summary["links"]>[number]
type Source = NonNullable<SummaryLink["source"]>
export type ShowSource = (link: SummaryLink, trigger: HTMLButtonElement) => void

function uniqueIndex(text: string, part: string) {
  const start = text.indexOf(part)
  return part && start === text.lastIndexOf(part) ? start : -1
}

function normalized(text: string) {
  return text.replace(/\s+/g, " ").trim()
}

// Resolve response positions against the exact local selection, never against
// the mailbox order at click time. Retain only the target keys and evidence.
export function linkedSummary(
  result: Services["mail.writing"]["output"],
  body: string,
  included: EarlierMail[],
  cached: EarlierMail[],
): Summary {
  const text = result.body.trim()
  const links: SummaryLink[] = []
  for (const { phrase, quote, source } of result.citations ?? []) {
    const start = uniqueIndex(text, phrase)
    let target = included[source - 1]
    if (start < 0 || (source !== 0 && !target)) continue
    const original = target?.body ?? body
    const evidence = normalized(quote)
    if (uniqueIndex(normalized(original), evidence) < 0) continue
    // A single-message summary can still cite an earlier email quoted in
    // the current body. Resolve a unique original locally without sending it.
    let passage = quote
    if (
      source === 0 &&
      original.split("\n").some((line) => /^\s*>/.test(line) && normalized(line).includes(evidence))
    ) {
      const unquoted = quote.replace(/^>+ ?/gm, "")
      const matches = cached.filter((m) => uniqueIndex(normalized(m.body), normalized(unquoted)) >= 0)
      if (matches.length === 1) {
        target = matches[0]
        passage = unquoted
      }
    }
    const ref = target && {
      id: target.id,
      folder: target.folder,
      date: target.date,
      headerId: target.headerId,
      from: target.from,
    }
    links.push({ phrase, quote: passage, source: ref })
  }
  links.sort((a, b) => text.indexOf(a.phrase) - text.indexOf(b.phrase))
  return { text, links, count: included.length + 1 }
}

export function SummaryText({
  summary,
  onSource,
  disabled,
}: {
  summary: Summary
  onSource: ShowSource
  disabled?: boolean
}) {
  const { t } = useLocale()
  const { text, links } = summary
  const parts: ReactNode[] = []
  let offset = 0
  for (const link of links ?? []) {
    const start = text.indexOf(link.phrase)
    if (start < offset) continue
    const action = link.source ? t("查看来源邮件", "Open source email") : t("定位到原文", "Show in message")
    const hint = [action, link.source?.from, link.quote].filter(Boolean).join("\n")
    parts.push(
      text.slice(offset, start),
      <button
        type="button"
        key={start}
        className="summary-link"
        aria-description={action}
        aria-haspopup={link.source ? "dialog" : undefined}
        disabled={disabled}
        title={hint}
        onClick={(e) => onSource(link, e.currentTarget)}
      >
        {link.phrase}
      </button>,
    )
    offset = start + link.phrase.length
  }
  return (
    <>
      {parts}
      {text.slice(offset)}
    </>
  )
}

// Peek at the original email, including sources in a different folder, without
// losing the reader position or changing the source message's read flag.
export function SourceMail({
  source,
  quote,
  session,
  close,
}: {
  source: Source
  quote: string
  session: Session
  close: () => void
}) {
  const { t, en } = useLocale()
  const { email } = session.account
  const [message, setMessage] = useState<Message>()
  const [error, setError] = useState("")
  const [plain, setPlain] = useState(false)
  const { dark, reflow } = session.state.prefs
  const sourceHighlight = useMemo(() => ({ quote }), [quote])
  const rich = useMemo(
    () => (plain ? null : formattedBody(message?.richBody, dark, reflow)),
    [message, dark, reflow, plain],
  )
  const { article, imageItems } = useReaderImages({ email, folder: source.folder, id: source.id }, rich, en)
  useEffect(() => {
    let active = true
    const { folder, id, date, headerId } = source
    const unavailable = en
      ? "The original email is no longer available here. Refresh and regenerate the summary."
      : "此处已无法查看来源邮件，请刷新后重新生成摘要。"
    readMessage({ email, folder, id, cached: true, peek: true, bodyFirst: true }).then(
      (m) => {
        if (!active) return
        if (
          m?.id === id &&
          m.date === date &&
          m.headerId === headerId &&
          uniqueIndex(normalized(m.body), normalized(quote)) >= 0
        )
          setMessage(m)
        else setError(unavailable)
      },
      () => {
        if (active) setError(unavailable)
      },
    )
    return () => {
      active = false
    }
  }, [email, source, quote, en])
  return (
    <Dialog
      open
      title={t("来源邮件", "Source email")}
      closeLabel={t("返回摘要", "Back to summary")}
      className="source-mail"
      onOpenChange={(open) => {
        if (!open) close()
      }}
    >
      {error && <p role="alert">{error}</p>}
      {message ? (
        <>
          <header className="source-headers">
            <div className="source-title">
              <h2 dir="auto">{message.subject || t("无主题", "No subject")}</h2>
              {imageItems && <ReaderMenu>{imageItems}</ReaderMenu>}
            </div>
            <div>
              <bdi>{message.fromName || message.from}</bdi>
              {message.fromName && <bdi>{message.from}</bdi>}
              <time dateTime={message.date}>
                {new Date(message.date).toLocaleString(en ? "en" : "zh-CN", {
                  dateStyle: "medium",
                  timeStyle: "short",
                })}
              </time>
            </div>
            <span>
              {t("发给 ", "To ")}
              <bdi>{message.to}</bdi>
            </span>
          </header>
          <ReaderBody
            text={message.body}
            article={article}
            rich={rich}
            desktop={session.state.desktop}
            onError={setError}
            highlight={sourceHighlight}
            onPlain={setPlain}
          />
        </>
      ) : (
        !error && <Spinner />
      )}
    </Dialog>
  )
}
