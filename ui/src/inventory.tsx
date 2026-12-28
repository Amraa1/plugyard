import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import {
  ChevronRight, CircleAlert, CircleCheck, Clock, PauseCircle, Play, RefreshCw, RotateCw, Square, Trash2, WifiOff, X, Zap,
} from "lucide-react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Confirm, perform, targets, type Action, type Op, type Report } from "./lifecycle"
import { format, messages } from "./messages"
import { Notice } from "./notice"
import { managementRequest } from "./session"
import { protocolName, terms } from "./terms"
import "./inventory.css"

const text = messages.inventory

type Connector = { evse: number; connector: number; state: string; fault?: boolean; transaction?: boolean }
export type Charger = {
  id: string
  name: string
  model?: string
  protocol?: string
  endpoint?: string
  power: boolean | null
  connection?: string
  boot?: string
  fault?: boolean
  connectors?: Connector[]
}
export type Site = {
  ref: string
  name: string
  status: keyof typeof text.statuses
  savedIssue?: keyof typeof text.issues
  speed?: number
  standalone?: boolean
  unsaved?: boolean
  chargers: Charger[]
}
type Observation = Site & { observed: Date; stale?: boolean; previousReadings?: Charger[] }
type Snapshot = { sites: Observation[]; time: Date }
type InventorySnapshot = { revision: number; sites: Site[] }
type InventoryDelta = { revision: number; removed?: string[]; upserted?: Site[] }

function reconcile(sites: Site[], previous?: Snapshot): Snapshot {
  const time = new Date()
  const prior = new Map(previous?.sites.map((site) => [site.ref, site]))
  return {
    time,
    sites: sites.map((site) => {
      const last = prior.get(site.ref)
      const readings =
        last?.previousReadings ??
        (last?.status === "running" || last?.status === "stopped" ? last.chargers : undefined)
      if (last && readings?.length && ["unresponsive", "unknown", "incompatible"].includes(site.status)) {
        return {
          ...site,
          name: site.name || last.name,
          observed: last.observed,
          previousReadings: readings,
          stale: true,
        }
      }

      return { ...site, observed: time }
    }),
  }
}

function applyDelta(previous: Snapshot | undefined, delta: InventoryDelta): Snapshot {
  if (!previous) return reconcile(delta.upserted ?? [])
  const removed = new Set(delta.removed ?? [])
  const upserted = new Map((delta.upserted ?? []).map((site) => [site.ref, site]))
  const rows = previous.sites
    .filter((site) => !removed.has(site.ref))
    .map((site) => upserted.get(site.ref) ?? site)
  for (const site of upserted.values()) {
    if (!rows.some((row) => row.ref === site.ref)) rows.push(site)
  }
  return reconcile(rows, previous)
}

function displayName(site: Site) {
  return site.name || format(text.unidentified, { ref: site.ref })
}

function totals(site: Observation) {
  const rows = site.chargers
  if (site.stale) return format(text.staleTotals, { time: site.observed.toLocaleTimeString() })
  const count = format(rows.length === 1 ? text.charger : text.chargers, { count: rows.length })
  if (site.status !== "running" && site.status !== "stopped")
    return rows.length ? format(text.savedTotals, { chargers: count }) : text.noTotals
  const parts = [count]
  if (site.status === "running") {
    parts.push(
      format(text.online, { count: rows.filter((c) => c.connection === "online").length }),
      format(text.charging, {
        count: rows.filter((c) => c.connectors?.some((k) => k.state === "charging")).length,
      }),
      format(text.faulted, {
        count: rows.filter((c) => c.fault || c.connectors?.some((k) => k.fault || k.state === "faulted")).length,
      }),
    )
  }
  if (site.speed) parts.push(format(text.speed, { speed: site.speed }))
  return parts.join(" · ")
}

function Reading({ value }: { value?: string }) {
  if (!value) return <>—</>
  const icons: Record<string, typeof Zap> = {
    charging: Zap,
    offline: WifiOff,
    off: PauseCircle,
    connecting: Clock,
    faulted: CircleAlert,
    online: CircleCheck,
    idle: CircleCheck,
  }
  const Icon = Object.hasOwn(icons, value) ? icons[value] : null
  return (
    <span className="reading" data-state={value}>
      {Icon && <Icon size={14} />}
      {value[0].toUpperCase() + value.slice(1)}
    </span>
  )
}

function EvseReadings({ rows }: { rows?: Connector[] }) {
  if (!rows?.length) return <>—</>
  const groups = new Map<number, Connector[]>()
  for (const row of rows) {
    const group = groups.get(row.evse) ?? []
    group.push(row)
    groups.set(row.evse, group)
  }
  return Array.from(groups, ([evse, group]) => (
    <div key={evse}>
      {group.map((k) => (
        <div className="flex flex-wrap items-center gap-2" key={k.connector}>
          <small>
            {terms.evse} {evse}
            {group.length > 1 ? " · C" + k.connector : ""}
          </small>
          <Reading value={k.state} />
          {k.fault && k.state !== "faulted" && <Reading value="faulted" />}
        </div>
      ))}
    </div>
  ))
}

function ChargerRow({ charger: c }: { charger: Charger }) {
  const boot =
    c.boot && (c.connection === "offline" || (c.boot === "Accepted" && c.connection !== "online"))
      ? format(text.previously, { status: c.boot.toLowerCase() })
      : c.boot
  return (
    <details className="charger">
      <summary className="unit">
        <div className="flex items-center gap-1">
          <ChevronRight size={14} />
          <div>
            <strong className="font-mono">{c.id}</strong>
            <small>{c.name}</small>
            {c.fault && <small className="fault">{text.chargerFault}</small>}
          </div>
        </div>
        <div>
          <span className="compact-label">{text.modelColumn} · </span>
          {c.model || "—"}
          <small>{c.protocol ? protocolName(c.protocol) : "—"}</small>
        </div>
        <div>
          <span className="compact-label">{text.powerColumn} · </span>
          {c.power === null ? "—" : c.power ? text.on : <Reading value="off" />}
        </div>
        <div>
          <Reading value={c.connection} />
          <small data-state={c.boot}>
            <span className="compact-label">{text.lastBoot} · </span>
            {boot || "—"}
          </small>
        </div>
        <div>
          <EvseReadings rows={c.connectors} />
        </div>
      </summary>
      <div className="endpoint">
        {format(text.savedCSMS, { csms: terms.csms })} <code>{c.endpoint || "—"}</code>
      </div>
    </details>
  )
}

const actionIcons = { start: Play, stop: Square, restart: RotateCw, remove: Trash2 }

// The actions that would change at least one of the chargers.
function Actions({ label, names, chargers, only = ["start", "stop", "restart", "remove"], busy, onAct }: {
  label: string; names: Record<Op, string>; chargers: Charger[]; only?: Op[]; busy: boolean; onAct: (op: Op) => void
}) {
  return (
    <div role="group" aria-label={label} className="flex flex-wrap gap-2">
      {only.filter((op) => targets(op, chargers).length > 0).map((op) => {
        const Icon = actionIcons[op]
        return (
          <Button key={op} variant="outline" size="sm" disabled={busy} onClick={() => onAct(op)}>
            <Icon data-icon="inline-start" />
            {names[op]}
          </Button>
        )
      })}
    </div>
  )
}

type Controls = { busy: boolean; picked: string[]; pick: (ids: string[]) => void; act: (op: Op, ids?: string[]) => void }

function SitePanel({ site, controls }: { site: Observation; controls: Controls }) {
  // Only a verified current reading can say what an action would affect.
  const controllable = !site.stale && site.name !== "" && (site.status === "running" || site.status === "stopped")
  return (
    <section className="site" aria-label={displayName(site)}>
      <div className="site-title">
        <h2>{displayName(site)}</h2>
        {site.standalone && <small>{text.standalone}</small>}
        <span className="status" data-state={site.status}>
          {text.statuses[site.status]}
        </span>
        <small className="counts">{totals(site)}</small>
        {controllable && (
          <Actions label={text.siteActions} names={messages.lifecycle.siteActions} chargers={site.chargers}
            only={site.status === "running" ? ["stop", "restart", "remove"] : ["start", "remove"]}
            busy={controls.busy} onAct={(op) => controls.act(op)} />
        )}
      </div>
      {site.savedIssue && <Notice>{text.issues[site.savedIssue]}</Notice>}
      {site.status === "incompatible" && (
        <Notice>
          <details>
            <summary>{text.incompatible}</summary>
            <p className="mt-1.5 max-w-[70ch] text-foreground">{text.incompatibleHelp}</p>
          </details>
        </Notice>
      )}
      {site.status === "unresponsive" && <Notice>{text.unresponsive}</Notice>}
      {site.chargers.length > 0 && (
        <>
          {site.status !== "running" && site.status !== "stopped" && <Notice>{text.savedIdentities}</Notice>}
          <ChargerList rows={site.chargers} controls={controllable ? controls : undefined} />
        </>
      )}
      {site.previousReadings && (
        <>
          <Notice>{format(text.lastReadings, { time: site.observed.toLocaleTimeString() })}</Notice>
          <ChargerList rows={site.previousReadings} />
        </>
      )}
    </section>
  )
}

function ChargerList({ rows, controls }: { rows: Charger[]; controls?: Controls }) {
  const picked = rows.filter((row) => controls?.picked.includes(row.id))
  const toggle = (id: string, on: boolean) =>
    controls!.pick(picked.map((row) => row.id).filter((other) => other !== id).concat(on ? id : []))
  return (
    <div className={controls ? "selectable" : undefined}>
      {controls && (
        <div className="selection">
          <Checkbox aria-label={text.selectAll}
            checked={picked.length === 0 ? false : picked.length === rows.length || "indeterminate"}
            onCheckedChange={(on) => controls.pick(on === true ? rows.map((row) => row.id) : [])} />
          <small role="status">{picked.length > 0 ? format(text.selected, { count: picked.length }) : text.selectAll}</small>
          {picked.length > 0 && (
            <Actions label={text.selection} names={messages.lifecycle.actions} chargers={picked} busy={controls.busy}
              onAct={(op) => controls.act(op, picked.map((row) => row.id))} />
          )}
        </div>
      )}
      <div className="unit labels">
        <span>{text.chargerColumn}</span>
        <span>{text.modelColumn}</span>
        <span>{text.powerColumn}</span>
        <span>{text.connectionColumn}</span>
        <span>{format(text.stateColumn, { evse: terms.evse })}</span>
      </div>
      {rows.map((row) => (
        <div key={row.id} className="charger-line">
          {controls && (
            <Checkbox aria-label={format(text.select, { id: row.id })} checked={picked.includes(row)}
              onCheckedChange={(on) => toggle(row.id, on === true)} />
          )}
          <ChargerRow charger={row} />
        </div>
      ))}
    </div>
  )
}

// useInventory holds the readings for the whole tab, so leaving Overview and
// coming back keeps them and the selected site.
export function useInventory(connected: boolean, onExpired: () => void) {
  const [snapshot, setSnapshot] = useState<Snapshot>()
  const [selected, select] = useState("")
  const [busy, setBusy] = useState(connected)
  const [failed, setFailed] = useState(false)
  const [report, setReport] = useState<Report>()

  const refresh = useCallback(async () => {
    setBusy(true)
    try {
      const response = await managementRequest("/_ui/inventory")
      if (response.status === 401 || response.status === 403) {
        onExpired()
        return
      }
      if (!response.ok) throw Error()
      const rows: Site[] = await response.json()
      setSnapshot((previous) => reconcile(rows, previous))
      setFailed(false)
    } catch {
      setFailed(true)
    } finally {
      setBusy(false)
    }
  }, [onExpired])
  useEffect(() => {
    if (connected) void refresh()
  }, [connected, refresh])

  function receive(event: string, data: unknown) {
    if (event === "snapshot") {
      setSnapshot((previous) => reconcile((data as InventorySnapshot).sites, previous))
      setFailed(false)
      setBusy(false)
    } else if (event === "inventory") {
      setSnapshot((previous) => applyDelta(previous, data as InventoryDelta))
      setFailed(false)
    }
  }
  return { snapshot, selected, select, busy, failed, refresh, receive, lost: () => setFailed(true), expire: onExpired, report, setReport }
}

export function Inventory({ state, children }: { state: ReturnType<typeof useInventory>; children: ReactNode }) {
  const { snapshot, selected, select, busy, failed, refresh, report, setReport } = state
  const sites = snapshot?.sites.filter((s) => s.status !== "down") ?? []
  const down = snapshot?.sites.filter((s) => s.status === "down") ?? []
  const current = sites.find((s) => s.ref === selected) ?? sites[0]
  const [picked, setPicked] = useState({ ref: "", ids: [] as string[] })
  const [action, setAction] = useState<Action>()
  const [working, setWorking] = useState(false)
  const outcome = useRef<HTMLDivElement>(null)
  // The button that led here may be gone, so the result takes the focus.
  useEffect(() => {
    if (report) outcome.current?.focus()
  }, [report])
  // A result is news only once, so it does not wait for the next visit.
  useEffect(() => () => setReport(undefined), [setReport])

  async function run(action: Action, affected: Charger[], reset = false) {
    setWorking(true)
    setReport(undefined)
    const result = await perform(action, affected, reset)
    setWorking(false)
    setAction(undefined)
    if (!result) return state.expire()
    if (result.ok) setPicked({ ref: "", ids: [] })
    setReport(result)
    void refresh()
  }
  const controls: Controls = {
    busy: working,
    picked: picked.ref === current?.ref ? picked.ids : [],
    pick: (ids) => setPicked({ ref: current.ref, ids }),
    act(op, ids) {
      const next = { op, site: current.name, ids }
      const chosen = current.chargers.filter((c) => !ids || ids.includes(c.id))
      if (op === "start") void run(next, targets(op, chosen))
      else setAction(next)
    },
  }
  return (
    <div className="inventory" aria-busy={busy}>
      <div className="toolbar">
        <h1>{text.heading}</h1>
        <small role="status">
          {busy ? text.reading : snapshot ? format(text.updated, { time: snapshot.time.toLocaleTimeString() }) : ""}
        </small>
        <Button variant="outline" disabled={busy} onClick={() => void refresh()}>
          <RefreshCw />
          {text.refresh}
        </Button>
      </div>
      {failed && <Notice role="alert">{snapshot ? text.failedStale : text.failed}</Notice>}
      {report && (
        <div ref={outcome} tabIndex={-1} className="mb-5 overflow-hidden rounded-lg border outline-none">
          <Notice role={report.ok ? "status" : "alert"} tone={report.ok ? "plain" : "warning"} action={
            <Button variant="ghost" size="icon-sm" title={messages.shell.dismiss} aria-label={messages.shell.dismiss}
              onClick={() => {
                setReport(undefined)
                document.getElementById("content")!.focus()
              }}><X /></Button>
          }>
            {report.summary}
            {report.details.length > 0 && (
              <ul className="max-h-52 overflow-auto">{report.details.map((line) => <li key={line}>{line}</li>)}</ul>
            )}
          </Notice>
        </div>
      )}
      {action && (
        <Confirm action={action} site={sites.find((s) => s.name === action.site)} busy={working}
          onCancel={() => setAction(undefined)}
          onConfirm={(affected, reset) => void run(action, affected, reset)} />
      )}
      {!failed && snapshot?.sites.length === 0 && children}
      {current && (
        <div className="split">
          <div className="site-index">
            {sites.map((site) => (
              <button key={site.ref} aria-pressed={site.ref === current.ref} onClick={() => select(site.ref)}>
                {displayName(site)}
                <small>
                  {site.savedIssue && site.status === "unknown"
                    ? text.issueTitles[site.savedIssue]
                    : text.statuses[site.status]}
                  {site.stale ? " · " + text.stale : ""}
                </small>
              </button>
            ))}
          </div>
          <SitePanel key={current.ref} site={failed ? { ...current, stale: true } : current} controls={controls} />
        </div>
      )}
      {down.length > 0 && (
        <details className="down">
          <summary>{format(text.downSites, { count: down.length })}</summary>
          {down.map((s) => (
            <div key={s.ref}>{displayName(s)} · {text.statuses.down}</div>
          ))}
        </details>
      )}
    </div>
  )
}
