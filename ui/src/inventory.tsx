import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import { RefreshCw } from "lucide-react"
import { Monitor, siteSummary, type ActivityState } from "./activity"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Actions, ReportNotice, useLifecycle, type Op, type Report } from "./lifecycle"
import { format, messages } from "./messages"
import { Notice } from "./notice"
import { bootStatus, EvseReadings, Reading } from "./readings"
import { PageLink, type Address } from "./router"
import { managementRequest } from "./session"
import { Summary } from "./summary"
import { protocolName, terms } from "./terms"
import "./inventory.css"

const text = messages.inventory

export type Connector = { evse: number; connector: number; state: string; fault?: boolean; transaction?: boolean }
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
export type Observation = Site & { observed: Date; stale?: boolean; previousReadings?: Charger[] }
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
      if (last && readings?.length && unreadable(site)) {
        return {
          ...site,
          name: site.name || last.name,
          observed: last.observed,
          previousReadings: readings,
          stale: true,
        }
      }

      return { ...site, chargers: [...site.chargers].sort((a, b) => compare(a.id, b.id)), observed: time }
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
  const next = reconcile(rows, previous)
  // The order of a full reading: by name, with unidentified sites last.
  next.sites.sort((a, b) => Number(!a.name) - Number(!b.name)
    || (a.name === b.name ? Number(a.ref > b.ref) - Number(a.ref < b.ref) : a.name < b.name ? -1 : 1))
  return next
}

// Natural order, so that CP-2 comes before CP-10.
export const compare = new Intl.Collator(undefined, { numeric: true }).compare

export function unreadable(site: Site) {
  return site.status === "unresponsive" || site.status === "incompatible" || site.status === "unknown"
}

// Only a site with a verified current reading can be acted on.
export function verified(site: Observation) {
  return !site.stale && site.name !== "" && (site.status === "running" || site.status === "stopped")
}

// A charger that is off has no fault right now.
export function isFaulted(charger: Charger) {
  return !!charger.power && !!(charger.fault || charger.connectors?.some((k) => k.fault || k.state === "faulted"))
}

export function displayName(site: Site) {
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
        count: rows.filter(isFaulted).length,
      }),
    )
  }
  if (site.speed) parts.push(format(text.speed, { speed: site.speed }))
  return parts.join(" · ")
}

function ChargerRow({ charger: c, site, navigate }: {
  charger: Charger; site: string; navigate: (to: Address) => void
}) {
  return (
    <div className="unit">
      <div>
        <strong className="font-mono">
          {site ? <PageLink page={{ site, id: c.id }} navigate={navigate}>{c.id}</PageLink> : c.id}
        </strong>
        <small>{c.name}</small>
        {c.fault && <small className="fault">{text.chargerFault}</small>}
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
          {bootStatus(c)}
        </small>
      </div>
      <div>
        <EvseReadings rows={c.connectors} />
      </div>
    </div>
  )
}

type Controls = { busy: boolean; picked: string[]; pick: (ids: string[]) => void; act: (op: Op, ids?: string[]) => void }

function SitePanel({ site, controls, navigate }: {
  site: Observation; controls: Controls; navigate: (to: Address) => void
}) {
  // Only a verified current reading can say what an action would affect.
  const controllable = verified(site)
  const refused = controllable && site.status === "running"
    ? site.chargers.filter((c) => c.power && c.connection !== "offline" && (c.boot === "Rejected" || c.boot === "Pending")) : []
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
      {refused.length > 0 && (
        <Notice>
          <strong>{format(refused.length === 1 ? text.refusedOne : text.refused, { csms: terms.csms, count: refused.length })}</strong>{" "}
          {format(text.refusedHint, { csms: terms.csms })}{" "}
          <Button variant="outline" size="sm" onClick={() => controls.pick(refused.map((c) => c.id))}>{text.pickRefused}</Button>
        </Notice>
      )}
      {site.savedIssue && <Notice>{text.issues[site.savedIssue]}</Notice>}
      {site.status === "incompatible" && (
        <Notice>
          <details>
            <Summary>{text.incompatible}</Summary>
            <p className="mt-1.5 max-w-[70ch] text-foreground">{text.incompatibleHelp}</p>
          </details>
        </Notice>
      )}
      {site.status === "unresponsive" && <Notice>{text.unresponsive}</Notice>}
      {site.chargers.length > 0 && (
        <>
          {site.status !== "running" && site.status !== "stopped" && <Notice>{text.savedIdentities}</Notice>}
          <ChargerList rows={site.chargers} site={site.name} navigate={navigate} controls={controllable ? controls : undefined} />
        </>
      )}
      {site.previousReadings && (
        <>
          <Notice>{format(text.lastReadings, { time: site.observed.toLocaleTimeString() })}</Notice>
          <ChargerList rows={site.previousReadings} site={site.name} navigate={navigate} />
        </>
      )}
    </section>
  )
}

function ChargerList({ rows, site, navigate, controls }: {
  rows: Charger[]; site: string; navigate: (to: Address) => void; controls?: Controls
}) {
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
          <ChargerRow charger={row} site={site} navigate={navigate} />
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
  // The revision that the snapshot shows. Events and answers can overtake
  // each other.
  const shown = useRef(0)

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
      const revision = Number(response.headers.get("Inventory-Revision") ?? shown.current)
      if (revision >= shown.current) {
        shown.current = revision
        setSnapshot((previous) => reconcile(rows, previous))
      }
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
    if (event === "snapshot" || event === "inventory") shown.current = (data as InventorySnapshot).revision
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

export type InventoryState = ReturnType<typeof useInventory>

export function Inventory({ state, activity, navigate, onFaulted, children }: {
  state: InventoryState; activity: ActivityState; navigate: (to: Address) => void
  onFaulted: () => void; children: ReactNode
}) {
  const { snapshot, selected, select, busy, failed, refresh, report, setReport } = state
  const sites = snapshot?.sites.filter((s) => s.status !== "down") ?? []
  const down = snapshot?.sites.filter((s) => s.status === "down") ?? []
  const current = sites.find((s) => s.ref === selected) ?? sites[0]
  const [picked, setPicked] = useState({ ref: "", ids: [] as string[] })
  const lifecycle = useLifecycle({ sites, refresh, expire: state.expire, setReport })
  const controls: Controls = {
    busy: lifecycle.busy,
    picked: picked.ref === current?.ref ? picked.ids : [],
    pick: (ids) => setPicked({ ref: current.ref, ids }),
    act: (op, ids) => lifecycle.act(ids
      ? { op, chargers: ids.map((id) => ({ site: current.name, id })) }
      : { op, site: current.name }, () => setPicked({ ref: "", ids: [] })),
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
      <ReportNotice report={report} setReport={setReport} />
      {lifecycle.dialog}
      {!failed && snapshot?.sites.length === 0 && children}
      {current && <Monitor {...activity} sites={failed ? [] : sites} navigate={navigate} onFaulted={onFaulted} />}
      {current && (
        <div className="split">
          <div className="site-index">
            {sites.map((site) => {
              const faulted = verified(site) ? site.chargers.filter(isFaulted).length : 0
              return <button key={site.ref} aria-pressed={site.ref === current.ref} onClick={() => select(site.ref)}>
                {displayName(site)}
                <small>
                  {site.savedIssue && site.status === "unknown"
                    ? text.issueTitles[site.savedIssue]
                    : text.statuses[site.status]}
                  {site.stale ? " · " + text.stale : ""}
                  {faulted > 0 && <> · <span className="text-destructive">{format(text.faulted, { count: faulted })}</span></>}
                </small>
                <small>{siteSummary(site, activity.activity)}
                </small>
              </button>
            })}
          </div>
          <SitePanel key={current.ref} site={failed ? { ...current, stale: true } : current} controls={controls} navigate={navigate} />
        </div>
      )}
      {down.length > 0 && (
        <details className="down">
          <Summary>{format(text.downSites, { count: down.length })}</Summary>
          {down.map((s) => (
            <div key={s.ref}>{displayName(s)} · {text.statuses.down}</div>
          ))}
        </details>
      )}
    </div>
  )
}
