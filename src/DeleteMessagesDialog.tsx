import { useEffect, useState } from "react"
import { Button, Checkbox, Dialog, SegmentedControl, Spinner } from "@openvibekit/ceraui"
import { RefreshCw, Trash2 } from "lucide-react"
import { call, getError } from "./api"
import type { SidebarFolder } from "./folders"
import { useLocale } from "./locale"
import type { Services } from "./services.gen"

type Preview = Services["mail.deleteBatch"]["output"]

export function DeleteMessagesDialog({
  email,
  folder,
  close,
  notify,
  changed,
}: {
  email: string
  folder: SidebarFolder
  close: () => void
  notify: (message: string) => void
  changed: () => Promise<void>
}) {
  const { t } = useLocale()
  const { key, name, icon: Icon } = folder
  const permanent = key === "trash"
  const [scope, setScope] = useState("all")
  const [preview, setPreview] = useState<Preview>()
  const [attempt, setAttempt] = useState(0)
  const [acknowledged, setAcknowledged] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")

  useEffect(() => {
    let current = true
    call("mail.deleteBatch", { email, folder: key, scope, permanent, preview: true }).then(
      (result) => {
        if (current) setPreview(result)
      },
      (e) => {
        if (current) setError(getError(e))
      },
    )
    return () => {
      current = false
    }
  }, [email, key, scope, permanent, attempt])

  function reset() {
    setPreview(undefined)
    setError("")
    setAcknowledged(false)
  }

  const canDelete = !busy && !!preview?.count && !!preview.token && (!permanent || acknowledged)
  async function submit() {
    if (!canDelete || !preview) return
    setBusy(true)
    try {
      const { count } = await call("mail.deleteBatch", {
        email,
        folder: key,
        scope,
        permanent,
        token: preview.token,
      })
      close()
      const messages = count === 1 ? "message" : "messages"
      notify(
        permanent
          ? t(`已彻底删除 ${count} 封邮件`, `Permanently deleted ${count} ${messages}`)
          : t(`已将 ${count} 封邮件移入「已删除」`, `Moved ${count} ${messages} to Trash`),
      )
    } catch (e) {
      reset()
      setError(getError(e))
    } finally {
      // A server may have confirmed some batches before a later batch failed.
      await changed()
      setBusy(false)
    }
  }

  return (
    <Dialog
      open
      className="folder-dialog delete-messages"
      title={permanent ? t("彻底删除邮件", "Delete permanently") : t("批量删除邮件", "Delete messages")}
      closeLabel={t("关闭", "Close")}
      onOpenChange={(open) => {
        if (!open && !busy) close()
      }}
    >
      <div className="move-letter">
        <Icon size={20} />
        <div>
          <strong>{name}</strong>
          <span dir="auto" title={email}>
            {email}
          </span>
        </div>
      </div>
      {key !== "drafts" && (
        <SegmentedControl
          aria-label={t("删除范围", "Messages to delete")}
          value={scope}
          onValueChange={(value) => {
            if (busy || value === scope) return
            reset()
            setScope(value)
          }}
          items={[
            { value: "all", label: t("全部邮件", "All"), disabled: busy },
            { value: "read", label: t("已读邮件", "Read"), disabled: busy },
            { value: "unread", label: t("未读邮件", "Unread"), disabled: busy },
          ]}
        />
      )}
      {error ? (
        <p role="alert">{error}</p>
      ) : (
        <div className="move-preview" role="status" aria-busy={!preview}>
          {!preview ? (
            <Spinner aria-hidden />
          ) : preview.count === 0 ? (
            t("此范围内没有已同步的邮件。", "No synced messages match this selection.")
          ) : (
            <>
              <strong>
                {t(
                  `共 ${preview.count} 封已同步邮件`,
                  `${preview.count} synced ${preview.count === 1 ? "message" : "messages"}`,
                )}
              </strong>
              {!!preview.examples?.length && (
                <ul>
                  {preview.examples.map((subject, i) => (
                    <li key={i} dir="auto">
                      {subject || t("无主题", "No subject")}
                    </li>
                  ))}
                </ul>
              )}
            </>
          )}
        </div>
      )}
      {!!preview?.count &&
        (permanent ? (
          <label className="auto-move">
            <Checkbox size="sm" checked={acknowledged} onCheckedChange={setAcknowledged} disabled={busy} />
            {t("我知道彻底删除后无法恢复这些邮件", "I understand that these messages can’t be recovered.")}
          </label>
        ) : (
          <p>
            {t(
              "所有分页中符合条件的邮件将移入「已删除」。",
              "Matching messages across all synced pages will move to Trash.",
            )}
          </p>
        ))}
      <div className="actions">
        <Button data-ce-autofocus="" disabled={busy} onClick={close}>
          {t("取消", "Cancel")}
        </Button>
        {error ? (
          <Button
            disabled={busy}
            onClick={() => {
              reset()
              setAttempt((n) => n + 1)
            }}
          >
            <RefreshCw size={16} />
            {t("重新预览", "Preview again")}
          </Button>
        ) : (
          <Button variant="danger" loading={busy} disabled={!canDelete} onClick={() => void submit()}>
            <Trash2 size={16} />
            {permanent ? t("确认彻底删除", "Delete permanently") : t("移入已删除", "Move to Trash")}
          </Button>
        )}
      </div>
    </Dialog>
  )
}
