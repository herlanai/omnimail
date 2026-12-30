import { useEffect, useState } from "react"
import { call, getError, type Session, type State } from "./api"

export type Contact = NonNullable<State["contacts"]>[number]

const empty: Contact[] = []
const byName = new Intl.Collator("zh-CN", { sensitivity: "base" })

// An alert may open another mailbox without changing the preferred sender.
// The editor can also change its sender independently of the rest of the app.
export function useContacts(session: Session, owner: string) {
  const { state } = session
  const primary = state.prefs.email === owner
  const [version, setVersion] = useState(0)
  const [book, setBook] = useState<{ owner: string; contacts: Contact[]; error: string }>()
  useEffect(() => {
    setBook(undefined)
    if (primary) return
    let active = true
    void call("contact.list", { owner }).then(
      ({ contacts }) => {
        if (active) setBook({ owner, contacts: contacts ?? empty, error: "" })
      },
      (e) => {
        if (active) setBook({ owner, contacts: empty, error: getError(e) })
      },
    )
    return () => {
      active = false
    }
  }, [owner, primary, version, state.prefs])
  const other = book?.owner === owner ? book : undefined
  return {
    contacts: (primary ? state.contacts : other?.contacts) ?? empty,
    loading: !primary && !other,
    error: primary ? "" : (other?.error ?? ""),
    reload: () => {
      if (primary) void session.refresh()
      else setVersion((value) => value + 1)
    },
  }
}

export function filterContacts(contacts: Contact[], query: string) {
  const term = query.trim().toLowerCase()
  return contacts
    .filter(
      (c) =>
        !term || [c.name, c.email, c.group, c.company, c.phone].some((s) => s?.toLowerCase().includes(term)),
    )
    .sort(
      (a, b) =>
        Number(!!b.favorite) - Number(!!a.favorite) ||
        Number(a.example) - Number(b.example) ||
        byName.compare(a.name, b.name),
    )
}
