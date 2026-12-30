import type { State } from "./api"

export type Contact = NonNullable<State["contacts"]>[number]

const empty: Contact[] = []
const byName = new Intl.Collator("zh-CN", { sensitivity: "base" })

export function contactList(state: State) {
  return state.contacts ?? empty
}

export function hasContact(state: State, email: string) {
  const key = email.toLowerCase()
  return contactList(state).some((p) => p.email.toLowerCase() === key)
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
