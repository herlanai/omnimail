import { useState } from "react"
import { Button, Dialog, Field, IconButton, Input } from "@openvibekit/ceraui"
import { AtSign, ChevronDown, Folder, ListFilter, PenLine, Plus, Search, Type, X } from "lucide-react"
import { call, getError, type Session } from "./api"
import type { CustomFolder } from "./folders"
import { useLocale } from "./locale"

type Rule = NonNullable<CustomFolder["rules"]>[number]

export function FolderRules({
  session,
  folder,
  close,
}: {
  session: Session
  folder: CustomFolder
  close: () => void
}) {
  const { t } = useLocale()
  const [draft, setDraft] = useState<Rule>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const types = [
    {
      kind: "sender",
      label: t("发件人", "Sender"),
      icon: AtSign,
      max: 320,
      placeholder: "name@example.com",
      hint: t("匹配完整的发件人邮箱地址。", "Match the sender’s exact email address."),
    },
    {
      kind: "subject",
      label: t("主题", "Subject"),
      icon: Type,
      max: 420,
      placeholder: t("输入邮件主题", "Enter a subject"),
      hint: t(
        "匹配相同主题，忽略回复和转发前缀。",
        "Match the full subject, ignoring reply and forward prefixes.",
      ),
    },
    {
      kind: "keyword",
      label: t("关键词", "Keyword"),
      icon: Search,
      max: 120,
      placeholder: t("输入关键词", "Enter a keyword"),
      hint: t("在主题和正文摘要中查找关键词。", "Look for the keyword in subjects and message previews."),
    },
  ]
  const current = types.find((type) => type.kind === draft?.kind) ?? types[0]
  const original = folder.rules?.find((rule) => rule.id === draft?.id)
  const changed =
    draft && draft.value.trim() && (draft.kind !== original?.kind || draft.value.trim() !== original?.value)

  function edit(next?: Rule) {
    setError("")
    setDraft(next)
  }
  async function apply(action: "removeRule" | "saveRule", rule: Rule) {
    if (busy) return
    setBusy(true)
    setError("")
    try {
      await call("mail.folder", {
        action,
        email: session.account.email,
        folder: folder.id,
        rule: rule.id || undefined,
        ...(action === "saveRule" && { kind: rule.kind, value: rule.value.trim() }),
      })
      await session.refresh()
      setDraft(undefined)
    } catch (e) {
      setError(getError(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog
      open
      title={t("管理规则", "Manage rules")}
      className="folder-dialog"
      closeLabel={t("关闭", "Close")}
      onOpenChange={(open) => {
        if (!open && !busy) close()
      }}
    >
      <div className="rule-target">
        <Folder size={17} />
        <bdi>{folder.name}</bdi>
      </div>
      {draft ? (
        <form
          className="form-stack"
          onSubmit={(e) => {
            e.preventDefault()
            if (changed) void apply("saveRule", draft)
          }}
        >
          <Field label={t("规则类型", "Rule type")}>
            <span className="ce-surface ce-entry folder-select">
              <ListFilter size={16} />
              <select
                value={draft.kind}
                disabled={busy}
                onChange={(e) => edit({ ...draft, kind: e.currentTarget.value })}
              >
                {types.map((type) => (
                  <option value={type.kind} key={type.kind}>
                    {type.label}
                  </option>
                ))}
              </select>
              <ChevronDown size={15} />
            </span>
          </Field>
          <Field label={t("规则内容", "Rule value")}>
            <Input
              autoFocus
              leading={<current.icon size={16} />}
              maxLength={current.max}
              autoComplete="off"
              disabled={busy}
              value={draft.value}
              placeholder={current.placeholder}
              onValueChange={(value) => edit({ ...draft, value })}
            />
          </Field>
          <p>{current.hint}</p>
          {error && <p role="alert">{error}</p>}
          <div className="actions">
            <Button disabled={busy} onClick={() => edit()}>
              {t("取消", "Cancel")}
            </Button>
            <Button type="submit" variant="primary" loading={busy} disabled={!changed || busy}>
              {t("保存规则", "Save rule")}
            </Button>
          </div>
        </form>
      ) : (
        <div className="form-stack">
          <p>
            {t(
              "新邮件匹配任一规则就会移入此文件夹。已有邮件不受影响。",
              "New messages matching any rule move here automatically. Changing or removing a rule leaves existing mail in place.",
            )}
          </p>
          {!!folder.rules?.length && (
            <ul className="folder-rules">
              {folder.rules.map((rule) => {
                const type = types.find((type) => type.kind === rule.kind) ?? types[0]
                return (
                  <li key={rule.id}>
                    <type.icon size={16} />
                    <div>
                      <small>{type.label}</small>
                      <bdi>{rule.value}</bdi>
                    </div>
                    <IconButton
                      variant="ghost"
                      size="sm"
                      disabled={busy}
                      aria-label={t("编辑规则 ", "Edit rule ") + rule.value}
                      title={t("编辑规则", "Edit rule")}
                      onClick={() => edit(rule)}
                    >
                      <PenLine size={15} />
                    </IconButton>
                    <IconButton
                      variant="ghost"
                      size="sm"
                      disabled={busy}
                      aria-label={t("移除规则 ", "Remove rule ") + rule.value}
                      title={t("移除规则", "Remove rule")}
                      onClick={() => void apply("removeRule", rule)}
                    >
                      <X size={16} />
                    </IconButton>
                  </li>
                )
              })}
            </ul>
          )}
          {error && <p role="alert">{error}</p>}
          <div className="actions">
            <Button disabled={busy} onClick={() => edit({ kind: "sender", value: "", id: "" })}>
              <Plus size={15} />
              {t("添加规则", "Add rule")}
            </Button>
            <Button disabled={busy} variant="primary" onClick={close}>
              {t("完成", "Done")}
            </Button>
          </div>
        </div>
      )}
    </Dialog>
  )
}
