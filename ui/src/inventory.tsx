import { useCallback, useEffect, useState, type ReactNode } from "react"
import { ChevronRight, CircleAlert, CircleCheck, Clock, PauseCircle, RefreshCw, WifiOff, Zap } from "lucide-react"
import { Button } from "@/components/ui/button"
import { format, messages } from "./messages"
import { Notice } from "./notice"
import { managementRequest } from "./session"
import { protocolName, terms } from "./terms"
import "./inventory.css"

const text = messages.inventory

type Connector = { evse: number; connector: number; state: string; fault?: boolean }
type Charger = {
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
type Site = {
  ref: string
  name: string
  status: keyof typeof text.statuses
  savedIssue?: keyof typeof text.issues
  speed?: number
  standalone?: boolean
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

function SitePanel({ site }: { site: Observation }) {
  return (
    <section className="site" aria-label={displayName(site)}>
      <div className="site-title">
        <h2>{displayName(site)}</h2>
        {site.standalone && <small>{text.standalone}</small>}
        <span className="status" data-state={site.status}>
          {text.statuses[site.status]}
        </span>
        <small className="counts">{totals(site)}</small>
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
          <ChargerList rows={site.chargers} />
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
function ChargerList({ rows }: { rows: Charger[] }) {
  return (
    <>
      <div className="unit labels">
        <span>{text.chargerColumn}</span>
        <span>{text.modelColumn}</span>
        <span>{text.powerColumn}</span>
        <span>{text.connectionColumn}</span>
        <span>{format(text.stateColumn, { evse: terms.evse })}</span>
      </div>
      {rows.map((row) => (
        <ChargerRow key={row.id} charger={row} />
      ))}
    </>
  )
}

// useInventory holds the readings for the whole tab, so leaving Overview and
// coming back keeps them and the selected site.
export function useInventory(connected: boolean, onExpired: () => void) {
  const [snapshot, setSnapshot] = useState<Snapshot>()
  const [selected, select] = useState("")
  const [busy, setBusy] = useState(connected)
  const [failed, setFailed] = useState(false)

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
  return { snapshot, selected, select, busy, failed, refresh, receive, lost: () => setFailed(true) }
}

export function Inventory({ state, children }: { state: ReturnType<typeof useInventory>; children: ReactNode }) {
  const { snapshot, selected, select, busy, failed, refresh } = state
  const sites = snapshot?.sites.filter((s) => s.status !== "down") ?? []
  const down = snapshot?.sites.filter((s) => s.status === "down") ?? []
  const current = sites.find((s) => s.ref === selected) ?? sites[0]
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
          <SitePanel key={current.ref} site={failed ? { ...current, stale: true } : current} />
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
