import type { ChargerRef } from "./router"

export type LogLine = { site: string; id: string; time: string; kind: "event" | "sent" | "received"; text: string }

// An event, or an OCPP request with its reply. A reply whose request was not
// read stands alone.
export type Exchange = {
  key: number
  line: LogLine
  action: string
  reply?: LogLine
  failed?: boolean
  result?: string
  // Milliseconds until the reply.
  took?: number
}

const call = 2, callResult = 3, callError = 4

function parse(text: string): unknown[] | undefined {
  try {
    const frame = JSON.parse(text)
    if (Array.isArray(frame) && frame.length > 1) return frame
  } catch { /* A charger can log what it could not read. */ }
}

function status(frame: unknown[]): Pick<Exchange, "result" | "failed"> {
  if (frame[0] === callError) return { result: String(frame[2]), failed: true }
  const body = (frame[2] ?? {}) as Record<string, { status?: unknown } | string | undefined>
  const nested = [body.idTagInfo, body.idTokenInfo].find((info) => typeof info === "object")
  const value = body.status ?? (typeof nested === "object" ? nested.status : undefined)
  return typeof value === "string" ? { result: value } : { result: "OK" }
}

// Exchanges joins log lines as they arrive, keeping the newest.
export class Exchanges {
  list: Exchange[] = []
  dropped = false
  private waiting = new Map<string, Exchange>()
  private next = 0
  constructor(private readonly limit = 5000) {}

  add(lines: LogLine[]) {
    for (const line of lines) {
      const frame = line.kind === "event" ? undefined : parse(line.text)
      const type = frame?.[0]
      const key = (kind: string) => JSON.stringify([line.site, line.id, kind, frame?.[1]])
      if (frame && (type === callResult || type === callError)) {
        const name = key(line.kind === "sent" ? "received" : "sent")
        const request = this.waiting.get(name)
        if (request) {
          this.waiting.delete(name)
          request.reply = line
          request.took = Math.max(0, Date.parse(line.time) - Date.parse(request.line.time))
          Object.assign(request, status(frame))
          continue
        }
        this.list.push({ key: this.next++, line, action: "", ...status(frame) })
        continue
      }
      const exchange: Exchange = { key: this.next++, line, action: type === call ? String(frame![2]) : "" }
      if (type === call) this.waiting.set(key(line.kind), exchange)
      this.list.push(exchange)
    }
    if (this.list.length > this.limit * 1.2) {
      this.list = this.list.slice(-this.limit)
      const oldest = this.list[0].key
      for (const [name, exchange] of this.waiting) if (exchange.key < oldest) this.waiting.delete(name)
      this.dropped = true
    } else this.list = [...this.list]
  }
}

export type LogView = { charger: string; site: string; show: "" | LogLine["kind"]; action: string; search: string }
const everything: LogView = { charger: "", site: "", show: "", action: "", search: "" }

// The filters stay for as long as the tab, so that leaving the page and
// coming back changes nothing.
let view = everything
export const logView = {
  get: () => view,
  set: (next: LogView) => (view = next),
  only: ({ site, id }: ChargerRef) => (view = { ...everything, site, charger: id }),
}

export function shows(exchange: Exchange, { show, action, search }: LogView) {
  if (show && exchange.line.kind !== show) return false
  if (action && exchange.action !== action) return false
  if (!search.trim()) return true
  const text = [exchange.line.id, exchange.line.site, exchange.line.text, exchange.reply?.text, exchange.result].join("\n").toLowerCase()
  return search.toLowerCase().trim().split(/\s+/).every((word) => text.includes(word))
}
