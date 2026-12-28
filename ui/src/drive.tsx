import { useId, useState, type FormEvent, type ReactNode } from "react"
import { CreditCard, LockOpen, Plug, Square, Unplug } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { NativeSelect, NativeSelectOptGroup, NativeSelectOption } from "@/components/ui/native-select"
import { Commands, execCommands } from "./command"
import type { Details } from "./details"
import { FaultControl } from "./disrupt"
import { format, messages } from "./messages"
import type { ChargerRef } from "./router"
import { managementRequest } from "./session"
import { evFields, EVFields, focusFirst, newEV, readEV, useSaved, type EV } from "./simulation"
import { terms } from "./terms"

const text = messages.drive

type Connector = Details["connectors"][number]
type Outcome = keyof typeof text.outcomes
type Result = { site: string; id: string; outcome: Outcome; message: string }
export type ActionRequest = { action: string; evse?: number; connector?: number; tag?: string; preset?: string; ev?: Omit<EV, "name">
  fault?: { kind: string; info?: string; vendorCode?: string; stopsCharging?: boolean }; seconds?: number; fail?: string
}

// act runs an action on chargers. It returns undefined when the browser
// session has expired, and a text when none of them was reached.
export async function act(chargers: ChargerRef[], request: ActionRequest): Promise<Result[] | string | undefined> {
  const failures = messages.lifecycle
  try {
    const response = await managementRequest("/_ui/chargers/action", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ...request, chargers: chargers.map(({ site, id }) => ({ site, id })) }),
    })
    if (response.status === 401 || response.status === 403) return undefined
    const body = await response.json()
    if (response.ok) return body.results
    return body.kind === "version_conflict" ? failures.versionConflict
      : body.kind === "failed" ? failures.unconfirmed
        : failures.refused + " " + body.message
  } catch {
    return failures.unconfirmed
  }
}

// The simulator's messages have no full stop.
export function outcomeText(outcome: Outcome, message: string) {
  return format(text.outcomes[outcome], { message, csms: terms.csms })
}

// useAct runs one action at a time at one place and keeps what came of it.
export function useAct(charger: ChargerRef, place: { evse?: number; connector?: number }, onExpired: () => void) {
  const [busy, setBusy] = useState(false)
  const [report, setReport] = useState<{ ok: boolean; text: string }>()
  const [last, setLast] = useState<ActionRequest>()
  async function run(action: string, more: Partial<ActionRequest> = {}) {
    if (busy) return
    setBusy(true)
    setReport(undefined)
    const request = { action, ...place, ...more }
    setLast(request)
    const results = await act([charger], request)
    setBusy(false)
    if (!results) return onExpired()
    if (typeof results === "string") return setReport({ ok: false, text: results })
    const [{ outcome, message }] = results
    setReport({ ok: outcome === "succeeded", text: outcomeText(outcome, message) })
  }
  const result: ReactNode = (
    <>
      <p role={report && !report.ok ? "alert" : "status"} data-ok={report?.ok} className="outcome">
        {busy ? text.working : report?.text}
      </p>
      {last && <Commands lines={execCommands([charger], last)} />}
    </>
  )
  return { busy, run, setReport, result }
}

// The tag presented last, to try it on another charger.
export const lastTag = { value: "" }

export function TagInput({ id, value, onChange }: { id: string; value: string; onChange: (value: string) => void }) {
  const { tags } = useSaved()
  return (
    <>
      {tags.length > 0 && (
        <NativeSelect size="sm" aria-label={text.savedTags} value={tags.find((saved) => saved.tag === value)?.name ?? ""}
          onChange={(event) => onChange(tags.find((saved) => saved.name === event.target.value)?.tag ?? "")}>
          <NativeSelectOption value="">{text.chooseTag}</NativeSelectOption>
          {tags.map(({ name }) => <NativeSelectOption key={name} value={name}>{name}</NativeSelectOption>)}
        </NativeSelect>
      )}
      <Input id={id} aria-label={text.tag} placeholder={text.tagHint} autoComplete="off" spellCheck={false}
        className="h-8 min-w-32 flex-1 font-mono" value={value} onChange={(event) => onChange(event.target.value)} />
    </>
  )
}

// Drive holds what a driver can do at one connector.
export function Drive({ charger, connector: k, siblings, presets, onExpired }: {
  charger: Details; connector: Connector; siblings: Connector[]; presets: string[]; onExpired: () => void
}) {
  const { busy, run, setReport, result } = useAct(charger, { evse: k.evse, connector: k.connector }, onExpired)
  const [tag, setTag] = useState(lastTag.value)
  // The EV to plug in: nothing for the default, or a kind and a name.
  const [choice, setChoice] = useState("")
  const [custom, setCustom] = useState(newEV)
  const [errors, setErrors] = useState<Partial<Record<keyof EV, string>>>({})
  const { evs, manage } = useSaved()
  const id = useId()
  const sibling = siblings.some((other) => other !== k && other.ev)
  const legacy = charger.protocol === "1.6"
  // An OCPP 2.0.1 charger can also give up a tag that waits for an EV.
  const stoppable = !!k.transaction || (!legacy && k.state === "authorized")
  const locked = !legacy && !!k.transaction
  const note = sibling && !k.ev ? format(text.reasons.sibling, { evse: terms.evse })
    : locked ? text.reasons.authorized
      : k.transaction ? text.unlockStops
        : !k.ev && k.state === "idle" ? text.reasons.unplugged : ""

  function plug() {
    if (choice === "custom") {
      const result = readEV(custom)
      setErrors("errors" in result ? result.errors : {})
      if ("errors" in result) return focusFirst(id, result.errors, evFields)
      return void run("plug", { ev: result.ev })
    }
    const name = choice.slice(choice.indexOf(":") + 1)
    if (choice.startsWith("site:")) return void run("plug", { preset: name })
    void run("plug", { ev: evs.find((ev) => choice === "own:" + ev.name) })
  }
  function present(event: FormEvent) {
    event.preventDefault()
    if (tag.trim()) {
      lastTag.value = tag.trim()
      return void run("tap", { tag: lastTag.value })
    }
    setReport({ ok: false, text: text.noTag })
    document.getElementById(id + "tag")?.focus()
  }

  return (
    <div role="group" className="drive" aria-busy={busy}
      aria-label={format(text.label, { evse: terms.evse, number: k.evse, connector: k.connector })}>
      {!k.ev && !sibling && (
        <NativeSelect size="sm" aria-label={text.ev} value={choice} onChange={(event) => {
          setChoice(event.target.value)
          setErrors({})
        }}>
          <NativeSelectOption value="">{text.defaultEV}</NativeSelectOption>
          {evs.length > 0 && (
            <NativeSelectOptGroup label={text.ownEVs}>
              {evs.map(({ name }) => <NativeSelectOption key={name} value={"own:" + name}>{name}</NativeSelectOption>)}
            </NativeSelectOptGroup>
          )}
          {presets.length > 0 && (
            <NativeSelectOptGroup label={text.sitePresets}>
              {presets.map((name) => <NativeSelectOption key={name} value={"site:" + name}>{name}</NativeSelectOption>)}
            </NativeSelectOptGroup>
          )}
          <NativeSelectOption value="custom">{text.customEV}</NativeSelectOption>
        </NativeSelect>
      )}
      {!k.ev && !sibling && choice === "custom" && <EVFields id={id} draft={custom} errors={errors} onChange={setCustom} />}
      <div className="flex flex-wrap gap-2">
        {k.ev ? (
          <Button size="sm" variant="outline" aria-disabled={busy} onClick={() => void run("unplug")}>
            <Unplug data-icon="inline-start" />{text.unplug}
          </Button>
        ) : (
          <Button size="sm" disabled={sibling} aria-disabled={busy} onClick={plug}>
            <Plug data-icon="inline-start" />{text.plug}
          </Button>
        )}
        <Button size="sm" variant="outline" disabled={!stoppable} aria-disabled={busy} onClick={() => void run("stop")}>
          <Square data-icon="inline-start" />{text.stop}
        </Button>
        <Button size="sm" variant="outline" disabled={locked} aria-disabled={busy} onClick={() => void run("unlock")}>
          <LockOpen data-icon="inline-start" />{text.unlock}
        </Button>
      </div>
      <form noValidate className="flex flex-wrap gap-2" onSubmit={present}>
        <TagInput id={id + "tag"} value={tag} onChange={setTag} />
        <Button size="sm" type="submit" variant="outline" aria-disabled={busy}>
          <CreditCard data-icon="inline-start" />{text.present}
        </Button>
      </form>
      {note && <p>{note}</p>}
      <FaultControl fault={k.fault} busy={busy} run={run} />
      {result}
      {manage && <small>{manage}</small>}
    </div>
  )
}
