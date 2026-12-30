import { useEffect, useId, useMemo, useState } from "react"
import {
  Button,
  Dialog,
  Field,
  IconButton,
  Input,
  SearchInput,
  SegmentedControl,
  Spinner,
  Switch,
} from "@openvibekit/ceraui"
import {
  ArrowLeft,
  BookUser,
  Building2,
  Check,
  ChevronDown,
  Copy,
  Mail,
  Pencil,
  Phone,
  Plus,
  Star,
  Tag,
  Trash2,
} from "lucide-react"
import { call, getError, type Session } from "./api"
import { filterContacts, useContacts, type Contact } from "./contacts"
import { useLocale } from "./locale"
import { ContactAvatar } from "./ContactAvatar"
import "./contact-book.css"

type Props = {
  session: Session
  owner: string
  sender?: Pick<Contact, "name" | "email">
  close: () => void
  write: (address: string) => void
}

function Profile({
  person: p,
  busy,
  edit,
  remove,
  star,
  write,
}: {
  person: Contact
  busy: boolean
  edit: () => void
  remove: () => void
  star: () => void
  write: () => void
}) {
  const { t } = useLocale()
  const [copied, setCopied] = useState(false)
  const [copyError, setCopyError] = useState(false)
  const favorite = p.favorite ? t("取消收藏 ", "Unfavorite ") : t("收藏联系人 ", "Favorite ")
  useEffect(() => {
    if (!copied) return
    const id = setTimeout(() => setCopied(false), 1600)
    return () => clearTimeout(id)
  }, [copied])
  return (
    <div className="book-profile">
      <ContactAvatar name={p.name} />
      <h2 dir="auto">{p.name}</h2>
      {p.example && <small>{t("示例联系人", "Demo contact")}</small>}
      <div className="book-tools">
        <Button
          variant="primary"
          disabled={busy}
          aria-label={t("写信给 ", "Write to ") + p.name}
          onClick={write}
        >
          <Mail size={16} />
          {t("写邮件", "Write email")}
        </Button>
        {!p.example && (
          <>
            <Button disabled={busy} aria-label={t("编辑联系人 ", "Edit contact ") + p.name} onClick={edit}>
              <Pencil size={15} />
              {t("编辑", "Edit")}
            </Button>
            <IconButton
              className="book-star"
              aria-pressed={!!p.favorite}
              disabled={busy}
              aria-label={favorite + p.name}
              title={favorite + p.name}
              onClick={star}
            >
              <Star size={17} />
            </IconButton>
            <IconButton
              className="book-remove"
              variant="ghost"
              disabled={busy}
              aria-label={t("删除联系人 ", "Delete contact ") + p.name}
              title={t("删除", "Delete")}
              onClick={remove}
            >
              <Trash2 size={16} />
            </IconButton>
          </>
        )}
      </div>
      <dl className="book-details">
        <div>
          <dt>
            <Mail size={16} />
            {t("邮箱地址", "Email address")}
          </dt>
          <dd dir="ltr">{p.email}</dd>
          <IconButton
            size="sm"
            variant="ghost"
            aria-label={t("复制邮箱地址", "Copy email address")}
            title={t("复制邮箱地址", "Copy email address")}
            onClick={async () => {
              try {
                await navigator.clipboard.writeText(p.email)
                setCopied(true)
                setCopyError(false)
              } catch {
                setCopyError(true)
              }
            }}
          >
            {copied ? <Check size={15} /> : <Copy size={15} />}
          </IconButton>
        </div>
        {p.phone && (
          <div>
            <dt>
              <Phone size={16} />
              {t("电话", "Phone")}
            </dt>
            <dd dir="ltr">{p.phone}</dd>
          </div>
        )}
        {p.company && (
          <div>
            <dt>
              <Building2 size={16} />
              {t("公司", "Company")}
            </dt>
            <dd dir="auto">{p.company}</dd>
          </div>
        )}
        {p.group && (
          <div>
            <dt>
              <Tag size={16} />
              {t("分组", "Group")}
            </dt>
            <dd dir="auto">{p.group}</dd>
          </div>
        )}
      </dl>
      {copyError && (
        <p role="alert">{t("请选中邮箱地址手动复制", "Select the address to copy it manually.")}</p>
      )}
    </div>
  )
}

type Edit = { draft: Contact; original?: Contact }

export default function ContactBook({ session, owner, sender, close, write }: Props) {
  const { t } = useLocale()
  const book = useContacts(session, owner)
  const { contacts } = book
  const [query, setQuery] = useState("")
  const [selection, setSelection] = useState(sender?.email)
  const [showDetail, setShowDetail] = useState(!!sender)
  const [group, setGroup] = useState("")
  const [favorites, setFavorites] = useState(false)
  const [editing, setEditing] = useState<Edit>()
  const [deleting, setDeleting] = useState<Contact>()
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState("")
  const groupsId = useId()
  const groups = useMemo(
    () => [...new Set(contacts.map((p) => p.group).filter((g): g is string => !!g))].sort(),
    [contacts],
  )
  const shown = useMemo(
    () =>
      filterContacts(contacts, query).filter(
        (p) => (!favorites || p.favorite) && (!group || p.group === group),
      ),
    [contacts, query, favorites, group],
  )
  const selected = shown.find((p) => p.email.toLowerCase() === selection?.toLowerCase()) ?? shown[0]
  const favoriteCount = contacts.filter((p) => p.favorite).length
  // Incoming mail only pre-fills a form. Check the actual mailbox before
  // offering to add the sender, including when opened from a notification.
  const addSender =
    sender &&
    !book.loading &&
    !book.error &&
    !contacts.some((p) => p.email.toLowerCase() === sender.email.toLowerCase())
  const editor: Edit | undefined =
    editing ?? (addSender ? { draft: { ...sender, example: false } } : undefined)
  const draft = editor?.draft
  const resetFilters = () => {
    setGroup("")
    setFavorites(false)
    setQuery("")
  }
  function back() {
    if (saving) return
    if (addSender) return close()
    if (editing && !editing.original) setShowDetail(false)
    setEditing(undefined)
    setDeleting(undefined)
    setError("")
  }
  useEffect(() => {
    if (!editor?.original) return
    function escape(e: KeyboardEvent) {
      if (e.key !== "Escape" || e.isComposing || document.querySelector("dialog[open]")) return
      e.stopPropagation()
      back()
    }
    document.addEventListener("keydown", escape)
    return () => document.removeEventListener("keydown", escape)
  })
  function change(patch: Partial<Contact>) {
    if (!editor) return
    setEditing({ ...editor, draft: { ...editor.draft, ...patch } })
    setError("")
  }
  async function update(next: Contact, original?: Contact, action: "save" | "delete" | "favorite" = "save") {
    if (saving) return
    setSaving(true)
    setError("")
    try {
      const { name, email, company, phone, group, favorite } = next
      await call("contact.update", {
        owner,
        name,
        email,
        company,
        phone,
        group,
        favorite,
        original,
        remove: action === "delete",
      })
      await session.refresh()
      if (action !== "favorite") {
        if (addSender) return close()
        setSelection(action === "save" ? email.trim() : undefined)
        setShowDetail(action === "save")
        setDeleting(undefined)
        setEditing(undefined)
        resetFilters()
      }
    } catch (e) {
      setError(getError(e))
    } finally {
      setSaving(false)
    }
  }
  const form = draft && (
    <form
      className="form-stack book-fields"
      onSubmit={(e) => {
        e.preventDefault()
        void update(draft, editor?.original)
      }}
    >
      <fieldset disabled={saving}>
        <Field label={t("姓名", "Name")}>
          <Input
            autoFocus={!!editor?.original}
            data-ce-autofocus=""
            required
            maxLength={32}
            value={draft.name}
            autoComplete="off"
            onValueChange={(name) => change({ name })}
          />
        </Field>
        <Field label={t("邮箱地址", "Email address")}>
          <Input
            type="email"
            dir="ltr"
            required
            maxLength={254}
            value={draft.email}
            autoComplete="off"
            onValueChange={(email) => change({ email })}
          />
        </Field>
        <div className="book-pair">
          <Field label={t("公司", "Company")}>
            <Input
              maxLength={80}
              value={draft.company ?? ""}
              onValueChange={(company) => change({ company })}
            />
          </Field>
          <Field label={t("电话", "Phone")}>
            <Input
              type="tel"
              maxLength={32}
              value={draft.phone ?? ""}
              onValueChange={(phone) => change({ phone })}
            />
          </Field>
        </div>
        <Field label={t("分组", "Group")}>
          <Input
            maxLength={32}
            list={groupsId}
            value={draft.group ?? ""}
            placeholder={t("选择或输入新分组", "Choose or enter a new group")}
            onValueChange={(group) => change({ group })}
          />
          <datalist id={groupsId}>
            {groups.map((g) => (
              <option key={g} value={g} />
            ))}
          </datalist>
        </Field>
        <label className="book-favorite">
          <Switch checked={!!draft.favorite} onCheckedChange={(favorite) => change({ favorite })} />
          {t("收藏联系人", "Add to favorites")}
        </label>
      </fieldset>
      {error && <div role="alert">{error}</div>}
      <div className="actions">
        <Button type="button" disabled={saving} onClick={back}>
          {t("取消", "Cancel")}
        </Button>
        <Button
          type="submit"
          variant="primary"
          loading={saving}
          disabled={!draft.name.trim() || !draft.email.trim()}
        >
          {t("保存", "Save")}
        </Button>
      </div>
    </form>
  )
  const create = form && !editor?.original && (
    <Dialog
      open
      className="contact-create"
      title={t("新建联系人", "New contact")}
      closeLabel={t("关闭", "Close")}
      onOpenChange={(open) => {
        if (!open) back()
      }}
    >
      <bdi dir="ltr">{owner}</bdi>
      {form}
    </Dialog>
  )
  if (addSender) return create
  const title = t("通讯录", "Contacts")
  return (
    <section className="contact-book" aria-label={title} data-detail={showDetail && !!(selected || draft)}>
      <div className="book-list" inert={!!editor?.original || saving}>
        <div className="book-owner">
          <BookUser size={17} />
          <bdi dir="ltr" title={owner}>
            {owner}
          </bdi>
        </div>
        <div className="book-search">
          <SearchInput
            autoComplete="off"
            aria-label={t("搜索联系人", "Search contacts")}
            placeholder={t("搜索联系人", "Search contacts")}
            title={t("按姓名、邮箱、公司、电话或分组搜索", "Search by name, email, company, phone or group")}
            value={query}
            onValueChange={setQuery}
          />
          <IconButton
            variant="primary"
            aria-label={t("新建联系人", "New contact")}
            title={t("新建联系人", "New contact")}
            disabled={saving || book.loading || !!book.error}
            onClick={() => {
              setError("")
              setEditing({ draft: { name: "", email: "", group, favorite: favorites, example: false } })
            }}
          >
            <Plus size={20} />
          </IconButton>
        </div>
        <div className="book-filters">
          <SegmentedControl
            aria-label={t("联系人筛选", "Filter contacts")}
            value={favorites ? "fav" : "all"}
            items={[
              { label: t("全部", "All") + " " + contacts.length, value: "all" },
              {
                label: (
                  <>
                    <Star size={14} />
                    {t("收藏", "Favorites")} {favoriteCount}
                  </>
                ),
                value: "fav",
              },
            ]}
            onValueChange={(v) => setFavorites(v === "fav")}
          />
          {!!groups.length && (
            <label className="book-group">
              <select
                aria-label={t("按分组筛选", "Filter by group")}
                value={group}
                onChange={(e) => setGroup(e.target.value)}
              >
                <option value="">{t("全部分组", "All groups")}</option>
                {groups.map((g) => (
                  <option key={g} value={g}>
                    {g}
                  </option>
                ))}
              </select>
              <ChevronDown size={14} />
            </label>
          )}
        </div>

        <div className="book-results" key={JSON.stringify([query, group, favorites])}>
          {book.loading ? (
            <Spinner />
          ) : book.error ? (
            <div role="alert">
              {book.error}{" "}
              <Button size="sm" onClick={book.reload}>
                {t("重试", "Retry")}
              </Button>
            </div>
          ) : shown.length ? (
            <ul>
              {shown.map((p) => (
                <li key={p.email}>
                  <button
                    className="book-person"
                    aria-current={p === selected ? "true" : undefined}
                    onClick={() => {
                      setSelection(p.email)
                      setShowDetail(true)
                      setError("")
                    }}
                  >
                    <ContactAvatar name={p.name} />
                    <span className="book-label">
                      <strong dir="auto">{p.name}</strong>
                      <bdi dir="ltr">{p.email}</bdi>
                    </span>
                    {p.favorite && <Star size={14} fill="currentColor" />}
                    {p.example ? (
                      <small>{t("示例", "Demo")}</small>
                    ) : (
                      p.group && <small dir="auto">{p.group}</small>
                    )}
                  </button>
                </li>
              ))}
            </ul>
          ) : (
            <div className="book-empty">
              <BookUser size={30} />
              <strong>
                {contacts.length
                  ? t("没有匹配的联系人", "No matching contacts")
                  : t("通讯录还是空的", "No contacts yet")}
              </strong>
              {contacts.length ? (
                <Button size="sm" onClick={resetFilters}>
                  {t("清除筛选", "Clear filters")}
                </Button>
              ) : (
                <p>
                  {t(
                    "点击加号新建，或从来信中保存发件人。",
                    "Use + to add a contact or save a sender from a message.",
                  )}
                </p>
              )}
            </div>
          )}
        </div>
      </div>
      <div className="book-detail">
        {editor?.original ? (
          <div className="book-edit">
            <h2>{t("编辑联系人", "Edit contact")}</h2>
            <bdi dir="ltr">{owner}</bdi>
            {form}
          </div>
        ) : selected ? (
          <>
            <Button className="book-back" size="sm" variant="ghost" onClick={() => setShowDetail(false)}>
              <ArrowLeft size={16} />
              {t("返回列表", "Back to list")}
            </Button>
            <Profile
              key={selected.email}
              person={selected}
              busy={saving}
              write={() => write(selected.email)}
              edit={() => {
                setError("")
                setEditing({ original: selected, draft: selected })
              }}
              remove={() => {
                setError("")
                setDeleting(selected)
              }}
              star={() => void update({ ...selected, favorite: !selected.favorite }, selected, "favorite")}
            />
            {error && !deleting && !editor && (
              <div role="alert">
                {error}{" "}
                <Button
                  size="sm"
                  onClick={() => {
                    setError("")
                    book.reload()
                  }}
                >
                  {t("刷新", "Refresh")}
                </Button>
              </div>
            )}
          </>
        ) : (
          <div className="book-empty">
            <BookUser size={44} />
            {t("联系人详情", "Contact details")}
          </div>
        )}
      </div>
      {create}
      {deleting && (
        <Dialog
          open
          title={t("删除联系人？", "Delete contact?")}
          closeLabel={t("关闭", "Close")}
          onOpenChange={(open) => {
            if (!open) back()
          }}
        >
          <p>
            {t("将从当前通讯录删除 ", "Remove ")}
            <strong dir="auto">{deleting.name}</strong> <bdi>({deleting.email})</bdi>
            {t(
              "。已有邮件和草稿会保留。",
              " from this account’s contacts? Existing mail and drafts will be kept.",
            )}
          </p>
          {error && <div role="alert">{error}</div>}
          <div className="actions">
            <Button data-ce-autofocus="" disabled={saving} onClick={back}>
              {t("取消", "Cancel")}
            </Button>
            <Button
              variant="danger"
              loading={saving}
              onClick={() => void update(deleting, deleting, "delete")}
            >
              {t("删除", "Delete")}
            </Button>
          </div>
        </Dialog>
      )}
    </section>
  )
}
