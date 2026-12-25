import { useEffect, useState, type ReactNode } from "react"
import { ChevronRight, CircleAlert, CircleCheck, Clock, PauseCircle, RefreshCw, WifiOff, Zap } from "lucide-react"
import { Button } from "./button"
import { managementRequest, managementStream } from "./session"
import "./inventory.css"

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
const statuses = {
  running: "Running",
  stopped: "Stopped",
  down: "Down",
  incompatible: "Incompatible",
  unresponsive: "Unresponsive",
  unknown: "Unknown",
}
const issueTitles = {
  upgrade: "Upgrade required",
  newer: "Newer Plugyard required",
  unreadable: "Saved state unavailable",
}
const savedIssues = {
  upgrade: "Upgrade required. Back up the saved site before upgrading it with a compatible Plugyard CLI.",
  newer: "Newer Plugyard required. Open this site with the version that saved it or a newer compatible release.",
  unreadable: "Saved state unavailable. Check file permissions and verify your backup before attempting recovery.",
}
type Site = {
  ref: string
  name: string
  status: keyof typeof statuses
  savedIssue?: keyof typeof savedIssues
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
  return site.name || "Unidentified site · " + site.ref
}

function totals(site: Observation) {
  const rows = site.chargers
  if (site.stale) return "Stale · Last seen " + site.observed.toLocaleTimeString() + " · Totals unavailable"
  const count = rows.length + (rows.length === 1 ? " charger" : " chargers")
  if (site.status !== "running" && site.status !== "stopped")
    return rows.length ? count + " saved · Live totals unavailable" : "Totals unavailable"
  const parts = [count]
  if (site.status === "running") {
    parts.push(
      rows.filter((c) => c.connection === "online").length + " online",
      rows.filter((c) => c.connectors?.some((k) => k.state === "charging")).length + " charging",
      rows.filter((c) => c.fault || c.connectors?.some((k) => k.fault || k.state === "faulted")).length +
        " faulted",
    )
  }
  if (site.speed) parts.push(site.speed + "× speed")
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
            EVSE {evse}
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
      ? "Previously " + c.boot.toLowerCase()
      : c.boot
  return (
    <details className="charger">
      <summary className="unit">
        <div className="flex items-center gap-1">
          <ChevronRight size={14} />
          <div>
            <strong className="font-mono">{c.id}</strong>
            <small>{c.name}</small>
            {c.fault && <small className="fault">Charger fault</small>}
          </div>
        </div>
        <div>
          <span className="compact-label">Saved model · </span>
          {c.model || "—"}
          <small>{c.protocol ? "OCPP " + (c.protocol === "1.6" ? "1.6J" : c.protocol) : "—"}</small>
        </div>
        <div>
          <span className="compact-label">Power · </span>
          {c.power === null ? "—" : c.power ? "On" : <Reading value="off" />}
        </div>
        <div>
          <Reading value={c.connection} />
          <small data-state={c.boot}>
            <span className="compact-label">Last boot · </span>
            {boot || "—"}
          </small>
        </div>
        <div>
          <EvseReadings rows={c.connectors} />
        </div>
      </summary>
      <div className="endpoint">
        Saved CSMS <code>{c.endpoint || "—"}</code>
      </div>
    </details>
  )
}

function SitePanel({ site }: { site: Observation }) {
  return (
    <section className="site" aria-label={displayName(site)}>
      <div className="site-title">
        <h2>{displayName(site)}</h2>
        {site.standalone && <small>Standalone</small>}
        <span className="status" data-state={site.status}>
          {statuses[site.status]}
        </span>
        <small className="counts">{totals(site)}</small>
      </div>
      {site.savedIssue && <p className="notice">{savedIssues[site.savedIssue]}</p>}
      {site.status === "incompatible" && (
        <details className="notice">
          <summary>Live state unavailable · Show restart or upgrade instructions</summary>
          <p>
            Use a compatible Plugyard version to inspect active transactions. Stopping the site ends them. Use the
            original version to stop the site, then start it with the current version. Upgrade Plugyard first if
            the site uses a newer version.
          </p>
        </details>
      )}
      {site.status === "unresponsive" && (
        <p className="notice">Check the site process, then refresh. Its live state is unavailable.</p>
      )}
      {site.chargers.length > 0 && (
        <>
          {site.status !== "running" && site.status !== "stopped" && <p className="notice">Saved identities</p>}
          <ChargerList rows={site.chargers} />
        </>
      )}
      {site.previousReadings && (
        <>
          <p className="notice">Last readings · {site.observed.toLocaleTimeString()}</p>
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
        <span>Charger</span>
        <span>Saved model</span>
        <span>Power</span>
        <span>Connection / last boot</span>
        <span>EVSE state</span>
      </div>
      {rows.map((row) => (
        <ChargerRow key={row.id} charger={row} />
      ))}
    </>
  )
}

export function Inventory({ connected, children }: { connected: boolean; children: ReactNode }) {
  const [snapshot, setSnapshot] = useState<Snapshot>()
  const [selected, select] = useState("")
  const [busy, setBusy] = useState(connected)
  const [failed, setFailed] = useState(false)
  const [expired, setExpired] = useState(false)

  async function refresh() {
    setBusy(true)
    try {
      const response = await managementRequest("/_ui/inventory")
      if (response.status === 401 || response.status === 403) {
        setSnapshot(undefined)
        setExpired(true)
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
  }
  useEffect(() => {
    if (!connected) return
    const controller = new AbortController()
    let stopped = false
    void refresh()
    async function follow() {
      while (!stopped) {
        try {
          await managementStream(
            "/_ui/events",
            (event, data) => {
              if (event === "snapshot") {
                const snapshot = data as InventorySnapshot
                setSnapshot((previous) => reconcile(snapshot.sites, previous))
                setFailed(false)
                setBusy(false)
              } else if (event === "inventory") {
                setSnapshot((previous) => applyDelta(previous, data as InventoryDelta))
                setFailed(false)
              }
            },
            controller.signal,
          )
          if (!stopped) setFailed(true)
        } catch (error) {
          if (error instanceof Error && error.message === "unauthorized") {
            setSnapshot(undefined)
            setExpired(true)
            return
          }
          if (!stopped) setFailed(true)
        }
        if (!stopped) await new Promise((resolve) => setTimeout(resolve, 1000))
      }
    }
    void follow()
    return () => {
      stopped = true
      controller.abort()
    }
  }, [connected])
  if (!connected) return <main className="flex flex-1">{children}</main>
  if (expired)
    return (
      <main className="p-8">
        Browser session expired. Run <code>plugyard ui</code> to reconnect.
      </main>
    )
  const sites = snapshot?.sites.filter((s) => s.status !== "down") ?? []
  const down = snapshot?.sites.filter((s) => s.status === "down") ?? []
  const current = sites.find((s) => s.ref === selected) ?? sites[0]
  return (
    <main className="inventory" aria-busy={busy}>
      <div className="toolbar">
        <h1>Sites</h1>
        <small role="status">
          {busy ? "Reading sites…" : snapshot ? "Updated " + snapshot.time.toLocaleTimeString() : ""}
        </small>
        <Button size="nav" className="border" disabled={busy} onClick={() => void refresh()}>
          <RefreshCw />
          Refresh
        </Button>
      </div>
      {failed && (
        <p className="notice" role="alert">
          {snapshot ? "Stale inventory. " : ""}Could not read sites. Check the UI server and refresh.
        </p>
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
                    ? issueTitles[site.savedIssue]
                    : statuses[site.status]}
                  {site.stale ? " · Stale" : ""}
                </small>
              </button>
            ))}
          </div>
          <SitePanel key={current.ref} site={failed ? { ...current, stale: true } : current} />
        </div>
      )}
      {down.length > 0 && (
        <details className="down">
          <summary>Down sites ({down.length})</summary>
          {down.map((s) => (
            <div key={s.ref}>{displayName(s)} · Down</div>
          ))}
        </details>
      )}
    </main>
  )
}
