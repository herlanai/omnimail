import { useCallback, useRef, useState, type DragEvent } from "react"
import { createPortal } from "react-dom"
import { Button, Dialog, Field, IconButton, Input, Spinner } from "@openvibekit/ceraui"
import {
  Ellipsis,
  Folder as FolderIcon,
  FolderPlus,
  ListFilter,
  MailCheck,
  PenLine,
  Plus,
  Trash2,
} from "lucide-react"
import { call, getError, type Session } from "./api"
import { sidebarFolders, isCustomFolder, type CustomFolder, type Folder, type SidebarFolder } from "./folders"
import { useLocale } from "./locale"
import { ContextMenu, MenuItem, type MenuTarget } from "./ContextMenu"
import { FolderRules } from "./FolderRules"
import { UnreadBadge } from "./UnreadBadge"
import { DeleteMessagesDialog } from "./DeleteMessagesDialog"
import "./folders.css"

export function FolderNavigation({
  session,
  active,
  open,
  disabled,
  notify,
  onDelete,
  onMessagesChanged,
  markRead,
}: {
  session: Session
  active: string
  open: (key: Folder) => void
  disabled: boolean
  notify: (message: string) => void
  onDelete: () => void
  onMessagesChanged: () => Promise<void>
  markRead: (folder: SidebarFolder) => Promise<void>
}) {
  const { t, en } = useLocale()
  const { account } = session
  const [dialog, setDialog] = useState<
    { id: string; action: FolderAction | "rules" } | { id: string; action: "messages"; host: Element }
  >()
  const [menu, setMenu] = useState<MenuTarget>()
  const closeMenu = useCallback(() => setMenu(undefined), [])
  const [marking, setMarking] = useState<string>()
  const managed = account.folders?.find((f) => f.id === dialog?.id)
  const create = t("新建文件夹", "New folder")
  const rows = sidebarFolders(account, en)
  const target = rows.find((row) => row.key === menu?.id)
  const source = rows.find((row) => row.key === dialog?.id)
  const pulled = useRef(false)
  const [dragging, setDragging] = useState<Folder>()
  const [dropAfter, setDropAfter] = useState<Folder>()
  const [saving, setSaving] = useState(false)

  function openMenu(id: string, row: HTMLButtonElement, x = 0, y = 0, toggle = false) {
    if (disabled || saving || dragging) return
    if (toggle && menu?.row === row) return closeMenu()
    const keyboard = !x && !y
    if (keyboard || toggle) {
      const rect = row.getBoundingClientRect()
      x = toggle ? rect.right + 6 : rect.left + 28
      y = rect.top + (toggle ? 0 : 20)
    }
    setMenu({ id, row, keyboard, x, y, toggle })
  }

  function show(action: "rename" | "delete" | "rules" | "messages") {
    if (!menu) return
    closeMenu()
    menu.row.focus({ preventScroll: true })
    // The sidebar itself is hidden when the window shrinks to drawer width.
    if (action === "messages")
      setDialog({ id: menu.id, action, host: menu.row.closest("[data-cera]") ?? document.body })
    else setDialog({ id: menu.id, action })
  }

  async function readAll(folder: SidebarFolder) {
    closeMenu()
    if (disabled || saving || marking || !folder.count || folder.key === "drafts") return
    setMarking(folder.key)
    try {
      await markRead(folder)
    } finally {
      setMarking(undefined)
    }
  }

  function clearDrag() {
    setDragging(undefined)
    setDropAfter(undefined)
  }

  // The first valid insertion point is directly after Inbox.
  function insertionPoint(e: DragEvent, index: number) {
    const { top, height } = e.currentTarget.getBoundingClientRect()
    const before = e.clientY < top + height / 2
    const anchor = Math.max(0, before ? index - 1 : index)
    if (rows[anchor].key === dragging || rows[anchor + 1]?.key === dragging) return
    return rows[anchor].key
  }

  async function reorder(folder: Folder, after: Folder) {
    if (disabled || saving || !isCustomFolder(folder)) return
    setSaving(true)
    try {
      await call("mail.folder", { email: account.email, action: "reorder", folder, after })
      await session.refresh()
    } catch (e) {
      notify(getError(e))
    } finally {
      setSaving(false)
    }
  }
  return (
    <>
      <nav
        aria-label={t("邮箱文件夹", "Mail folders")}
        onPointerDownCapture={() => {
          pulled.current = false
        }}
      >
        <div className="side-label">
          {t("邮箱", "Mail")}
          <IconButton
            size="sm"
            variant="ghost"
            aria-label={create}
            title={create}
            aria-haspopup="dialog"
            disabled={disabled || saving}
            onClick={() => setDialog({ id: "new", action: "create" })}
          >
            <Plus size={17} />
          </IconButton>
        </div>
        {rows.map((row, index) => {
          const { key, name, icon: Icon, count } = row
          const custom = isCustomFolder(key)
          return (
            <div
              key={key}
              className={custom ? "folder-slot folder-row" : "folder-slot"}
              data-drop-after={key === dropAfter || undefined}
              data-dragging={key === dragging || undefined}
              data-menu-open={menu?.id === key || undefined}
              onDragOver={(e) => {
                if (!dragging || disabled || saving) return
                e.preventDefault()
                e.dataTransfer.dropEffect = "move"
                setDropAfter(insertionPoint(e, index))
              }}
              onDragLeave={(e) => {
                if (e.relatedTarget instanceof Node && e.currentTarget.contains(e.relatedTarget)) return
                setDropAfter(undefined)
              }}
              onDrop={(e) => {
                if (!dragging) return
                e.preventDefault()
                const after = insertionPoint(e, index)
                clearDrag()
                if (after) void reorder(dragging, after)
              }}
              onContextMenu={(e) => {
                e.preventDefault()
                const button = (e.target as Element).closest("button")
                if (button) openMenu(key, button, e.clientX, e.clientY)
              }}
            >
              <button
                className="nav-row"
                disabled={disabled}
                aria-current={key === active ? "page" : undefined}
                aria-haspopup="menu"
                aria-expanded={menu?.id === key}
                aria-busy={marking === key || undefined}
                title={custom ? name + t(" · 拖动排序", " · Drag to reorder") : undefined}
                onClick={(e) => {
                  // Pointer capture can fire a click even after a canceled drag.
                  if (!pulled.current || e.detail === 0) open(key)
                }}
                draggable={custom && !disabled && !saving}
                onDragStart={(e) => {
                  if (!custom || disabled || saving) return e.preventDefault()
                  e.dataTransfer.effectAllowed = "move"
                  e.dataTransfer.setData("application/x-omnimail-folder", key)
                  setDragging(key)
                }}
                onDragEnd={clearDrag}
                aria-keyshortcuts={custom ? "Alt+ArrowUp Alt+ArrowDown" : undefined}
                onKeyDown={(e) => {
                  if (e.key === "ContextMenu" || (e.shiftKey && e.key === "F10")) {
                    e.preventDefault()
                    openMenu(key, e.currentTarget)
                    return
                  }
                  if (!custom || !e.altKey || (e.key !== "ArrowUp" && e.key !== "ArrowDown")) return
                  e.preventDefault()
                  const after = rows[e.key === "ArrowUp" ? index - 2 : index + 1]
                  if (after) void reorder(key, after.key)
                }}
              >
                <Icon size={18} />
                {custom ? <bdi>{name}</bdi> : name}
                {marking === key ? (
                  <span className="count">
                    <Spinner />
                  </span>
                ) : (
                  count > 0 &&
                  (key === "drafts" ? (
                    <span
                      className="count"
                      data-kind="drafts"
                      title={t(`${count} 封草稿`, `${count} drafts`)}
                    >
                      {count}
                    </span>
                  ) : (
                    <UnreadBadge
                      count={count}
                      disabled={disabled || saving || !!marking || !!dragging}
                      onDrag={() => {
                        pulled.current = true
                      }}
                      onRead={() => void readAll(row)}
                    />
                  ))
                )}
              </button>
              {custom && (
                <IconButton
                  variant="ghost"
                  size="sm"
                  className="folder-options"
                  aria-label={t("管理文件夹 ", "Manage folder ") + name}
                  title={t("文件夹菜单", "Folder menu")}
                  aria-haspopup="menu"
                  aria-expanded={menu?.id === key}
                  disabled={disabled || saving}
                  onClick={(e) => openMenu(key, e.currentTarget, e.clientX, e.clientY, true)}
                >
                  <Ellipsis size={16} />
                </IconButton>
              )}
            </div>
          )
        })}
      </nav>
      {menu && target && (
        <ContextMenu target={menu} label={t("文件夹菜单", "Folder menu")} close={closeMenu}>
          {isCustomFolder(target.key) && (
            <>
              <MenuItem icon={PenLine} label={t("编辑文件夹", "Edit folder")} choose={() => show("rename")} />
              <MenuItem
                icon={ListFilter}
                label={t("管理规则", "Manage rules")}
                choose={() => show("rules")}
              />
              <hr />
            </>
          )}
          <MenuItem
            icon={MailCheck}
            label={t("全部标为已读", "Mark all as read")}
            hint={target.key !== "drafts" && target.count ? String(target.count) : undefined}
            disabled={target.key === "drafts" || !target.count || !!marking || disabled}
            choose={() => void readAll(target)}
          />
          <hr />
          {isCustomFolder(target.key) ? (
            <MenuItem
              icon={Trash2}
              danger
              label={t("删除文件夹", "Delete folder")}
              disabled={marking === target.key}
              choose={() => show("delete")}
            />
          ) : (
            <MenuItem
              icon={Trash2}
              danger
              label={
                target.key === "trash"
                  ? t("彻底删除邮件…", "Delete permanently…")
                  : t("批量删除邮件…", "Delete messages…")
              }
              disabled={disabled || !!marking}
              choose={() => show("messages")}
            />
          )}
        </ContextMenu>
      )}
      {dialog?.action === "rules" && managed && (
        <FolderRules session={session} folder={managed} close={() => setDialog(undefined)} />
      )}
      {dialog?.action === "messages" &&
        source &&
        createPortal(
          <DeleteMessagesDialog
            email={account.email}
            folder={source}
            close={() => setDialog(undefined)}
            notify={notify}
            changed={onMessagesChanged}
          />,
          dialog.host,
        )}
      {dialog &&
        dialog.action !== "rules" &&
        dialog.action !== "messages" &&
        (dialog.action === "create" || managed) && (
          <FolderDialog
            session={session}
            folder={managed}
            action={dialog.action}
            close={() => setDialog(undefined)}
            done={(action, name) => {
              setDialog(undefined)
              if (action === "delete") {
                onDelete()
                notify(t("文件夹已删除，邮件已移回收件箱。", "Folder deleted. Messages returned to Inbox."))
              } else if (action === "create") {
                notify(t(`已创建文件夹「${name}」`, `Created folder “${name}”`))
              }
            }}
          />
        )}
    </>
  )
}

type FolderAction = "create" | "rename" | "delete"

export function FolderDialog({
  session,
  folder,
  action = "create",
  close,
  done,
}: {
  session: Session
  folder?: CustomFolder
  action?: FolderAction
  close: () => void
  done: (action: FolderAction, name: string, id?: string) => void
}) {
  const { t } = useLocale()
  const [name, setName] = useState(folder?.name ?? "")
  const deleting = action === "delete"
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const { email } = session.account
  const trimmed = name.trim()
  const canSave = !!trimmed && trimmed !== folder?.name && !busy
  async function submit() {
    if (busy) return
    setBusy(true)
    setError("")
    try {
      const result = await call("mail.folder", {
        email,
        action,
        folder: folder?.id,
        name: deleting ? undefined : trimmed,
      })
      await session.refresh()
      done(action, trimmed, result.id)
    } catch (e) {
      setError(getError(e))
    } finally {
      setBusy(false)
    }
  }
  const title = deleting
    ? t("删除文件夹", "Delete folder")
    : folder
      ? t("编辑文件夹", "Edit folder")
      : t("新建文件夹", "New folder")
  return (
    <Dialog
      open
      title={title}
      className="folder-dialog"
      closeLabel={t("关闭", "Close")}
      onOpenChange={(show) => {
        if (!show && !busy) close()
      }}
    >
      {deleting && folder ? (
        <div className="form-stack">
          <p>
            {t(
              `删除「${folder.name}」及其自动移动规则？文件夹中的邮件会移回收件箱，已读和星标状态保留。`,
              `Delete “${folder.name}” and its rules? Messages will return to Inbox with their read status and stars intact.`,
            )}
          </p>
          <div className="actions">
            <Button disabled={busy} onClick={close}>
              {t("取消", "Cancel")}
            </Button>
            <Button variant="danger" loading={busy} onClick={() => void submit()}>
              {t("确认删除", "Confirm deletion")}
            </Button>
          </div>
        </div>
      ) : (
        <form
          className="form-stack"
          onSubmit={(e) => {
            e.preventDefault()
            if (canSave) void submit()
          }}
        >
          <Field label={t("文件夹名称", "Folder name")}>
            <Input
              leading={<FolderIcon size={16} />}
              data-ce-autofocus=""
              autoComplete="off"
              value={name}
              maxLength={48}
              disabled={busy}
              required
              placeholder={t("例如，客户往来", "For example, Clients")}
              onValueChange={(value) => {
                setName(value)
                setError("")
              }}
            />
          </Field>
          {!folder && (
            <p className="folder-scope">
              {t(
                `在本机为 ${email} 创建，服务器上的邮件位置保持不变。`,
                `Stored on this device for ${email}. Mail stays in place on the server.`,
              )}
            </p>
          )}
          <div className="actions">
            <Button disabled={busy} onClick={close}>
              {t("取消", "Cancel")}
            </Button>
            <Button variant="primary" type="submit" disabled={!canSave} loading={busy}>
              {folder ? (
                t("保存", "Save")
              ) : (
                <>
                  <FolderPlus size={16} />
                  {t("创建", "Create")}
                </>
              )}
            </Button>
          </div>
        </form>
      )}
      {error && <p role="alert">{error}</p>}
    </Dialog>
  )
}
