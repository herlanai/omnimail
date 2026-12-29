import {
  FilePenLine,
  Folder as FolderIcon,
  Inbox,
  type LucideIcon,
  Megaphone,
  Rss,
  Send,
  ShieldAlert,
  Star,
  Trash2,
} from "lucide-react"
import type { Account } from "./api"

export const folders = [
  { key: "inbox", label: "收件箱", english: "Inbox", icon: Inbox },
  { key: "starred", label: "星标邮件", english: "Starred", icon: Star },
  { key: "drafts", label: "草稿箱", english: "Drafts", icon: FilePenLine },
  { key: "sent", label: "已发送", english: "Sent", icon: Send },
  { key: "subscriptions", label: "订阅", english: "Subscriptions", icon: Rss },
  { key: "promotions", label: "广告邮件", english: "Promotions", icon: Megaphone },
  { key: "junk", label: "垃圾邮件", english: "Spam", icon: ShieldAlert },
  { key: "trash", label: "已删除", english: "Trash", icon: Trash2 },
] as const
export type Folder = (typeof folders)[number]["key"] | `custom-${string}`
export type CustomFolder = NonNullable<Account["folders"]>[number]

export function isCustomFolder(id: string): id is `custom-${string}` {
  return id.startsWith("custom-")
}

export function isInboxView(id: string) {
  return ["inbox", "subscriptions", "promotions"].includes(id) || isCustomFolder(id)
}

export function folderName(account: Account, id: string, en: boolean) {
  const builtIn = folders.find((f) => f.key === id)
  if (builtIn) return en ? builtIn.english : builtIn.label
  return account.folders?.find((f) => f.id === id)?.name
}

type SidebarFolder = { key: Folder; name: string; icon: LucideIcon; count: number }

export function folderCount(account: Account, folder: (typeof folders)[number]["key"]) {
  if (folder === "drafts") return account.drafts
  if (folder === "inbox") return account.unread
  return account.unreadByFolder?.[folder] ?? 0
}

export function sidebarFolders(account: Account, en: boolean) {
  const rows: SidebarFolder[] = []
  for (const { key, label, english, icon } of folders) {
    const count = folderCount(account, key)
    rows.push({ key, name: en ? english : label, icon, count })
    // Older workspaces and newly created folders default to the end of the list.
    for (const item of account.folders ?? []) {
      if ((item.after || "trash") === key && isCustomFolder(item.id))
        rows.push({ key: item.id, name: item.name, icon: FolderIcon, count: item.unread })
    }
  }
  return rows
}
