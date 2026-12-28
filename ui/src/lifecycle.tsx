import { useRef, useState, type ReactNode } from "react"
import { Zap } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Field, FieldContent, FieldDescription, FieldLabel, FieldTitle } from "@/components/ui/field"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import type { Charger, Site } from "./inventory"
import { format, messages } from "./messages"
import { Modal } from "./modal"
import { Rich } from "./rich"
import { managementRequest } from "./session"
import { terms } from "./terms"

const text = messages.lifecycle

export type Op = "start" | "stop" | "restart" | "remove"
// An action on the listed chargers of a site, or on the whole site.
export type Action = { op: Op; site: string; ids?: string[] }
export type Report = { ok: boolean; summary: string; details: string[] }

type Result = { site: string; id: string; outcome: keyof typeof text.outcomes; message: string }
type Failure = { kind: string; message: string }

function count(chargers: number) {
  return format(chargers === 1 ? messages.inventory.charger : messages.inventory.chargers, { count: chargers })
}

// The chargers that an action changes. Starting leaves running chargers
// alone, and stopping leaves stopped ones alone.
export function targets(op: Op, chargers: Charger[]) {
  if (op === "remove") return chargers
  return chargers.filter((c) => c.power === (op !== "start"))
}

// perform returns undefined when the browser session has expired.
export async function perform(
  action: Action, affected: Charger[], reset: boolean,
): Promise<Report | undefined> {
  const { op, site } = action
  // A site restarts through its running chargers, so that it keeps its process.
  const whole = !action.ids && op !== "restart"
  const unconfirmed = { ok: false, summary: text.unconfirmed, details: [] }
  let response: Response
  let body: unknown
  try {
    response = await managementRequest(whole ? "/_ui/sites/power" : "/_ui/chargers/power", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(whole ? { op, site, reset } : {
        op: op === "remove" ? "rm" : op,
        chargers: affected.map(({ id }) => ({ site, id })),
        // Only stop what the confirmation showed as running.
        force: op === "remove" && affected.some((c) => c.power),
      }),
    })
    if (response.status === 401 || response.status === 403) return undefined
    body = await response.json()
  } catch {
    return unconfirmed
  }
  if (!response.ok) {
    const { kind, message } = body as Failure
    const summaries: Record<string, string> = {
      version_conflict: text.versionConflict, unavailable: text.unconfirmed, failed: text.failed,
    }
    return { ok: false, summary: summaries[kind] ?? text.refused, details: [message] }
  }
  if (whole) {
    const { result } = body as { result: keyof typeof text.siteResults }
    return { ok: result !== "all_declared_stopped", summary: format(text.siteResults[result], { site }), details: [] }
  }
  const { results } = body as { results: Result[] }
  const missed = results.filter((r) => r.outcome !== "succeeded")
  const done = results.length - missed.length
  return {
    ok: missed.length === 0,
    summary: missed.length === 0
      ? format(text.done[op], { chargers: count(done), site })
      : format(text.partial, { done, total: results.length, site }),
    details: missed.map((r) => format(text.outcomes[r.outcome], { id: r.id, message: r.message })),
  }
}

function Consequences({ op, whole, site }: { op: Op; whole: boolean; site: Site }) {
  if (site.unsaved && op !== "restart") return whole ? text.unsavedSite : text.unsavedChargers
  if (op === "stop") return text.stopKeeps
  if (op === "restart") return text.restartBoots
  return <Rich text={text.removeDeletes} values={{ command: <code>{terms.siteUp}</code> }} />
}

// Confirm shows what a disruptive action affects. The site is the live one,
// so a transaction that starts while the dialog is open appears in it. It
// stops following the site once confirmed.
export function Confirm({ action, site: live, busy, onCancel, onConfirm }: {
  action: Action; site?: Site; busy: boolean
  onCancel: () => void; onConfirm: (affected: Charger[], reset: boolean) => void
}) {
  const [saved, setSaved] = useState<"keep" | "delete">("keep")
  const latest = useRef(live)
  if (!busy) latest.current = live
  const site = latest.current
  const { op, ids } = action
  const whole = !ids
  const chosen = site?.chargers.filter((c) => !ids || ids.includes(c.id)) ?? []
  const affected = targets(op, chosen)
  const transactions = affected.flatMap((c) => c.connectors ?? []).filter((k) => k.transaction).length
  const title = format(text.titles[op], { target: whole ? action.site : count(affected.length) })
  const choice = whole && op === "remove" && !site?.unsaved
  const gone = !site || affected.length === 0

  let consequences: ReactNode = null
  if (site && choice) {
    const command = <code>{site.standalone ? terms.run : terms.siteUp}</code>
    consequences = (
      <RadioGroup value={saved} disabled={busy} aria-label={text.savedState}
        onValueChange={(value) => setSaved(value as typeof saved)}>
        {(["keep", "delete"] as const).map((value) => (
          <FieldLabel key={value} htmlFor={"saved-" + value}>
            <Field orientation="horizontal">
              <RadioGroupItem id={"saved-" + value} value={value} />
              <FieldContent>
                <FieldTitle>{value === "keep" ? text.keep : text.delete}</FieldTitle>
                <FieldDescription>
                  {value === "keep" ? <Rich text={text.keepHint} values={{ command }} /> : text.deleteHint}
                </FieldDescription>
              </FieldContent>
            </Field>
          </FieldLabel>
        ))}
      </RadioGroup>
    )
  } else if (site) consequences = <p><Consequences op={op} whole={whole} site={site} /></p>

  return (
    <Modal label={title} className="confirm" onClose={() => !busy && onCancel()}>
      <div className="flex flex-col gap-4 p-5 text-sm" aria-busy={busy}>
        <div>
          <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
          {!whole && <p className="text-muted-foreground">{format(text.onSite, { site: action.site })}</p>}
        </div>
        {gone ? <p>{text.gone}</p> : (
          <>
            <ul className="max-h-52 overflow-auto rounded-md border" aria-label={text.affected} tabIndex={0}>
              {affected.map((c) => (
                <li key={c.id} className="flex flex-wrap items-center gap-x-3 border-b px-3 py-2 last:border-b-0">
                  <strong className="font-mono">{c.id}</strong>
                  <span className="mr-auto text-muted-foreground">{c.name}</span>
                  {c.connectors?.filter((k) => k.transaction).map((k) => (
                    <span key={k.evse + "-" + k.connector} className="flex items-center gap-1 text-warning">
                      <Zap size={14} />{format(text.transactionOn, { evse: terms.evse, number: k.evse })}
                    </span>
                  ))}
                </li>
              ))}
            </ul>
            <p role="status" className={transactions ? "font-medium text-warning" : ""}>
              {transactions === 0 ? text.noTransactions
                : format(transactions === 1 ? text.transaction : text.transactions, { count: transactions })}
            </p>
            {consequences}
          </>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button variant="outline" disabled={busy} autoFocus onClick={onCancel}>{text.cancel}</Button>
          <Button variant={op === "remove" ? "destructive" : "default"} disabled={busy || gone}
            onClick={() => onConfirm(affected, choice && saved === "delete")}>
            {busy ? text.working : text.confirm[op]}
          </Button>
        </div>
      </div>
    </Modal>
  )
}
