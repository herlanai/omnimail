import { useState } from "react"
import { Button, Checkbox, Dialog, Field, IconButton, Input, RadioGroup } from "@openvibekit/ceraui"
import { ChevronDown, FolderInput, FolderPlus, Mail, Search } from "lucide-react"
import { call, getError, type Message, type Session } from "./api"
import { FolderDialog } from "./FolderNavigation"
import { folders, folderName, isCustomFolder, isInboxView, type Folder } from "./folders"
import { useLocale } from "./locale"
import type { Services } from "./services.gen"

type MoveResult = Services["mail.move"]["output"]

export function MoveMailDialog({
  session,
  source,
  message,
  close,
  moved,
}: {
  session: Session
  source: Folder
  message: Message
  close: () => void
  moved: (result: MoveResult, notice: string) => void
}) {
  const { t, en } = useLocale()
  const { account } = session
  const [creating, setCreating] = useState(false)
  const [destination, setDestination] = useState("")
  const [kind, setKind] = useState("single")
  const [keyword, setKeyword] = useState("")
  const [automatic, setAutomatic] = useState(false)
  const [preview, setPreview] = useState<MoveResult>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const targetName = folderName(account, destination, en)
  const sourceName = folderName(account, source, en)
  const single = kind === "single"
  const canSaveRule = !single && isCustomFolder(destination)
  const saveRule = canSaveRule && automatic
  const needsPreview = !single && !preview
  const disabled =
    !targetName || busy || (kind === "keyword" && !keyword.trim()) || (preview?.count === 0 && !saveRule)
  function resetPreview() {
    setError("")
    setPreview(undefined)
  }
  function select(id: string) {
    setDestination(id)
    setAutomatic(false)
    resetPreview()
  }
  async function submit() {
    if (disabled) return
    setBusy(true)
    setError("")
    try {
      const result = await call("mail.move", {
        email: account.email,
        folder: source,
        id: message.id,
        destination,
        kind,
        value: kind === "keyword" ? keyword.trim() : undefined,
        preview: needsPreview,
        token: preview?.token,
        automatic: saveRule,
      })
      if (needsPreview) {
        setPreview(result)
        return
      }
      const count = result.count
      const description = count
        ? t(
            `已将 ${count} 封邮件移入「${targetName}」`,
            `Moved ${count} ${count === 1 ? "message" : "messages"} to “${targetName}”`,
          )
        : ""
      const rule = saveRule ? t("已保存自动移动规则", "Automatic rule saved") : ""
      moved(result, [description, rule].filter(Boolean).join(" · "))
    } catch (e) {
      setError(getError(e))
      setPreview(undefined)
    } finally {
      setBusy(false)
    }
  }
  if (creating)
    return (
      <FolderDialog
        session={session}
        close={() => setCreating(false)}
        done={(_, _name, id) => {
          if (id) select(id)
          setCreating(false)
        }}
      />
    )
  const newFolder = t("新建文件夹", "New folder")
  const label = single
    ? t("移动", "Move")
    : !preview
      ? t("预览匹配", "Preview matches")
      : preview.count === 0
        ? canSaveRule
          ? t("保存规则", "Save rule")
          : t("移动", "Move")
        : t(
            `移动 ${preview.count} 封邮件`,
            `Move ${preview.count} ${preview.count === 1 ? "message" : "messages"}`,
          )
  return (
    <Dialog
      open
      className="folder-dialog move-dialog"
      title={t("移动到文件夹", "Move to folder")}
      closeLabel={t("关闭", "Close")}
      onOpenChange={(open) => {
        if (!open && !busy) close()
      }}
    >
      <form
        className="form-stack"
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        <div className="move-letter">
          <Mail size={18} />
          <div>
            <strong dir="auto" title={message.subject}>
              {message.subject || t("无主题", "No subject")}
            </strong>
            <span dir="auto" title={message.from}>
              {message.from || t("未知发件人", "Unknown sender")}
            </span>
          </div>
        </div>
        <div className="move-destination">
          <Field label={t("目标文件夹", "Destination folder")}>
            <span className="ce-surface ce-entry folder-select">
              <FolderInput size={16} />
              <select
                data-ce-autofocus=""
                value={destination}
                disabled={busy}
                onChange={(e) => select(e.currentTarget.value)}
              >
                <option value="" hidden>
                  {t("选择文件夹", "Choose a folder")}
                </option>
                {account.folders
                  ?.filter((f) => f.id !== source)
                  .map((f) => (
                    <option key={f.id} value={f.id}>
                      {f.name}
                    </option>
                  ))}
                {folders
                  .filter((f) => isInboxView(f.key) && f.key !== source)
                  .map(({ key }) => {
                    const name = folderName(account, key, en)
                    return (
                      name && (
                        <option key={key} value={key}>
                          {name}
                        </option>
                      )
                    )
                  })}
              </select>
              <ChevronDown size={15} />
            </span>
          </Field>
          <IconButton
            aria-label={newFolder}
            title={newFolder}
            disabled={busy}
            onClick={() => setCreating(true)}
          >
            <FolderPlus size={17} />
          </IconButton>
        </div>
        {account.gmailCategories && (
          <small>
            {t(
              "移动只在 OmniMail 中生效，不会更改 Gmail 分类。",
              "Moving messages here won’t change their categories in Gmail.",
            )}
          </small>
        )}
        <div className="move-by">
          <span>{t("移动范围", "Messages to move")}</span>
          <RadioGroup
            className="move-kinds"
            aria-label={t("移动范围", "Messages to move")}
            items={[
              { value: "single", label: t("本封邮件", "This message"), disabled: busy },
              { value: "sender", label: t("相同发件人", "Same sender"), disabled: busy || !message.from },
              { value: "subject", label: t("相同主题", "Same subject"), disabled: busy || !message.subject },
              { value: "keyword", label: t("关键词", "Keyword"), disabled: busy },
            ]}
            value={kind}
            onValueChange={(value) => {
              setKind(value)
              setAutomatic(false)
              resetPreview()
            }}
          />
        </div>
        {kind === "keyword" && (
          <Input
            leading={<Search size={16} />}
            aria-label={t("关键词", "Keyword")}
            maxLength={120}
            disabled={busy}
            placeholder={t("输入关键词", "Enter a keyword")}
            autoFocus
            value={keyword}
            onValueChange={(value) => {
              setKeyword(value)
              resetPreview()
            }}
          />
        )}
        {!single && (
          <div className="move-scope">
            <p>
              {t(
                `在「${sourceName}」中匹配所有已同步的邮件。`,
                `Search all synced messages in “${sourceName}”.`,
              )}
              {kind === "subject" && t("忽略回复和转发前缀。", " Ignore reply and forward prefixes.")}
              {kind === "keyword" && t("查找范围包括主题和正文摘要。", " Search subjects and previews.")}
            </p>
            {canSaveRule ? (
              <label className="auto-move">
                <Checkbox size="sm" checked={automatic} onCheckedChange={setAutomatic} disabled={busy} />
                {t("对新邮件自动应用", "Apply to new mail")}
              </label>
            ) : (
              <p>{t("选择自建文件夹可自动整理新邮件。", "Choose a custom folder to also sort new mail.")}</p>
            )}
          </div>
        )}
        {preview && (
          <div role="status" className="move-preview">
            <strong>
              {t(
                `匹配到 ${preview.count} 封邮件`,
                `${preview.count} ${preview.count === 1 ? "match" : "matches"}`,
              )}
            </strong>
            {preview.value && kind !== "keyword" && <span dir="auto">{preview.value}</span>}
            {!!preview.examples?.length && (
              <ul>
                {preview.examples.map((subject, i) => (
                  <li dir="auto" key={i}>
                    {subject || t("无主题", "No subject")}
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
        {error && <p role="alert">{error}</p>}
        <div className="actions">
          <Button disabled={busy} onClick={close}>
            {t("取消", "Cancel")}
          </Button>
          <Button type="submit" variant="primary" loading={busy} disabled={disabled}>
            {label}
          </Button>
        </div>
      </form>
    </Dialog>
  )
}
