import {
  Ban, CircleAlert, CircleCheck, CircleCheckBig, Clock, PauseCircle, Plug, WifiOff, Zap,
} from "lucide-react"
import type { Charger, Connector } from "./inventory"
import { format, messages } from "./messages"
import { terms } from "./terms"

const icons: Record<string, typeof Zap> = {
  online: CircleCheck,
  connecting: Clock,
  offline: WifiOff,
  off: PauseCircle,
  stopped: PauseCircle,
  idle: CircleCheck,
  authorized: Plug,
  plugged: Plug,
  started: Plug,
  charging: Zap,
  "suspended-ev": PauseCircle,
  "suspended-evse": PauseCircle,
  finished: CircleCheckBig,
  faulted: CircleAlert,
  unavailable: Ban,
}

// A state in the simulator's own words, told apart by text and icon as well
// as by colour.
export function Reading({ value }: { value?: string }) {
  if (!value) return <>—</>
  const Icon = Object.hasOwn(icons, value) ? icons[value] : null
  return (
    <span className="reading" data-state={value}>
      {Icon && <Icon size={14} />}
      {value[0].toUpperCase() + value.slice(1)}
    </span>
  )
}

export function byEvse<Row extends { evse: number }>(rows: Row[] = []): [number, Row[]][] {
  const groups = new Map<number, Row[]>()
  for (const row of rows) groups.set(row.evse, [...(groups.get(row.evse) ?? []), row])
  return [...groups]
}

export function EvseReadings({ rows }: { rows?: Connector[] }) {
  if (!rows?.length) return <>—</>
  return byEvse(rows).map(([evse, group]) => (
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

// The last boot reply, marked as past when it cannot tell whether the charger
// is registered now.
export function bootStatus(c: Pick<Charger, "boot" | "connection">) {
  return c.boot && (c.connection === "offline" || (c.boot === "Accepted" && c.connection !== "online"))
    ? format(messages.inventory.previously, { status: c.boot.toLowerCase() })
    : c.boot || "—"
}
