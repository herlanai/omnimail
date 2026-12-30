import { useLayoutEffect, useRef, useState } from "react"
import { Surface } from "@openvibekit/ceraui"
import { getError } from "./api"
import "./stream-preview.css"

// Keep partial text separate from the last successful result. Only a completed
// request for the still-open dialog may update an editor or save a summary.
export function useStreamPreview(setError: (message: string) => void) {
  const request = useRef<AbortController | null>(null)
  const [busy, setBusy] = useState(false)
  const [preview, setPreview] = useState("")
  useLayoutEffect(() => () => request.current?.abort(), [])

  function cancel() {
    request.current?.abort()
    request.current = null
    setBusy(false)
    setPreview("")
  }

  async function run<T>(
    task: (show: (text: string) => void, signal: AbortSignal) => Promise<T>,
    complete: (answer: T) => void,
  ) {
    if (request.current) return
    request.current = new AbortController()
    const { signal } = request.current
    setBusy(true)
    setError("")
    try {
      const answer = await task((text) => {
        if (!signal.aborted) setPreview(text)
      }, signal)
      if (!signal.aborted) complete(answer)
    } catch (e) {
      if (!signal.aborted) setError(getError(e))
    } finally {
      if (!signal.aborted) {
        request.current = null
        setBusy(false)
        setPreview("")
      }
    }
  }

  return { busy, preview, run, cancel }
}

export function StreamPreview({ text, label }: { text: string; label: string }) {
  const area = useRef<HTMLDivElement>(null)
  const follow = useRef(true)
  useLayoutEffect(() => {
    if (area.current && follow.current) area.current.scrollTop = area.current.scrollHeight
  }, [text])

  return (
    <Surface className="stream-preview" finish="inset" role="region" aria-label={label} aria-busy>
      <strong>{label}</strong>
      <div
        ref={area}
        dir="auto"
        tabIndex={0}
        onScroll={({ currentTarget: el }) => {
          follow.current = el.scrollHeight - el.clientHeight - el.scrollTop < 12
        }}
      >
        {text}
      </div>
    </Surface>
  )
}
