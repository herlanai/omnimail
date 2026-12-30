import { ContextMenu, MenuItem, type MenuTarget } from "./ContextMenu"
import {
  Download,
  ExternalLink,
  Flag,
  FlagOff,
  Forward,
  FolderInput,
  Inbox,
  Mail,
  MailOpen,
  Megaphone,
  PenLine,
  Pin,
  PinOff,
  Reply,
  ReplyAll,
  Rss,
  ShieldAlert,
  Trash2,
} from "lucide-react"
import type { Message } from "./api"
import { useLocale } from "./locale"
import { destinations, type ComposeAction, type MailAction } from "./mail-actions"
import type { Folder } from "./folders"

export type MenuAction = MailAction | ComposeAction | "export" | "window" | "move"

export function MailContextMenu({
  target,
  message,
  folder,
  gmailCategories,
  close,
  choose,
}: {
  target: MenuTarget
  message: Message
  folder: Folder
  gmailCategories?: boolean
  close: () => void
  choose: (action: MenuAction) => void
}) {
  const { t } = useLocale()
  const moves = destinations(folder)
  function item(action: MenuAction, Icon: typeof Reply, label: string, hint?: string) {
    return (
      <MenuItem
        icon={Icon}
        label={label}
        hint={hint}
        danger={action === "trash"}
        choose={() => choose(action)}
      />
    )
  }
  return (
    <ContextMenu target={target} label={t("邮件菜单", "Message menu")} close={close}>
      {folder === "drafts" ? (
        item("edit", PenLine, t("编辑草稿", "Edit draft"))
      ) : (
        <>
          {item("reply", Reply, t("回复", "Reply"))}
          {item("replyAll", ReplyAll, t("回复全部", "Reply all"))}
          {item("forward", Forward, t("转发", "Forward"))}
        </>
      )}
      <hr />
      {message.pinned ? item("unpin", PinOff, t("取消置顶", "Unpin")) : item("pin", Pin, t("置顶", "Pin"))}
      {message.unread
        ? item("read", MailOpen, t("标为已读", "Mark as read"))
        : item("unread", Mail, t("标为未读", "Mark as unread"))}
      {message.starred
        ? item("unstar", FlagOff, t("取消红旗", "Unflag"))
        : item("star", Flag, t("标为红旗", "Flag"))}
      <hr />
      {moves.move && item("move", FolderInput, t("移动到文件夹…", "Move to folder…"))}
      {moves.promotions &&
        item("promotions", Megaphone, t(gmailCategories ? "移入推广" : "移入广告邮件", "Move to Promotions"))}
      {moves.subscriptions && item("subscriptions", Rss, t("移入订阅", "Move to Subscriptions"))}
      {moves.inbox && item("inbox", Inbox, t("移回普通收件箱", "Move to Inbox"))}
      {moves.junk && item("junk", ShieldAlert, t("这是垃圾邮件", "Mark as spam"))}
      {moves.trash && item("trash", Trash2, t("删除邮件", "Delete"), t("移入已删除", "Move to Trash"))}
      <hr />
      {item("export", Download, t("导出邮件", "Export message"), ".eml")}
      {item("window", ExternalLink, t("独立窗口打开", "Open in new window"))}
    </ContextMenu>
  )
}
