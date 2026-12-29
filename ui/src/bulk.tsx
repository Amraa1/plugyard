import { useId, useState } from "react"
import { Zap } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Field, FieldLabel } from "@/components/ui/field"
import { NativeSelect, NativeSelectOptGroup, NativeSelectOption } from "@/components/ui/native-select"
import type { Row } from "./charger-rows"
import { Commands, execCommands } from "./command"
import { Choice, useFault } from "./disrupt"
import { act, lastTag, TagInput, type ActionRequest } from "./drive"
import type { Connector } from "./inventory"
import { count, type Report } from "./lifecycle"
import { format, messages } from "./messages"
import { Modal } from "./modal"
import { useSaved } from "./simulation"
import { terms } from "./terms"

const text = messages.bulk
type Name = keyof typeof text.actions
const connectorActions: Name[] = ["plug", "tap", "stop", "unplug", "unlock"]
const faultActions: Name[] = ["fault", "clear"]

// placeKey names a connector by its numbers. Nothing stands for the whole charger.
const placeKey = (k?: Connector) => (k ? k.evse + "/" + k.connector : "")

// Bulk runs one simulated action on every chosen charger. The rows are live,
// so the preview follows what happens while the dialog is open.
export function Bulk({ rows: live, onClose, onExpired, onReport }: {
  rows: Row[]; onClose: () => void; onExpired: () => void; onReport: (report: Report) => void
}) {
  const [name, setName] = useState<Name>("plug")
  const [picked, setPicked] = useState("")
  const [tag, setTag] = useState(lastTag.value)
  const [ev, setEV] = useState("")
  const [seconds, setSeconds] = useState<keyof typeof messages.disrupt.durations>("0")
  const [step, setStep] = useState<keyof typeof messages.disrupt.steps>("download")
  const [problem, setProblem] = useState("")
  const [running, setRunning] = useState<Row[]>()
  const { fault, fields } = useFault()
  const { evs } = useSaved()
  const id = useId()
  const rows = running ?? live
  const busy = !!running

  const addressed = connectorActions.includes(name)
  const places = [...new Map(rows.flatMap((row) => row.charger.connectors ?? []).map((k) => [placeKey(k), k])).values()]
    .sort((a, b) => a.evse - b.evse || a.connector - b.connector)
  // An address must be one that a charger has, unless it can be left out.
  const place = places.find((k) => placeKey(k) === picked) ?? (addressed ? places[0] : undefined)
  const targets = rows.map((row) => {
    const connectors = row.charger.connectors ?? []
    const here = place ? connectors.filter((k) => placeKey(k) === placeKey(place)) : connectors
    return {
      row, state: place && here[0]?.state, transaction: here.some((k) => k.transaction),
      issue: !row.charger.power ? text.stopped : addressed && !place || place && here.length === 0 ? text.missing : "",
    }
  })
  const ready = targets.filter((target) => !target.issue).length
  const transactions = targets.filter((target) => target.transaction).length
  const sites = [...new Set(rows.map((row) => row.site))]

  const request: ActionRequest = { action: name }
  if (place && (addressed || faultActions.includes(name))) Object.assign(request, { evse: place.evse, connector: place.connector })
  if (name === "tap") request.tag = tag.trim()
  if (name === "plug") request.ev = evs.find((saved) => saved.name === ev)
  if (name === "offline") request.seconds = Number(seconds)
  if (name === "fault") request.fault = fault
  if (name === "fail") request.fail = step
  const refs = rows.map((row) => ({ site: row.site.name, id: row.charger.id }))

  async function run() {
    if (name === "tap") {
      if (!request.tag) {
        setProblem(messages.drive.noTag)
        return document.getElementById(id + "tag")?.focus()
      }
      lastTag.value = request.tag
    }
    setProblem("")
    setRunning(live)
    const results = await act(refs, request)
    onClose()
    if (!results) return onExpired()
    if (typeof results === "string") return onReport({ ok: false, summary: results, details: [] })
    const missed = results.filter((result) => result.outcome !== "succeeded")
    const values = { action: text.actions[name], chargers: count(results.length) }
    onReport({
      ok: missed.length === 0,
      summary: missed.length === 0 ? format(text.done, values)
        : format(text.partial, { ...values, done: results.length - missed.length }),
      details: missed.map(({ site, id, outcome, message }) => {
        const shown = { id: format(messages.lifecycle.scoped, { site, id }), message }
        return outcome === "refused" ? format(text.refused, { ...shown, csms: terms.csms })
          : format(messages.lifecycle.outcomes[outcome], shown)
      }),
    })
  }

  const title = format(text.title, { chargers: count(rows.length) })
  return (
    <Modal label={title} className="confirm" onClose={() => !busy && onClose()}>
      <form noValidate className="flex flex-col gap-4 p-5 text-sm" aria-busy={busy} onSubmit={(event) => {
        event.preventDefault()
        if (!busy && ready > 0) void run()
      }}>
        <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
        <fieldset disabled={busy} className="grid gap-3">
          <Field>
            <FieldLabel htmlFor={id + "action"}>{text.action}</FieldLabel>
            <NativeSelect id={id + "action"} autoFocus value={name} onChange={(event) => {
              setName(event.target.value as Name)
              setPicked("")
              setProblem("")
            }}>
              {(Object.keys(text.actions) as Name[]).map((key) => (
                <NativeSelectOption key={key} value={key}>{text.actions[key]}</NativeSelectOption>
              ))}
            </NativeSelect>
          </Field>
          {(addressed || faultActions.includes(name)) && (
            <Field>
              <FieldLabel htmlFor={id + "place"}>{text.where}</FieldLabel>
              <NativeSelect id={id + "place"} value={placeKey(place)} onChange={(event) => setPicked(event.target.value)}>
                {!addressed && <NativeSelectOption value="">{text.whole}</NativeSelectOption>}
                {places.map((k) => (
                  <NativeSelectOption key={placeKey(k)} value={placeKey(k)}>
                    {format(text.connector, { evse: terms.evse, number: k.evse, connector: k.connector })}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </Field>
          )}
          <div className="flex flex-wrap gap-2 empty:hidden">
            {name === "plug" && (
              <NativeSelect size="sm" aria-label={messages.drive.ev} value={ev} onChange={(event) => setEV(event.target.value)}>
                <NativeSelectOption value="">{messages.drive.defaultEV}</NativeSelectOption>
                {evs.length > 0 && (
                  <NativeSelectOptGroup label={messages.drive.ownEVs}>
                    {evs.map((saved) => <NativeSelectOption key={saved.name} value={saved.name}>{saved.name}</NativeSelectOption>)}
                  </NativeSelectOptGroup>
                )}
              </NativeSelect>
            )}
            {name === "tap" && <TagInput id={id + "tag"} value={tag} onChange={setTag} />}
            {name === "offline" && (
              <Choice label={messages.disrupt.offlineFor} options={messages.disrupt.durations} value={seconds} onChange={setSeconds} />
            )}
            {name === "fault" && fields}
            {name === "fail" && (
              <Choice label={messages.disrupt.step} options={messages.disrupt.steps} value={step} onChange={setStep} />
            )}
          </div>
        </fieldset>
        {problem && <p role="alert" className="text-destructive">{problem}</p>}
        {rows.length === 0 ? <p>{text.gone}</p> : (
          <>
            <div role="group" className="max-h-52 overflow-auto rounded-md border" aria-label={messages.lifecycle.affected} tabIndex={0}>
              {sites.map((site) => (
                <div key={site.ref} role="group" aria-label={site.name} className="border-b last:border-b-0">
                  <h3 className="bg-muted px-3 py-1.5 font-medium">{site.name}</h3>
                  <ul>
                    {targets.filter(({ row }) => row.site === site).map(({ row, state, issue, transaction }) => (
                      <li key={row.key} className="flex flex-wrap items-center gap-x-3 border-b px-3 py-2 last:border-b-0">
                        <strong className="mr-auto font-mono">{row.charger.id}</strong>
                        {transaction && <span className="flex items-center gap-1 text-warning"><Zap size={14} />{text.transaction}</span>}
                        <span className={issue ? "text-warning" : "text-muted-foreground capitalize"}>{issue || state}</span>
                      </li>
                    ))}
                  </ul>
                </div>
              ))}
            </div>
            <div role="status">
              <p>{ready === rows.length ? format(text.allReady, { total: ready }) : format(text.ready, { ready, total: rows.length })}</p>
              {transactions > 0 && <p>{format(text.transactions, { count: transactions })}</p>}
            </div>
          </>
        )}
        {name === "tap" && !request.tag ? <Commands lines={[]} note={messages.command.needsTag} />
          : <Commands lines={execCommands(refs, request)} />}
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="outline" disabled={busy} onClick={onClose}>{messages.lifecycle.cancel}</Button>
          <Button type="submit" disabled={busy || ready === 0}>
            {busy ? messages.lifecycle.working : format(text.run, { chargers: count(rows.length) })}
          </Button>
        </div>
      </form>
    </Modal>
  )
}
