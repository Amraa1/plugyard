import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react"
import { Check, CreditCard, Pencil, Play, Plug, Plus, RotateCw, ScrollText, Square, Unplug, Wifi } from "lucide-react"
import { Button } from "@/components/ui/button"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import { chargerRows, findRow } from "./charger-rows"
import type { Values } from "./create"
import { isRefused, Refused, useDetails, useSettings, type Details } from "./details"
import { lastTag, TagInput, useAct } from "./drive"
import { logView, type LogLine } from "./exchanges"
import type { InventoryState } from "./inventory"
import { chargerKey, ReportNotice, useLifecycle } from "./lifecycle"
import { format, messages } from "./messages"
import { Reading } from "./readings"
import type { Address, ChargerRef } from "./router"
import { Summary } from "./summary"
import { energy, power, terms } from "./terms"
import "./guide.css"

const text = messages.guide
const steps = ["setup", "boot", "plug", "tag", "charge", "unplug"] as const
type Step = (typeof steps)[number]

// What the readings of the charger cannot tell. It stays for as long as the
// tab, so that looking at another page loses nothing.
export type GuideState = {
  charger?: ChargerRef
  creating?: boolean
  transaction?: "seen" | "ended"
  complete?: boolean
}
export const noGuide: GuideState = {}

type Props = {
  state: InventoryState; guide: GuideState; setGuide: (update: (previous: GuideState) => GuideState) => void
  failures: LogLine[]; onCorrect: (values: Values) => void; navigate: (to: Address) => void; onDismiss: () => void
}

const registered = (d: Details) => d.power && d.connection === "online" && d.boot === "Accepted"

// The connector that the guide uses: one that is already in use, or the first.
const connectorOf = (d?: Details) =>
  d?.connectors.find((k) => k.transaction) ?? d?.connectors.find((k) => k.ev) ?? d?.connectors[0]

function Steps({ current, children }: { current: Step | "done"; children?: ReactNode }) {
  const at = current === "done" ? steps.length : steps.indexOf(current)
  const heading = useRef<HTMLHeadingElement>(null)
  // The button that led to this step may be gone, and the focus with it.
  useEffect(() => {
    if (document.activeElement === document.body) heading.current?.focus()
  }, [current])
  return (
    <>
      <p role="status" className="sr-only">
        {current === "done" ? text.complete : format(text.progress, { number: at + 1, count: steps.length, step: text.steps[current] })}
      </p>
      <ol className="guide">
        {steps.map((step, index) => (
          <li key={step} aria-current={step === current ? "step" : undefined} data-done={index < at || undefined}>
            <span className="guide-mark" aria-hidden="true">{index < at ? <Check size={14} /> : index + 1}</span>
            <div>
              <h2 ref={step === current ? heading : undefined} tabIndex={-1}>
                {text.steps[step]}{index < at && <span className="sr-only"> · {text.done}</span>}
              </h2>
              {step === current && <div className="guide-now">{children}</div>}
            </div>
          </li>
        ))}
      </ol>
    </>
  )
}

function Setup({ state, setGuide, navigate, gone }: Props & { gone?: string }) {
  const rows = chargerRows(state.snapshot?.sites, state.failed).filter((row) => row.live)
  const [picked, setPicked] = useState("")
  const row = rows.find((row) => row.key === picked)
  return (
    <Steps current="setup">
      {gone && <p role="alert">{format(text.gone, { id: gone })}</p>}
      <p>{format(text.setup, { csms: terms.csms })}</p>
      <div className="flex flex-wrap gap-2">
        <Button size="sm" onClick={() => {
          setGuide(() => ({ creating: true }))
          navigate("create")
        }}><Plus data-icon="inline-start" />{text.create}</Button>
      </div>
      {rows.length > 0 && (
        <div className="flex flex-wrap gap-2">
          <NativeSelect size="sm" aria-label={text.existing} value={picked} onChange={(event) => setPicked(event.target.value)}>
            <NativeSelectOption value="">{text.choose}</NativeSelectOption>
            {rows.map(({ key, charger, site }) => (
              <NativeSelectOption key={key} value={key}>{format(messages.logs.where, { id: charger.id, site: site.name })}</NativeSelectOption>
            ))}
          </NativeSelect>
          <Button size="sm" variant="outline" disabled={!row}
            onClick={() => setGuide(() => ({ charger: { site: row!.site.name, id: row!.charger.id } }))}>{text.use}</Button>
        </div>
      )}
    </Steps>
  )
}

function Progress({ charger, state, guide, setGuide, failures, onCorrect, navigate, onDismiss, ...props }: Props & { charger: ChargerRef }) {
  const row = findRow(chargerRows(state.snapshot?.sites, state.failed), charger)
  const { details: d, problem } = useDetails(charger, row?.charger, state.expire)
  const lifecycle = useLifecycle({ sites: state.snapshot?.sites ?? [], refresh: state.refresh, expire: state.expire, setReport: state.setReport })
  const settings = useSettings(charger, !!d && !registered(d))
  const k = connectorOf(d)
  const { busy, run, setReport, result } = useAct(charger, { evse: k?.evse, connector: k?.connector }, state.expire)
  const whole = useAct(charger, {}, state.expire)
  const [tag, setTag] = useState(lastTag.value)

  const live = !!d && !problem && registered(d)
  const running = !!k?.transaction
  const { transaction, complete } = guide
  useEffect(() => {
    if (!live) return
    if (running && transaction !== "seen") setGuide((previous) => ({ ...previous, transaction: "seen" }))
    else if (!running && transaction === "seen") setGuide((previous) => ({ ...previous, transaction: "ended" }))
    else if (!running && transaction === "ended" && !k?.ev && !complete) {
      setGuide((previous) => ({ ...previous, complete: true }))
      onDismiss()
    }
  })

  if (problem === "gone") {
    return <Setup {...props} state={state} guide={guide} setGuide={setGuide} failures={failures} onCorrect={onCorrect} navigate={navigate}
      onDismiss={onDismiss} gone={charger.id} />
  }
  const id = <strong className="font-mono">{charger.id}</strong>
  const log = (
    <Button size="sm" variant="ghost" onClick={() => {
      logView.only(charger)
      navigate("logs")
    }}><ScrollText data-icon="inline-start" />{text.log}</Button>
  )
  const own = failures.filter((line) => line.site === charger.site && line.id === charger.id)
  const problems = own.length > 0 && (
    <details className="disrupt">
      <Summary>{format(text.problems, { count: own.length })}</Summary>
      <ul>{own.map((line, index) => <li key={line.time + index}><time>{new Date(line.time).toLocaleTimeString()}</time> {line.text}</li>)}</ul>
    </details>
  )

  let step: Step | "done"
  let body: ReactNode
  if (complete) step = "done"
  else if (!d || !k || problem) {
    step = "boot"
    body = <p>{problem ? text.unread : text.reading}</p>
  } else if (!registered(d)) {
    step = "boot"
    const why = !d.power ? format(text.stopped, { id: charger.id, csms: terms.csms })
      : d.connection === "offline" ? format(text.offline, { id: charger.id, endpoint: d.endpoint || terms.csms, csms: terms.csms })
        : d.connection === "online" ? format(text.waiting, { id: charger.id, message: "BootNotification" })
          : format(text.connecting, { id: charger.id, endpoint: d.endpoint || terms.csms })
    body = (
      <>
        {isRefused(d) ? <Refused details={d} action={text.retry} /> : <p>{why}</p>}
        <div className="flex flex-wrap gap-2">
          {!d.power ? (
            <Button size="sm" disabled={lifecycle.busy} onClick={() => lifecycle.act({ op: "start", chargers: [charger] })}>
              <Play data-icon="inline-start" />{text.start}
            </Button>
          ) : (
            // An OCPP 1.6 charger ignores a reboot until it is accepted, so
            // only a restart asks again at once.
            <Button size="sm" variant={isRefused(d) ? "default" : "outline"} disabled={lifecycle.busy}
              onClick={() => lifecycle.act({ op: "restart", chargers: [charger] })}>
              <RotateCw data-icon="inline-start" />{text.retry}
            </Button>
          )}
          {d.power && d.connection === "offline" && (
            <Button size="sm" variant="outline" aria-disabled={whole.busy} onClick={() => void whole.run("online")}>
              <Wifi data-icon="inline-start" />{text.online}
            </Button>
          )}
          {settings && (
            // Someone whose charger is refused should not start with its settings.
            <Button size="sm" variant={isRefused(d) ? "ghost" : "outline"} className={isRefused(d) ? "order-last" : undefined}
              onClick={() => onCorrect(settings)}><Pencil data-icon="inline-start" />{isRefused(d) ? text.wrong : text.edit}</Button>
          )}
          {log}
        </div>
        {whole.result}
        {problems}
      </>
    )
  } else if (transaction === "ended" && !running) {
    step = "unplug"
    body = (
      <>
        <p>{text.unplug}</p>
        <div><Button size="sm" aria-disabled={busy} onClick={() => void run("unplug")}><Unplug data-icon="inline-start" />{messages.drive.unplug}</Button></div>
        {result}
      </>
    )
  } else if (running) {
    step = "charge"
    body = (
      <>
        <p>{k.state === "charging" ? format(text.charging, { csms: terms.csms }) : text.idle}</p>
        <dl className="guide-facts">
          <div><dt>{messages.details.state}</dt><dd><Reading value={k.state} /></dd></div>
          <div><dt>{messages.details.power}</dt><dd>{power(k.powerW ?? 0)}</dd></div>
          <div><dt>{messages.details.energy}</dt><dd>{energy(k.meterWh ?? 0)}</dd></div>
          {k.ev && <div><dt>{messages.details.ev}</dt><dd>{k.ev.soc.toLocaleString(undefined, { style: "percent" })}</dd></div>}
        </dl>
        <div className="flex flex-wrap gap-2">
          <Button size="sm" aria-disabled={busy} onClick={() => void run("stop")}><Square data-icon="inline-start" />{messages.drive.stop}</Button>
          {log}
        </div>
        {result}
      </>
    )
  } else if (k.ev) {
    step = "tag"
    body = (
      <>
        <p>{format(text.tag, { csms: terms.csms })}</p>
        <form noValidate className="flex flex-wrap gap-2" onSubmit={(event: FormEvent) => {
          event.preventDefault()
          if (tag.trim()) return void run("tap", { tag: (lastTag.value = tag.trim()) })
          setReport({ ok: false, text: messages.drive.noTag })
          document.getElementById("guide-tag")?.focus()
        }}>
          <TagInput id="guide-tag" value={tag} onChange={setTag} />
          <Button size="sm" type="submit" aria-disabled={busy}><CreditCard data-icon="inline-start" />{messages.drive.present}</Button>
          {log}
        </form>
        {result}
        {problems}
      </>
    )
  } else {
    step = "plug"
    body = (
      <>
        <p>{format(text.plug, { id: charger.id, evse: terms.evse, number: k.evse })}</p>
        <div><Button size="sm" aria-disabled={busy} onClick={() => void run("plug")}><Plug data-icon="inline-start" />{messages.drive.plug}</Button></div>
        {result}
      </>
    )
  }
  if ((k?.fault || d?.fault || k?.state === "faulted") && step !== "boot" && step !== "done") body = <><p role="alert">{text.faulted}</p>{body}</>

  return (
    <>
      <ReportNotice report={state.report} setReport={state.setReport} />
      {lifecycle.dialog}
      <div className="flex flex-wrap items-center gap-3 text-sm">
        {id}<span className="text-muted-foreground">{charger.site}</span>
        <Button size="sm" variant="ghost" onClick={() => navigate(charger)}>{format(text.see, { id: charger.id })}</Button>
        <Button size="sm" variant="ghost" onClick={() => setGuide(() => noGuide)}>{complete ? text.again : text.other}</Button>
      </div>
      {complete && (
        <div className="rounded-lg border bg-tint p-4 text-sm">
          <p className="font-medium">{text.complete}</p>
          <p>{format(text.finished, { csms: terms.csms })}</p>
        </div>
      )}
      <Steps current={step}>{body}</Steps>
    </>
  )
}

// Guide takes a charger through its first transaction, one step at a time.
export function Guide(props: Props) {
  const { guide, navigate, onDismiss } = props
  return (
    <div className="page">
      <h1>{messages.pages.guide}</h1>
      <p className="text-sm text-muted-foreground">{format(text.intro, { csms: terms.csms })}</p>
      {guide.charger ? <Progress key={chargerKey(guide.charger)} {...props} charger={guide.charger} /> : <Setup {...props} />}
      {!guide.complete && (
        <div>
          <Button variant="ghost" size="sm" onClick={() => {
            onDismiss()
            navigate("overview")
          }}>{text.dismiss}</Button>
        </div>
      )}
    </div>
  )
}
