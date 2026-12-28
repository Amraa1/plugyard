import { useId, useState, type FormEvent } from "react"
import { CreditCard, LockOpen, Plug, Square, Unplug } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import type { Details } from "./details"
import { format, messages } from "./messages"
import type { ChargerRef } from "./router"
import { managementRequest } from "./session"
import { terms } from "./terms"

const text = messages.drive

type Connector = Details["connectors"][number]
type Outcome = keyof typeof text.outcomes
type Result = { site: string; id: string; outcome: Outcome; message: string }
export type ActionRequest = { action: string; evse?: number; connector?: number; tag?: string }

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

// Drive holds what a driver can do at one connector.
export function Drive({ charger, connector: k, siblings, onExpired }: {
  charger: Details; connector: Connector; siblings: Connector[]; onExpired: () => void
}) {
  const [busy, setBusy] = useState(false)
  const [tag, setTag] = useState("")
  const [report, setReport] = useState<{ ok: boolean; text: string }>()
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

  async function run(action: string, more: Partial<ActionRequest> = {}) {
    if (busy) return
    setBusy(true)
    setReport(undefined)
    const results = await act([charger], { action, evse: k.evse, connector: k.connector, ...more })
    setBusy(false)
    if (!results) return onExpired()
    if (typeof results === "string") return setReport({ ok: false, text: results })
    const [{ outcome, message }] = results
    setReport({ ok: outcome === "succeeded", text: outcomeText(outcome, message) })
  }
  function present(event: FormEvent) {
    event.preventDefault()
    if (tag.trim()) return void run("tap", { tag: tag.trim() })
    setReport({ ok: false, text: text.noTag })
    document.getElementById(id)?.focus()
  }

  return (
    <div role="group" className="drive" aria-busy={busy}
      aria-label={format(text.label, { evse: terms.evse, number: k.evse, connector: k.connector })}>
      <div className="flex flex-wrap gap-2">
        {k.ev ? (
          <Button size="sm" variant="outline" aria-disabled={busy} onClick={() => void run("unplug")}>
            <Unplug data-icon="inline-start" />{text.unplug}
          </Button>
        ) : (
          <Button size="sm" disabled={sibling} aria-disabled={busy} onClick={() => void run("plug")}>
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
      <form noValidate className="flex gap-2" onSubmit={present}>
        <Input id={id} aria-label={text.tag} placeholder={text.tagHint} autoComplete="off" spellCheck={false}
          className="h-8 font-mono" value={tag} onChange={(event) => setTag(event.target.value)} />
        <Button size="sm" type="submit" variant="outline" aria-disabled={busy}>
          <CreditCard data-icon="inline-start" />{text.present}
        </Button>
      </form>
      {note && <p>{note}</p>}
      <p role={report && !report.ok ? "alert" : "status"} data-ok={report?.ok} className="outcome">
        {busy ? text.working : report?.text}
      </p>
    </div>
  )
}
