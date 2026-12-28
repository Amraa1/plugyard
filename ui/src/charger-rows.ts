import type { Charger, Observation } from "./inventory"
import { chargerKey } from "./lifecycle"
import type { messages } from "./messages"
import type { ChargerRef } from "./router"

export type ChargerState = keyof typeof messages.chargers.states
export type Row = {
  key: string
  site: Observation
  charger: Charger
  // Live rows come from a verified current reading, so actions can use them.
  live: boolean
  stale: boolean
  states: ChargerState[]
}

function statesOf(c: Charger): ChargerState[] {
  if (!c.power) return ["stopped"]
  const states = [c.connection as ChargerState]
  if (c.connectors?.some((k) => k.state === "charging")) states.push("charging")
  if (c.fault || c.connectors?.some((k) => k.fault || k.state === "faulted")) states.push("faulted")
  return states
}

const natural = new Intl.Collator(undefined, { numeric: true })
export const compare = natural.compare

// Every charger in the inventory, by site and charge point ID. A site that
// cannot be read contributes its last readings and its saved identities.
export function chargerRows(sites: Observation[] = [], failed = false): Row[] {
  return sites.filter((site) => site.status !== "down").flatMap((site) => {
    const known = new Set(site.previousReadings?.map((c) => c.id))
    const verified = !failed && !site.stale && site.name !== "" && (site.status === "running" || site.status === "stopped")
    const row = (charger: Charger, stale: boolean): Row => ({
      key: chargerKey({ site: site.name || site.ref, id: charger.id }),
      site, charger, stale, live: verified && !stale, states: verified && !stale ? statesOf(charger) : [],
    })
    return [
      ...(site.previousReadings ?? []).map((c) => row(c, true)),
      ...site.chargers.filter((c) => !known.has(c.id)).map((c) => row(c, failed)),
    ]
  }).sort((a, b) => compare(a.site.name, b.site.name) || compare(a.charger.id, b.charger.id))
}

export function findRow(rows: Row[], charger: ChargerRef) {
  const key = chargerKey(charger)
  return rows.find((row) => row.key === key)
}
