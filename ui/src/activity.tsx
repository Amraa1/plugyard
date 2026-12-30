import { useEffect, useId, useState, type PointerEvent, type ReactNode } from "react"
import { TriangleAlert } from "lucide-react"
import { logView, type LogLine } from "./exchanges"
import { isFaulted, verified, type Observation } from "./inventory"
import { format, messages } from "./messages"
import { PageLink, type Address } from "./router"
import { managementRequest } from "./session"
import { Summary } from "./summary"
import { terms } from "./terms"
import "./activity.css"

const text = messages.activity
const interval = 2000
const span = 5 * 60 * 1000

type SiteStats = {
  site: string; powerW: number; energyWh: number; transactions: number; messagesSent: number; messagesReceived: number
}
type Sample = { time: number; power: number; rate?: number }
export type Activity = { sites: SiteStats[]; failures: LogLine[]; samples: Sample[]; time: number }

const exchanged = (site: SiteStats) => site.messagesSent + site.messagesReceived

// Messages per second since the last reading. The counts of a charger start
// over when it does, so a site that went down counts as quiet. Only sites in
// both readings can be compared.
function rate(now: SiteStats[], before: SiteStats[], seconds: number) {
  const earlier = new Map(before.map((site) => [site.site, exchanged(site)]))
  const total = now.reduce((sum, site) => {
    const count = earlier.get(site.site)
    return count === undefined ? sum : sum + Math.max(0, exchanged(site) - count)
  }, 0)
  return total / seconds
}

// useActivity samples the running sites for as long as the tab is visible, on
// every page, so that Overview can show the last five minutes. Nothing is
// kept outside the tab.
export function useActivity(connected: boolean, onExpired: () => void) {
  const [activity, setActivity] = useState<Activity>()
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    if (!connected) return
    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    async function read() {
      if (!document.hidden) {
        try {
          const response = await managementRequest("/_ui/activity", {
            method: "POST", headers: { "Content-Type": "application/json" }, body: "{}", signal: controller.signal,
          })
          if (response.status === 401 || response.status === 403) return onExpired()
          if (!response.ok) throw Error()
          const { sites, failures }: Pick<Activity, "sites" | "failures"> = await response.json()
          if (controller.signal.aborted) return
          const time = Date.now()
          setActivity((previous) => {
            const elapsed = previous ? time - previous.time : Infinity
            return {
              sites, failures, time,
              samples: [...(previous?.samples ?? []).filter((sample) => sample.time > time - span), {
                time, power: sites.reduce((sum, site) => sum + site.powerW, 0),
                rate: elapsed < 3 * interval ? rate(sites, previous!.sites, elapsed / 1000) : undefined,
              }],
            }
          })
          setFailed(false)
        } catch {
          if (controller.signal.aborted) return
          setFailed(true)
        }
      }
      timer = setTimeout(read, interval)
    }
    void read()
    return () => {
      controller.abort()
      clearTimeout(timer)
    }
  }, [connected, onExpired])
  return { activity, failed }
}

const number = new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 })
const kilo = (value: number) => number.format(value / 1000)

const width = 240
const height = 44

// Trend draws one measure over the last five minutes. A gap means that the
// tab was not watching.
function Trend({ label, points, now, show }: {
  label: string; points: { time: number; value: number }[]; now: number; show: (value: number) => string
}) {
  const [at, setAt] = useState<number>()
  const id = useId()
  if (points.length < 2) return <div className="trend"><small>{text.collecting}</small></div>
  const top = Math.max(...points.map((point) => point.value))
  const x = (time: number) => width - ((now - time) / span) * width
  const y = (value: number) => height - 2 - (top ? (value / top) * (height - 6) : 0)
  const runs: (typeof points)[] = []
  for (const point of points) {
    const run = runs.at(-1)
    if (run && point.time - run.at(-1)!.time < 3 * interval) run.push(point)
    else runs.push([point])
  }
  const path = (run: typeof points) => run.map((point) => x(point.time).toFixed(1) + "," + y(point.value).toFixed(1)).join(" L")
  const near = at === undefined ? undefined : points.reduce((a, b) => (Math.abs(b.time - at) < Math.abs(a.time - at) ? b : a))
  return (
    <div className="trend">
      <svg viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none" role="img" aria-labelledby={id}
        onPointerLeave={() => setAt(undefined)} onPointerMove={(event: PointerEvent<SVGSVGElement>) => {
          const box = event.currentTarget.getBoundingClientRect()
          setAt(now - (1 - (event.clientX - box.left) / box.width) * span)
        }}>
        <title id={id}>{format(text.trend, { label, top: show(top) })}</title>
        <line x1="0" x2={width} y1={height - 1} y2={height - 1} className="base" />
        {runs.map((run) => (
          <g key={run[0].time}>
            <path className="fill" d={`M${x(run[0].time).toFixed(1)},${height - 1} L${path(run)} L${x(run.at(-1)!.time).toFixed(1)},${height - 1} Z`} />
            <path className="line" d={"M" + path(run)} />
          </g>
        ))}
        {near && <line x1={x(near.time)} x2={x(near.time)} y1="0" y2={height} className="cursor" />}
      </svg>
      <small>{near ? format(text.at, { time: new Date(near.time).toLocaleTimeString(), value: show(near.value) })
        : format(text.top, { value: show(top) })}</small>
    </div>
  )
}

function Tile({ label, value, note, children }: { label: string; value: ReactNode; note?: ReactNode; children?: ReactNode }) {
  return (
    <div role="group" aria-label={label} className="tile">
      <span>{label}</span>
      <strong>{value}</strong>
      {note && <small>{note}</small>}
      {children}
    </div>
  )
}

// Monitor sums up what runs now. Its counts come from the inventory and leave
// out sites without a current reading.
export function Monitor({ sites, activity, failed, navigate, onFaulted }: {
  sites: Observation[]; navigate: (to: Address) => void; onFaulted: () => void
} & ReturnType<typeof useActivity>) {
  const current = sites.filter(verified)
  const chargers = current.flatMap((site) => site.chargers)
  const count = (test: (charger: (typeof chargers)[number]) => unknown) => chargers.filter(test).length
  const running = count((c) => c.power)
  const online = count((c) => c.connection === "online")
  const faulted = count(isFaulted)
  const connecting = count((c) => c.connection === "connecting")
  const total = (value: (site: SiteStats) => number) => activity?.sites.reduce((sum, site) => sum + value(site), 0) ?? 0
  const samples = activity?.samples ?? []
  const latest = samples.at(-1)?.rate
  const perSecond = (value: number) => format(text.perSecond, { rate: number.format(value) })
  const kilowatts = (value: number) => format(text.kw, { value: kilo(value) })
  return (
    <section aria-label={text.title} className="monitor" data-stale={failed || undefined}>
      <div className="tiles">
        <Tile label={text.chargers} value={chargers.length}
          note={format(text.running, { running, sites: current.length })} />
        <Tile label={text.online} value={online} note={connecting ? format(text.connecting, { count: connecting }) : format(text.of, { count: running })} />
        <Tile label={text.charging} value={count((c) => c.connectors?.some((k) => k.state === "charging"))}
          note={format(text.transactions, { count: activity ? total((site) => site.transactions) : "—" })} />
        <Tile label={text.faulted} value={faulted ? <span className="flex items-center gap-1.5 text-destructive"><TriangleAlert size={18} />{faulted}</span> : 0}
          note={faulted
            ? <PageLink page="chargers" navigate={navigate} onClick={onFaulted} className="stretched underline underline-offset-2">{text.showFaulted}</PageLink>
            : text.faultedNow} />
        <Tile label={text.power} value={activity ? kilowatts(total((site) => site.powerW)) : "—"}
          note={format(text.energy, { value: activity ? kilo(total((site) => site.energyWh)) : "—" })}>
          <Trend label={text.power} now={activity?.time ?? 0} show={kilowatts}
            points={samples.map(({ time, power }) => ({ time, value: power }))} />
        </Tile>
        <Tile label={format(text.messages, { ocpp: terms.ocpp })} value={latest === undefined ? "—" : perSecond(latest)}
          note={format(text.exchanged, activity
            ? { sent: number.format(total((site) => site.messagesSent)), received: number.format(total((site) => site.messagesReceived)) }
            : { sent: "—", received: "—" })}>
          <Trend label={format(text.messages, { ocpp: terms.ocpp })} now={activity?.time ?? 0} show={perSecond}
            points={samples.flatMap(({ time, rate }) => (rate === undefined ? [] : { time, value: rate }))} />
        </Tile>
      </div>
      {failed && <p role="alert">{text.failed}</p>}
      {activity && activity.failures.length > 0 && (
        <details className="failures">
          <Summary>{format(text.failures, { count: activity.failures.length })}</Summary>
          <ul>
            {activity.failures.map((line, index) => (
              <li key={line.site + line.id + line.time + index}>
                <time dateTime={line.time}>{new Date(line.time).toLocaleTimeString()}</time>
                <PageLink page="logs" navigate={navigate} onClick={() => logView.only(line)}>
                  {format(messages.logs.where, line)}
                </PageLink>
                <span>{line.text}</span>
              </li>
            ))}
          </ul>
        </details>
      )}
    </section>
  )
}

// siteSummary is one line on a site for the list of sites.
export function siteSummary(site: Observation, activity?: Activity) {
  const stats = activity?.sites.find((other) => other.site === site.name)
  if (site.status !== "running" || !stats) return ""
  return format(text.site, {
    online: site.chargers.filter((c) => c.connection === "online").length, count: site.chargers.length, kw: kilo(stats.powerW),
  })
}

export type ActivityState = ReturnType<typeof useActivity>
