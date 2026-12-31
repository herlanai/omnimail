import {
  Bell,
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
  UsersRound,
} from "lucide-react"
import type { Account } from "./api"

export const folders = [
  { key: "inbox", label: "收件箱", english: "Inbox", icon: Inbox },
  { key: "starred", label: "星标邮件", english: "Starred", icon: Star },
  { key: "drafts", label: "草稿箱", english: "Drafts", icon: FilePenLine },
  { key: "sent", label: "已发送", english: "Sent", icon: Send },
  { key: "subscriptions", label: "订阅", english: "Subscriptions", icon: Rss },
  { key: "promotions", label: "广告邮件", english: "Promotions", icon: Megaphone },
  { key: "social", label: "社交", english: "Social", icon: UsersRound },
  { key: "updates", label: "动态", english: "Updates", icon: Bell },
  { key: "junk", label: "垃圾邮件", english: "Spam", icon: ShieldAlert },
  { key: "trash", label: "已删除", english: "Trash", icon: Trash2 },
] as const
export type Folder = (typeof folders)[number]["key"] | `custom-${string}`
export type CustomFolder = NonNullable<Account["folders"]>[number]

export function isCustomFolder(id: string): id is `custom-${string}` {
  return id.startsWith("custom-")
}

export function isGmailCategory(id: string) {
  return id === "promotions" || id === "social" || id === "updates"
}

export function isInboxView(id: string) {
  return id === "inbox" || id === "subscriptions" || isGmailCategory(id) || isCustomFolder(id)
}

export function folderName(account: Account, id: string, en: boolean) {
  if ((id === "social" || id === "updates") && !account.gmailCategories) return
  if (id === "promotions" && account.gmailCategories && !en) return "推广"
  const builtIn = folders.find((f) => f.key === id)
  if (builtIn) return en ? builtIn.english : builtIn.label
  return account.folders?.find((f) => f.id === id)?.name
}

export type SidebarFolder = { key: Folder; name: string; icon: LucideIcon; count: number }

export function folderCount(account: Account, folder: (typeof folders)[number]["key"]) {
  if (folder === "drafts") return account.drafts
  if (folder === "inbox") return account.unread
  return account.unreadByFolder?.[folder] ?? 0
}

export function sidebarFolders(account: Account, en: boolean) {
  const rows: SidebarFolder[] = []
  for (const { key, icon } of folders) {
    const name = folderName(account, key, en)
    if (name) rows.push({ key, name, icon, count: folderCount(account, key) })
    // Preserve custom folders even when their Gmail anchor becomes hidden.
    for (const item of account.folders ?? []) {
      if ((item.after || "trash") === key && isCustomFolder(item.id))
        rows.push({ key: item.id, name: item.name, icon: FolderIcon, count: item.unread })
    }
  }
  return rows
}

export type InboxSummary = {
  account: Account
  unread: number
  target?: SidebarFolder
  fresh: boolean
}

export function inboxSummary(account: Account, en: boolean, fresh: boolean): InboxSummary {
  // Inbox, categories and custom folders partition incoming mail. Starred can overlap them.
  const incoming = sidebarFolders(account, en).filter((f) => isInboxView(f.key) && f.count > 0)
  return {
    account,
    unread: incoming.reduce((sum, f) => sum + f.count, 0),
    target: incoming[0],
    fresh: fresh && account.unread > 0,
  }
}
