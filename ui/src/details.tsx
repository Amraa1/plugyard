import { useEffect, useRef, useState, type ReactNode } from "react"
import { ArrowLeft, Maximize2, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { chargerRows, findRow } from "./charger-rows"
import type { InventoryState } from "./inventory"
import { Actions, ReportNotice, useLifecycle, type Action } from "./lifecycle"
import { format, messages } from "./messages"
import { Notice } from "./notice"
import { bootStatus, byEvse, Reading } from "./readings"
import { PageLink, type Address, type ChargerRef } from "./router"
import { managementRequest } from "./session"
import { energy, power, protocolName, terms } from "./terms"

const text = messages.details

type Fault = { kind?: string; code?: string; info?: string; vendorCode?: string }
type Details = {
  site: string; id: string; name: string; power: boolean; connection?: string; boot?: string
  protocol: string; endpoint?: string; vendor: string; model: string; firmware: string
  unavailable?: boolean; fault?: Fault
  connectors: {
    evse: number; connector: number; type: string; maxPowerW: number
    state?: string; status?: string; powerW?: number; meterWh?: number; unavailable?: boolean; fault?: Fault
    ev?: { soc: number; targetSoc: number }
    transaction?: { id?: string; startedAt?: string }
  }[]
}

const interval = 2000

// useDetails reads one charger again and again while the tab is visible,
// because the inventory carries states but no meter readings. The last
// readings stay when the charger cannot be read.
function useDetails({ site, id }: ChargerRef, seen: unknown, onExpired: () => void) {
  const [details, setDetails] = useState<{ value: Details; at: Date }>()
  const [problem, setProblem] = useState<"gone" | "unread">()
  useEffect(() => {
    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    async function read() {
      clearTimeout(timer)
      if (document.hidden) return
      try {
        const response = await managementRequest(
          "/_ui/charger?" + new URLSearchParams({ site, id }), { signal: controller.signal })
        if (response.status === 401 || response.status === 403) return onExpired()
        if (response.ok) {
          const value: Details = await response.json()
          if (controller.signal.aborted) return
          setDetails({ value, at: new Date() })
        }
        setProblem(response.ok ? undefined : response.status === 404 ? "gone" : "unread")
      } catch {
        if (controller.signal.aborted) return
        setProblem("unread")
      }
      if (!controller.signal.aborted) timer = setTimeout(read, interval)
    }
    // Returning to the tab reads at once. Without this check, a read that is
    // still on its way would leave two timers.
    const visible = () => {
      if (!document.hidden) void read()
    }
    void read()
    document.addEventListener("visibilitychange", visible)
    return () => {
      controller.abort()
      clearTimeout(timer)
      document.removeEventListener("visibilitychange", visible)
    }
    // A change in the inventory is worth reading at once.
  }, [site, id, seen, onExpired])
  return { details: details?.value, at: details?.at, problem }
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return <div><dt>{label}</dt><dd>{children}</dd></div>
}

function FaultFact({ fault }: { fault?: Fault }) {
  if (!fault) return null
  const parts = [fault.kind, fault.code, fault.info, fault.vendorCode].filter(Boolean)
  return (
    <Fact label={text.fault}>
      <Reading value="faulted" />
      {parts.length > 0 && <small>{parts.join(" · ")}</small>}
    </Fact>
  )
}

function percent(share: number) {
  return share.toLocaleString(undefined, { style: "percent" })
}

function Facts({ details: d }: { details: Details }) {
  return (
    <div className="facts">
      <section>
        <h2>{text.charger}</h2>
        <dl>
          <Fact label={text.connection}><Reading value={d.power ? d.connection : "stopped"} /></Fact>
          <Fact label={text.lastBoot}><span data-state={d.boot}>{bootStatus(d)}</span></Fact>
          <FaultFact fault={d.fault} />
          <Fact label={terms.csms}><code>{d.endpoint || "—"}</code></Fact>
          <Fact label={text.site}>{d.site}</Fact>
          <Fact label={text.name}>{d.name}</Fact>
          <Fact label={text.model}>{d.vendor} {d.model}</Fact>
          <Fact label={text.firmware}>{d.firmware || "—"}</Fact>
          <Fact label={text.protocol}>{protocolName(d.protocol)}</Fact>
        </dl>
        {d.unavailable && <p>{format(text.unavailable, { csms: terms.csms })}</p>}
      </section>
      {byEvse(d.connectors).map(([evse, connectors]) => (
        <section key={evse}>
          <h2>{format(text.evse, { evse: terms.evse, number: evse })}</h2>
          {connectors.map((k) => (
            <div key={k.connector} className="connector">
              <small>{format(text.connector, { number: k.connector, type: k.type, power: power(k.maxPowerW) })}</small>
              {k.state ? (
                <dl>
                  <Fact label={text.state}><Reading value={k.state} /></Fact>
                  <Fact label={format(text.status, { ocpp: terms.ocpp })}>{k.status || "—"}</Fact>
                  <FaultFact fault={k.fault} />
                  <Fact label={text.power}>{k.powerW === undefined ? "—" : power(k.powerW)}</Fact>
                  <Fact label={text.energy}>{k.meterWh === undefined ? "—" : energy(k.meterWh)}</Fact>
                  <Fact label={text.ev}>
                    {k.ev ? format(text.evValue, { soc: percent(k.ev.soc), target: percent(k.ev.targetSoc) }) : "—"}
                  </Fact>
                  <Fact label={text.transaction}>
                    {!k.transaction ? "—" : !k.transaction.startedAt ? k.transaction.id || text.transactionRunning
                      : format(text.transactionValue, {
                        id: k.transaction.id || text.transactionNoId,
                        time: new Date(k.transaction.startedAt).toLocaleTimeString(),
                      })}
                  </Fact>
                </dl>
              ) : null}
              {k.unavailable && <p>{format(text.unavailable, { csms: terms.csms })}</p>}
            </div>
          ))}
        </section>
      ))}
      {!d.power && <p>{text.off}</p>}
    </div>
  )
}

// The details of one charger, with the actions that its verified state allows.
function ChargerDetails({ charger, state, busy, onAct }: {
  charger: ChargerRef; state: InventoryState; busy: boolean; onAct: (action: Action) => void
}) {
  const row = findRow(chargerRows(state.snapshot?.sites, state.failed), charger)
  const { details, at, problem } = useDetails(charger, row?.charger, state.expire)
  if (problem === "gone") return <Notice role="status">{format(text.gone, charger)}</Notice>
  if (!details || !at) {
    return problem ? <Notice role="alert">{text.unread}</Notice>
      : <p role="status" className="p-5 text-sm text-muted-foreground">{text.reading}</p>
  }
  const stale = problem === "unread" || row?.stale
  const time = at.toLocaleTimeString()
  return (
    <>
      {stale && <Notice role="status">{format(text.stale, { time })}</Notice>}
      <div className="flex flex-wrap items-center gap-3 px-5 pt-4">
        {row?.live && !stale && (
          <Actions label={text.actions} names={messages.lifecycle.actions} chargers={[row.charger]} busy={busy}
            onAct={(op) => onAct({ op, chargers: [charger] })} />
        )}
        {!stale && <small className="ml-auto tabular-nums">{format(text.updated, { time })}</small>}
      </div>
      <Facts details={details} />
    </>
  )
}

export function Inspector({ charger, state, width, busy, navigate, onAct, onClose }: {
  charger: ChargerRef; state: InventoryState; width: number; busy: boolean
  navigate: (to: Address) => void; onAct: (action: Action) => void; onClose: () => void
}) {
  const label = format(text.panel, charger)
  return (
    <section id="inspector" className="inspector" style={{ width }} aria-label={label}>
      <div className="flex items-start gap-1 border-b px-5 py-3">
        <div className="mr-auto min-w-0">
          <h2 className="font-mono text-base font-semibold break-all">{charger.id}</h2>
          <small className="break-all">{charger.site}</small>
        </div>
        <Button asChild variant="ghost" size="icon-sm">
          <PageLink page={charger} navigate={navigate} title={text.openPage} aria-label={text.openPage}><Maximize2 /></PageLink>
        </Button>
        <Button variant="ghost" size="icon-sm" title={text.close} aria-label={text.close} onClick={onClose}><X /></Button>
      </div>
      <ChargerDetails key={label} charger={charger} state={state} busy={busy} onAct={onAct} />
    </section>
  )
}

export const inspectorWidth = { initial: 400, min: 300, max: 720 }

// The edge between the list and the details, moved by dragging or with the
// arrow keys.
export function ResizeHandle({ width, onResize }: { width: number; onResize: (width: number) => void }) {
  const { min, max } = inspectorWidth
  const start = useRef<{ x: number; width: number }>(undefined)
  const resize = (next: number) => onResize(Math.min(max, Math.max(min, Math.round(next))))
  const keys: Record<string, number> = { ArrowLeft: width + 24, ArrowRight: width - 24, Home: min, End: max }
  return (
    <div role="separator" aria-orientation="vertical" aria-label={text.resize} aria-controls="inspector" tabIndex={0}
      aria-valuenow={width} aria-valuemin={min} aria-valuemax={max} className="resize-handle"
      onKeyDown={(event) => {
        if (!Object.hasOwn(keys, event.key)) return
        event.preventDefault()
        resize(keys[event.key])
      }}
      onPointerDown={(event) => {
        event.currentTarget.setPointerCapture(event.pointerId)
        start.current = { x: event.clientX, width }
      }}
      onPointerMove={(event) => {
        if (start.current) resize(start.current.width + start.current.x - event.clientX)
      }}
      onLostPointerCapture={() => (start.current = undefined)} />
  )
}

export function ChargerPage({ charger, state, navigate }: {
  charger: ChargerRef; state: InventoryState; navigate: (to: Address) => void
}) {
  const { report, setReport } = state
  const lifecycle = useLifecycle({
    sites: state.snapshot?.sites ?? [], refresh: state.refresh, expire: state.expire, setReport,
  })
  return (
    <div className="charger-page">
      <PageLink page="chargers" navigate={navigate} className="flex w-fit items-center gap-1.5 text-sm text-muted-foreground">
        <ArrowLeft size={14} />{text.back}
      </PageLink>
      <h1 className="font-mono">{charger.id}</h1>
      <ReportNotice report={report} setReport={setReport} />
      {lifecycle.dialog}
      <div className="overflow-hidden rounded-xl border">
        <ChargerDetails charger={charger} state={state} busy={lifecycle.busy} onAct={lifecycle.act} />
      </div>
    </div>
  )
}
