import { createContext, useContext, useEffect, useState } from "react"

export type Language = "system" | "en" | "zh"

function systemLanguage() {
  return typeof navigator !== "undefined" && /^zh(?:-|$)/i.test(navigator.language) ? "zh" : "en"
}

export function useLanguage(preference: string | undefined, setLanguage: (value: Language) => void) {
  const [system, setSystem] = useState(systemLanguage)
  const language: Language = preference === "en" || preference === "zh" ? preference : "system"
  const en = (language === "system" ? system : language) === "en"
  useEffect(() => {
    const changed = () => setSystem(systemLanguage())
    window.addEventListener("languagechange", changed)
    return () => window.removeEventListener("languagechange", changed)
  }, [])
  useEffect(() => {
    document.documentElement.lang = en ? "en" : "zh-CN"
    document.title = en ? "OmniMail · Mail assistant" : "OmniMail · 邮件助手"
  }, [en])
  const t = (zh: string, english: string) => (en ? english : zh)
  return { language, setLanguage, en, t }
}

export const Locale = createContext<ReturnType<typeof useLanguage> | null>(null)
export function useLocale() {
  const locale = useContext(Locale)
  if (!locale) throw new Error("Missing Locale provider")
  return locale
}

export function accountName(a: { name: string; email: string; local: boolean }, en: boolean) {
  if (!en || !a.local) return a.name
  return a.email.startsWith("lin@") ? "Personal" : "Work"
}

// Only translate the titles in the untouched example set, never user content.
const examples = [
  ["确认下周的项目排期", "Next week’s project timeline"],
  ["设计方案反馈", "Design feedback"],
  ["回复影展邀请", "Photography exhibition invitation"],
  ["商务合作初步沟通", "Exploring a partnership"],
]
export function chatTitle(c: { id: string; title: string }, en: boolean) {
  const item = /^example-\d$/.test(c.id) && examples[Number(c.id.slice(-1))]
  return en && item && item[0] === c.title ? item[1] : c.title
}
