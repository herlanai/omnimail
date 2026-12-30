// Decode only complete characters in a JSON string. The final typed result
// (never the preview) supplies the actual draft, validated citations and links.
function partialField(raw: string, key: "body" | "subject" | "summary") {
  const found = new RegExp('(?:^|[,{])\\s*"' + key + '"\\s*:\\s*"', "i").exec(raw)
  if (!found) return ""
  const rest = raw.slice(found.index + found[0].length)
  const content = /^(?:[^"\\]|\\(?:["\\/bfnrt]|u[0-9a-f]{4}))*/i.exec(rest)![0]
  try {
    return (JSON.parse('"' + content + '"') as string).replace(/[\ud800-\udbff]$/, "")
  } catch {
    return ""
  }
}

export function streamPreview(raw: string, mode: string) {
  if (mode === "chat") {
    return [partialField(raw, "subject"), partialField(raw, "body")].filter(Boolean).join("\n\n")
  }
  if (mode === "summarize" && /^[\s]*[`{\[]/.test(raw)) return partialField(raw, "summary")
  return raw
}
