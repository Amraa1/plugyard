import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react"
import { ArrowDownLeft, ArrowDownToLine, ArrowUpRight, Copy, Download, Info, Pause, Play, X } from "lucide-react"
import { useVirtualizer } from "@tanstack/react-virtual"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import { Exchanges, logView, shows, type Exchange, type LogLine, type LogView } from "./exchanges"
import { compare, type InventoryState } from "./inventory"
import { chargerKey } from "./lifecycle"
import { format, messages } from "./messages"
import { Notice } from "./notice"
import { jsonLines, plain, redacted } from "./redact"
import { managementRequest } from "./session"
import { terms } from "./terms"
import "./logs.css"

const JsonView = lazy(() => import("./json-view"))
const text = messages.logs
const interval = 1000
const rowHeight = 52
const names = { csms: terms.csms, ocpp: terms.ocpp }
const icons = { event: Info, sent: ArrowUpRight, received: ArrowDownLeft }

// useLog reads new log lines while the page is visible and not paused. The
// server reads files, so this never holds up a charger.
function useLog({ site, charger }: LogView, paused: boolean, onExpired: () => void) {
  const [exchanges, setExchanges] = useState<Exchange[]>()
  const [skipped, setSkipped] = useState(false)
  const [problem, setProblem] = useState(false)
  const kept = useRef({ from: "", log: new Exchanges(), read: undefined as unknown })
  const from = JSON.stringify([site, charger])
  useEffect(() => {
    if (kept.current.from !== from) {
      kept.current = { from, log: new Exchanges(), read: undefined }
      setExchanges(undefined)
      setSkipped(false)
    }
    if (paused) return
    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    async function read() {
      const { current } = kept
      if (!document.hidden) {
        try {
          const response = await managementRequest("/_ui/logs", {
            method: "POST", headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ site, id: charger, read: current.read }), signal: controller.signal,
          })
          if (response.status === 401 || response.status === 403) return onExpired()
          if (!response.ok) throw Error()
          const answer: { lines: LogLine[]; read: unknown; skipped: boolean } = await response.json()
          if (controller.signal.aborted) return
          const first = current.read === undefined
          current.read = answer.read
          if (answer.lines.length || first) {
            current.log.add(answer.lines)
            setExchanges(current.log.list)
          }
          if (answer.skipped || current.log.dropped) setSkipped(true)
          setProblem(false)
        } catch {
          if (controller.signal.aborted) return
          setProblem(true)
        }
      }
      timer = setTimeout(read, interval)
    }
    void read()
    return () => {
      controller.abort()
      clearTimeout(timer)
    }
  }, [site, charger, from, paused, onExpired])
  return { exchanges, skipped, problem }
}

function clock(time: string) {
  return new Date(time).toLocaleTimeString(undefined, {
    hourCycle: "h23", hour: "2-digit", minute: "2-digit", second: "2-digit", fractionalSecondDigits: 3,
  })
}

function direction(kind: LogLine["kind"]) {
  return format(text.directions[kind], names)
}

function title({ line, action }: Exchange) {
  return line.kind === "event" ? line.text : action || text.unmatched
}

function Frame({ label, line }: { label: string; line: LogLine }) {
  const [raw, setRaw] = useState(false)
  const [copied, setCopied] = useState(false)
  const formatted = useMemo(() => {
    try {
      return JSON.stringify(JSON.parse(line.text), null, 2)
    } catch { /* Shown as it was logged. */ }
  }, [line.text])
  return (
    <section aria-label={label}>
      <div className="flex flex-wrap items-center gap-1">
        <h3>{label}</h3>
        <small className="mr-auto tabular-nums">{clock(line.time)}</small>
        {formatted && (
          <Button variant="ghost" size="sm" aria-pressed={raw} onClick={() => setRaw(!raw)}>{text.raw}</Button>
        )}
        <Button variant="ghost" size="sm" onClick={() => {
          const [{ text }] = redacted([line])
          void navigator.clipboard.writeText(raw || !formatted ? text : JSON.stringify(JSON.parse(text), null, 2))
            .then(() => setCopied(true), () => {})
        }}><Copy data-icon="inline-start" /><span aria-live="polite">{copied ? text.copied : text.copy}</span></Button>
      </div>
      {raw || !formatted ? <pre tabIndex={0} aria-label={label}>{line.text}</pre> : (
        <Suspense fallback={<pre>{formatted}</pre>}><JsonView label={label} text={formatted} /></Suspense>
      )}
    </section>
  )
}

function Inspect({ exchange, onClose }: { exchange: Exchange; onClose: () => void }) {
  const { line, reply, action, result, took } = exchange
  return (
    <aside className="exchange" aria-label={text.details}>
      <div className="flex items-start gap-2">
        <div className="mr-auto min-w-0">
          <h2>{line.kind === "event" ? text.event : action || text.unmatched}</h2>
          <small className="break-all">{format(text.where, { id: line.id, site: line.site })} · {direction(line.kind)}</small>
        </div>
        <Button variant="ghost" size="icon-sm" title={text.close} aria-label={text.close} onClick={onClose}><X /></Button>
      </div>
      {line.kind === "event" ? <p className="text-sm break-words">{line.text}</p> : (
        <>
          {action ? <Frame label={text.request} line={line} /> : <Frame label={text.reply} line={line} />}
          {reply ? <Frame label={text.reply} line={reply} /> : action && <p className="text-sm text-muted-foreground">{text.waiting}</p>}
          {took !== undefined && <small>{format(text.took, { result: result!, ms: took })}</small>}
        </>
      )}
    </aside>
  )
}

// Share copies or saves the entries that the filters show.
function Share({ rows }: { rows: Exchange[] }) {
  const [done, setDone] = useState("")
  const lines = () => redacted(rows.flatMap(({ line, reply }) => (reply ? [line, reply] : [line]))
    .sort((a, b) => Date.parse(a.time) - Date.parse(b.time)))
  return (
    <>
      <small role="status">{done}</small>
      <Button variant="outline" size="sm" disabled={rows.length === 0} onClick={() => {
        navigator.clipboard.writeText(plain(lines())).then(() => setDone(format(text.copiedAll, { count: rows.length })),
          () => setDone(text.copyFailed))
      }}><Copy data-icon="inline-start" />{text.copyAll}</Button>
      <Button variant="outline" size="sm" disabled={rows.length === 0} onClick={() => {
        const url = URL.createObjectURL(new Blob([jsonLines(lines())], { type: "application/x-ndjson" }))
        const link = document.createElement("a")
        link.href = url
        link.download = "plugyard-logs-" + new Date().toISOString().slice(0, 19).replaceAll(":", "") + ".jsonl"
        link.click()
        setTimeout(() => URL.revokeObjectURL(url), 1000)
        setDone(format(text.exported, { count: rows.length }))
      }}><Download data-icon="inline-start" />{text.export}</Button>
    </>
  )
}

export function LogsPage({ state }: { state: InventoryState }) {
  const [view, setView] = useState(logView.get)
  const [paused, setPaused] = useState(false)
  const [follow, setFollow] = useState(true)
  const [open, setOpen] = useState<number>()
  const { exchanges, skipped, problem } = useLog(view, paused, state.expire)
  const list = useRef<HTMLDivElement>(null)

  function change(next: Partial<LogView>) {
    setView((previous) => logView.set({ ...previous, ...next }))
    setFollow(true)
  }
  const rows = useMemo(() => exchanges?.filter((exchange) => shows(exchange, view)) ?? [], [exchanges, view])
  const actions = useMemo(() => {
    const found = new Set(exchanges?.map((exchange) => exchange.action).filter(Boolean))
    if (view.action) found.add(view.action)
    return [...found].sort()
  }, [exchanges, view.action])
  const sites = state.snapshot?.sites.filter((site) => site.name) ?? []
  const virtual = useVirtualizer({
    count: rows.length, getScrollElement: () => list.current, estimateSize: () => rowHeight, overscan: 12,
    getItemKey: (index) => rows[index].key,
  })
  useEffect(() => {
    if (follow && rows.length) list.current?.scrollTo(0, rows.length * rowHeight)
  }, [follow, rows])
  const selected = exchanges?.find((exchange) => exchange.key === open)

  return (
    <div className="logs">
      <div className="flex flex-wrap items-center gap-2">
        <h1 className="mr-auto">{messages.pages.logs}</h1>
        <Share rows={rows} />
        <Button variant="outline" size="sm" onClick={() => setPaused(!paused)}>
          {paused ? <Play data-icon="inline-start" /> : <Pause data-icon="inline-start" />}
          {paused ? text.resume : text.pause}
        </Button>
      </div>
      <div className="flex flex-wrap gap-2">
        <Input type="search" aria-label={text.search} placeholder={text.search} className="w-52" value={view.search}
          onChange={(event) => change({ search: event.target.value })} />
        <NativeSelect aria-label={text.site} value={view.site} onChange={(event) => change({ site: event.target.value, charger: "" })}>
          <NativeSelectOption value="">{text.allSites}</NativeSelectOption>
          {sites.map((site) => <NativeSelectOption key={site.ref} value={site.name}>{site.name}</NativeSelectOption>)}
        </NativeSelect>
        <NativeSelect aria-label={text.charger} value={view.charger && chargerKey({ site: view.site, id: view.charger })}
          onChange={(event) => {
            const [site, charger] = event.target.value ? JSON.parse(event.target.value) : [view.site, ""]
            change({ site, charger })
          }}>
          <NativeSelectOption value="">{text.allChargers}</NativeSelectOption>
          {sites.filter((site) => !view.site || site.name === view.site).flatMap((site) => (
            [...site.chargers].sort((a, b) => compare(a.id, b.id)).map(({ id }) => (
              <NativeSelectOption key={chargerKey({ site: site.name, id })} value={chargerKey({ site: site.name, id })}>
                {view.site ? id : format(text.where, { id, site: site.name })}
              </NativeSelectOption>
            ))
          ))}
        </NativeSelect>
        <NativeSelect aria-label={text.show} value={view.show} onChange={(event) => change({ show: event.target.value as LogView["show"] })}>
          <NativeSelectOption value="">{text.everything}</NativeSelectOption>
          {(["sent", "received", "event"] as const).map((kind) => (
            <NativeSelectOption key={kind} value={kind}>{kind === "event" ? text.events : direction(kind)}</NativeSelectOption>
          ))}
        </NativeSelect>
        <NativeSelect aria-label={text.action} value={view.action} onChange={(event) => change({ action: event.target.value })}>
          <NativeSelectOption value="">{text.allActions}</NativeSelectOption>
          {actions.map((action) => <NativeSelectOption key={action} value={action}>{action}</NativeSelectOption>)}
        </NativeSelect>
      </div>
      {problem && <Notice role="alert">{text.failed}</Notice>}
      <p className="text-xs text-muted-foreground">
        {paused ? text.paused : text.live} {format(text.count, { count: rows.length })} {skipped && text.skipped} {text.hidden}
      </p>
      <div className="log-panes">
        <div className="relative min-h-0 min-w-0 flex-1">
          <div ref={list} className="log-list" role="group" aria-label={messages.pages.logs} tabIndex={0} onScroll={(event) => {
            const { scrollHeight, scrollTop, clientHeight } = event.currentTarget
            setFollow(scrollHeight - scrollTop - clientHeight < rowHeight)
          }}>
            {exchanges && rows.length === 0 && <p>{exchanges.length ? text.noMatch : text.empty}</p>}
            <ul style={{ height: virtual.getTotalSize() }}>
              {virtual.getVirtualItems().map((item) => {
                const exchange = rows[item.index]
                const { line, result, failed, took, action } = exchange
                const Icon = icons[line.kind]
                return (
                  <li key={item.key} style={{ height: rowHeight, transform: `translateY(${item.start}px)` }}>
                    <button type="button" aria-pressed={exchange.key === open} data-kind={line.kind}
                      onClick={() => setOpen(exchange.key === open ? undefined : exchange.key)}>
                      <time dateTime={line.time}>{clock(line.time)}</time>
                      <Icon size={15} aria-hidden="true" />
                      <span>
                        <strong>{title(exchange)}</strong>
                        <small>{format(text.where, { id: line.id, site: line.site })} · {direction(line.kind)}</small>
                      </span>
                      {line.kind !== "event" && (
                        <span data-failed={failed}>
                          {result ?? (action ? text.pending : "")}
                          {took !== undefined && <small>{format(text.ms, { ms: took })}</small>}
                        </span>
                      )}
                    </button>
                  </li>
                )
              })}
            </ul>
          </div>
          {!follow && (
            <Button size="sm" className="absolute right-5 bottom-4 shadow" onClick={() => setFollow(true)}>
              <ArrowDownToLine data-icon="inline-start" />{text.latest}
            </Button>
          )}
        </div>
        {selected && <Inspect key={selected.key} exchange={selected} onClose={() => setOpen(undefined)} />}
      </div>
    </div>
  )
}
