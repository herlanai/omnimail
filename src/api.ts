import { OmniWebClient, OmniWebError, OmniWebStreams } from "@omnigo/client"
import { feedback } from "./feedback"
import type { Folder, InboxSummary } from "./folders"
import { streamPreview } from "./stream-preview"
import type { Services, Streams } from "./services.gen"

export type State = Services["app.state"]["output"]
export type Account = NonNullable<State["accounts"]>[number]
export type Chat = NonNullable<Services["mail.chat"]["output"]["chat"]>
export type Draft = Services["mail.save"]["input"]["draft"]
export type Message = NonNullable<Services["mail.list"]["output"]["messages"]>[number]
export type Schedule = Services["calendar.save"]["input"]["event"]
export type Letter = NonNullable<Services["mail.compose"]["input"]["letter"]>
export type SettingsTab = "accounts" | "add" | "model"
export type Session = {
  state: State
  account: Account
  refresh: () => Promise<void>
  settings: (tab: SettingsTab) => void
  select: (email: string) => void
  inboxes: InboxSummary[]
  openIncoming: (email: string, folder: Folder) => void
  openContacts: (sender?: { name: string; email: string }) => void
  calendar: {
    select: (date: string, id?: string) => void
    show: (event: Schedule) => void
    revision: number
    dismissed: Set<string>
  }
}
const api = new OmniWebClient<Services>()
class PartialBatchError extends Error {
  count: number
  constructor(message: string, count: number) {
    super(message)
    this.count = count
  }
}
export const unconfirmedSend = "发送结果未确认，请先在原邮箱核实，避免重复发送"
export async function call<K extends keyof Services>(
  method: K,
  input: Services[K]["input"],
  signal?: AbortSignal,
): Promise<Services[K]["output"]> {
  let result: Services[K]["output"]
  try {
    result = await api.call(method, input, {
      signal,
      timeoutMs:
        method === "mail.send" || method === "account.connect" || method === "account.test" ? 180000 : 105000,
    })
  } catch (e) {
    if (e instanceof OmniWebError && e.code === "too_large") {
      throw new Error("邮件内容过长，请精简后再试。")
    }
    if (method === "mail.send" || method === "mail.receipt") throw new Error(unconfirmedSend)
    throw new Error("与 OmniMail 的连接已中断，请检查服务后重试。若刚刚写信，请先查看草稿箱。")
  }
  if ("error" in result && result.error) {
    if (
      (method === "mail.deleteBatch" || method === "mail.readFolder") &&
      "count" in result &&
      result.count > 0
    )
      throw new PartialBatchError(result.error, result.count)
    throw new Error(result.error)
  }
  return result
}
const streams = new OmniWebStreams<Streams>()
// Keep each preview on its request's channel. Never repeat an interrupted chat
// on the unary endpoint, since the server may already have saved its draft.
export async function streamCall<K extends keyof Streams>(
  method: K,
  input: Streams[K]["input"],
  onPreview: (text: string) => void,
  signal?: AbortSignal,
): Promise<Streams[K]["output"]> {
  const controller = new AbortController()
  const abort = () => controller.abort()
  const timeout = window.setTimeout(abort, 105000)
  signal?.addEventListener("abort", abort)
  if (signal?.aborted) abort()
  let frame: number | undefined
  let raw = ""
  const mode = "mode" in input ? input.mode : "chat"
  let result: Streams[K]["output"]
  try {
    const channel = streams.call(method, input, { signal: controller.signal })
    for await (const delta of channel) {
      raw += delta
      if (frame === undefined) {
        frame = requestAnimationFrame(() => {
          frame = undefined
          if (!controller.signal.aborted) onPreview(streamPreview(raw, mode))
        })
      }
    }
    result = await channel.result
  } catch (error) {
    if (error instanceof OmniWebError && error.code === "too_large")
      throw new Error("邮件内容过长，请精简后再试。")
    if (controller.signal.aborted) throw new Error("写作已取消或超时。")
    throw new Error("与 OmniMail 的连接已中断，请检查服务后重试。若刚刚写信，请先查看草稿箱。")
  } finally {
    if (frame !== undefined) cancelAnimationFrame(frame)
    window.clearTimeout(timeout)
    signal?.removeEventListener("abort", abort)
  }
  if (result.error) throw new Error(result.error)
  return result
}

export function getError(error: unknown) {
  const en = document.documentElement.lang === "en"
  const message = feedback(error instanceof Error ? error.message : "操作失败，请稍后重试", en)
  if (!(error instanceof PartialBatchError)) return message
  const { count } = error
  return en
    ? `Processed ${count} ${count === 1 ? "message" : "messages"}. ${message}`
    : `已处理 ${count} 封邮件。${message}`
}

// Keep normal requests on the typed RPC path. Split large payloads into chunks
// below OmniGo's native request limit, including JSON and base64 overhead.
async function uploadIfLarge(value: Letter | NonNullable<Message["aiSummary"]>) {
  const bytes = new TextEncoder().encode(JSON.stringify(value))
  if (bytes.length < 55_000) return
  let key = ""
  const size = 42 * 1024
  for (let offset = 0; offset < bytes.length; offset += size) {
    const data = btoa(String.fromCharCode(...bytes.subarray(offset, offset + size)))
    key = (await call("mail.upload", { key, offset, data })).key
  }
  return key
}

export async function saveSummary(
  query: Pick<Message, "folder" | "id" | "date"> & { email: string },
  summary: NonNullable<Message["aiSummary"]>,
) {
  const upload = await uploadIfLarge(summary)
  await call("mail.saveSummary", upload ? { ...query, upload } : { ...query, summary })
}

export async function writeLetter(letter: Letter, send: boolean) {
  const upload = await uploadIfLarge(letter)
  const input = upload ? { upload } : { letter }
  if (!send) return call("mail.compose", input)
  // Only the first call can submit mail. Subsequent requests just wait for
  // this job's receipt, even when SMTP takes longer than the desktop RPC limit.
  let receipt = await call("mail.send", { ...input, confirm: true })
  while (receipt.job) receipt = await call("mail.receipt", { job: receipt.job })
  if (!receipt.id) throw new Error(unconfirmedSend)
  return receipt
}

export async function readMessage(input: Services["mail.read"]["input"]): Promise<Message | undefined> {
  const result = await call("mail.read", input)
  if (!result.download) return result.messages?.[0]
  const decoder = new TextDecoder()
  let json = "",
    offset = 0
  while (true) {
    const { data, done } = await call("mail.download", { key: result.download, offset })
    if (!data) throw new Error("邮件传输已中断，请重新打开邮件或重试")
    // Avoid building an intermediate JS array and invoking a callback per byte.
    const binary = atob(data)
    const bytes = new Uint8Array(binary.length)
    for (let i = 0; i < bytes.length; i++) bytes[i] = binary.charCodeAt(i)
    offset += bytes.byteLength
    json += decoder.decode(bytes, { stream: !done })
    if (done) return JSON.parse(json) as Message
  }
}
