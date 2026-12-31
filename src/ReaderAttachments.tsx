import { useState } from "react"
import { Dialog } from "@openvibekit/ceraui"
import { Download, Eye, File, FileText, Paperclip } from "lucide-react"
import type { Message } from "./api"
import { useLocale } from "./locale"
import { imageType } from "./ReaderImages"

type Attachment = NonNullable<Message["attachments"]>[number]

function size(bytes: number) {
  if (bytes < 1024) return bytes + " B"
  if (bytes < 1024 * 1024) return Math.ceil(bytes / 1024) + " KB"
  return (bytes / 1024 / 1024).toFixed(1) + " MB"
}

function FileCard({ file }: { file: Attachment }) {
  const { t } = useLocale()
  const [open, setOpen] = useState(false)
  const [failed, setFailed] = useState(false)
  const [text, setText] = useState("")
  const { data, name } = file
  const bytes = Math.floor((data.length * 3) / 4) - (data.endsWith("==") ? 2 : data.endsWith("=") ? 1 : 0)
  const image = !failed && imageType(data)
  const src = image ? "data:image/" + image + ";base64," + data : ""
  const readable = /\.(?:txt|md|log|csv|json|tsv)$/i.test(name) && bytes <= 1024 * 1024
  const preview = src || readable
  const label = t("预览附件 ", "Preview attachment ") + name
  function show() {
    if (!src && readable) {
      try {
        const raw = Uint8Array.from(atob(data), (c) => c.charCodeAt(0))
        setText(new TextDecoder("utf-8", { fatal: true }).decode(raw))
      } catch {
        setFailed(true)
      }
    }
    setOpen(true)
  }
  const description = (
    <>
      <span className="reader-file-symbol">
        {src ? (
          <img src={src} alt="" onError={() => setFailed(true)} loading="lazy" />
        ) : readable ? (
          <FileText size={20} />
        ) : (
          <File size={20} />
        )}
      </span>
      <span className="reader-file-info">
        <bdi>{name}</bdi>
        <small>{size(bytes)}</small>
      </span>
    </>
  )
  return (
    <li>
      {preview ? (
        <button aria-label={label} aria-haspopup="dialog" title={label} onClick={show}>
          {description}
          <Eye size={16} />
        </button>
      ) : (
        <div title={name}>{description}</div>
      )}
      <a
        aria-label={name}
        title={t("下载附件 ", "Download attachment ") + name}
        href={"data:application/octet-stream;base64," + data}
        download={name}
      >
        <Download size={16} />
      </a>
      {open && (
        <Dialog
          open
          title={t("附件预览", "Attachment preview")}
          closeLabel={t("关闭", "Close")}
          onOpenChange={setOpen}
          className="reader-file-dialog"
        >
          <bdi>{name}</bdi>
          {failed ? (
            <p role="alert">{t("无法预览此文件，请下载后查看。", "Download this file to view it.")}</p>
          ) : src ? (
            <img src={src} alt={name} onError={() => setFailed(true)} />
          ) : (
            <pre dir="auto">{text}</pre>
          )}
        </Dialog>
      )}
    </li>
  )
}

export function ReaderAttachments({ files }: { files: Attachment[] }) {
  const { t } = useLocale()
  return (
    <section className="reader-files" aria-label={t("邮件附件", "Message attachments")}>
      <h3>
        <Paperclip size={15} />
        {t("附件", "Attachments")}
        <span>{files.length}</span>
      </h3>
      <ul className="mail-files">
        {files.map((file, i) => (
          <FileCard key={i} file={file} />
        ))}
      </ul>
    </section>
  )
}
