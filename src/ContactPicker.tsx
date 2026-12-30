import { useMemo, useState } from "react"
import { Button, Checkbox, Dialog, Input, SegmentedControl, Spinner, Surface } from "@openvibekit/ceraui"
import { Search, Star } from "lucide-react"
import type { Letter } from "./api"
import { filterContacts, type Contact, type useContacts } from "./contacts"
import { useLocale } from "./locale"

const fields = ["to", "cc", "bcc"] as const
type Field = (typeof fields)[number]

// Account for pasted display names as well as plain addresses. Never expose
// someone already on Bcc by adding them to another recipient field.
function recipients(draft: Letter) {
  const existing = new Map<string, Field>()
  for (const field of fields) {
    for (const part of (draft[field] ?? "").split(/[,，;；]/)) {
      const email = part.match(/<([^<>]+)>/)?.[1] ?? part.replace(/\s*\(.*\)\s*$/, "")
      if (email.trim()) existing.set(email.trim().toLowerCase(), field)
    }
  }
  return existing
}

export function ContactPicker({
  title,
  directory,
  draft,
  close,
  add,
}: {
  title: string
  directory: ReturnType<typeof useContacts>
  draft: Letter
  close: () => void
  add: (field: Field, value: string) => void
}) {
  const { t } = useLocale()
  const { contacts, loading, error, reload } = directory
  const [field, setField] = useState<Field>("to")
  const [query, setQuery] = useState("")
  const [selected, setSelected] = useState(new Set<string>())
  const labels = { to: t("收件人", "To"), cc: t("抄送", "Cc"), bcc: t("密送", "Bcc") }
  const existing = recipients(draft)
  const matches = useMemo(() => filterContacts(contacts, query), [contacts, query])
  // Keep selections across searches, but never add stale contact data.
  const available = useMemo(() => {
    const book = new Map<string, Contact>()
    for (const c of contacts) book.set(c.email.toLowerCase(), c)
    return book
  }, [contacts])
  const additions = [...selected].flatMap((key) => {
    const contact = available.get(key)
    return contact && !existing.has(key) ? [contact.email] : []
  })
  const prefix = (draft[field] ?? "").replace(/[,，;；\s]+$/, "")
  const value = [prefix, ...additions].filter(Boolean).join(", ")
  const recipientText = fields.map((key) => (key === field ? value : draft[key])).join("")
  const tooLong = new TextEncoder().encode(recipientText).length > 16384

  return (
    <Dialog
      open
      title={title}
      closeLabel={t("关闭", "Close")}
      className="recipient-picker"
      onOpenChange={(open) => {
        if (!open) close()
      }}
    >
      <bdi className="picker-owner">{draft.from}</bdi>
      <SegmentedControl
        aria-label={t("添加到", "Add to")}
        items={fields.map((value) => ({ value, label: labels[value] }))}
        value={field}
        onValueChange={(next) => setField(next as Field)}
      />
      <Input
        data-ce-autofocus=""
        type="search"
        aria-label={t("搜索联系人", "Search contacts")}
        placeholder={t("姓名、邮箱、分组或公司", "Name, email, group or company")}
        leading={<Search size={16} />}
        value={query}
        onValueChange={setQuery}
      />
      <Surface className="picker-list" finish="inset" aria-busy={loading}>
        {loading ? (
          <div className="picker-status" role="status">
            <Spinner />
            {t("正在加载联系人…", "Loading contacts…")}
          </div>
        ) : error ? (
          <div className="picker-status">
            <p role="alert">{error}</p>
            <Button size="sm" onClick={reload}>
              {t("重试", "Retry")}
            </Button>
          </div>
        ) : !matches.length ? (
          <p className="picker-status" role="status">
            {contacts.length
              ? t("没有匹配的联系人", "No matching contacts")
              : t("此邮箱暂无联系人", "No contacts in this account")}
          </p>
        ) : (
          matches.map((contact) => {
            const key = contact.email.toLowerCase()
            const current = existing.get(key)
            return (
              <label key={key}>
                <Checkbox
                  size="sm"
                  aria-label={contact.name + " " + contact.email}
                  checked={!!current || selected.has(key)}
                  disabled={!!current}
                  onCheckedChange={(checked) =>
                    setSelected((previous) => {
                      const next = new Set(previous)
                      if (checked) next.add(key)
                      else next.delete(key)
                      return next
                    })
                  }
                />
                <span>
                  <strong>
                    {contact.favorite && <Star size={12} fill="currentColor" />}
                    <bdi>{contact.name}</bdi>
                    {contact.example && <small>{t("示例", "Demo")}</small>}
                  </strong>
                  <bdi dir="ltr" title={contact.email}>
                    {contact.email}
                  </bdi>
                </span>
                <small>{current ? labels[current] : contact.group || contact.company}</small>
              </label>
            )
          })
        )}
      </Surface>
      {tooLong && (
        <p role="alert">
          {t("收件人列表过长，请减少地址。", "The recipient list is too long. Remove some addresses.")}
        </p>
      )}
      <div className="actions">
        <span role="status">{t(`已选 ${additions.length} 人`, `${additions.length} selected`)}</span>
        <Button onClick={close}>{t("取消", "Cancel")}</Button>
        <Button
          variant="primary"
          disabled={loading || !!error || tooLong || !additions.length}
          onClick={() => add(field, value)}
        >
          {t("添加", "Add")}
        </Button>
      </div>
    </Dialog>
  )
}
