import { expect, type Page, type Route } from "@playwright/test"
import type { Streams } from "../src/services.gen"

export const rpcPattern = "**/omniweb/v1/{call,stream}"

// Mark a value with askAt to pause delivery until the test answers /stream/ack.
// This exercises the SDK's backpressure while the final result is still pending.
export function fulfillStream(route: Route, result: unknown, values: string[] = [], askAt?: number) {
  const { id } = route.request().postDataJSON()
  const frames = [
    { kind: "ready", token: "a".repeat(64) },
    ...values.map((data, index) => ({ kind: "value", seq: index + 1, data, ask: index + 1 === askAt })),
    { kind: "end" },
    { kind: "result", result },
  ]
  return route.fulfill({
    contentType: "application/x-ndjson",
    body: frames.map((frame) => JSON.stringify({ v: 1, id, ...frame }) + "\n").join(""),
  })
}

export async function pauseWriting(
  page: Page,
  mode: string,
  deltas: string[],
  result: Streams["mail.writing"]["output"],
) {
  let pause!: (route: Route) => void
  const paused = new Promise<Route>((resolve) => {
    pause = resolve
  })
  await page.route("**/omniweb/v1/stream/ack", pause, { times: 1 })
  await page.route(
    "**/omniweb/v1/stream",
    (route) => {
      expect(route.request().postDataJSON()).toMatchObject({ method: "mail.writing", params: { mode } })
      return fulfillStream(route, result, [...deltas, ""], deltas.length + 1)
    },
    { times: 1 },
  )
  return async () => {
    const ack = await paused
    expect(ack.request().postDataJSON().seq).toBe(deltas.length + 1)
    await ack.fulfill({ status: 204 })
  }
}
