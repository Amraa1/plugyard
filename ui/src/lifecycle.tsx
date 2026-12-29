import { useEffect, useRef, useState, type ReactNode, type Dispatch, type SetStateAction } from "react"
import { Play, PowerOff, RotateCw, Square, Trash2, X, Zap } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Field, FieldContent, FieldDescription, FieldLabel, FieldTitle } from "@/components/ui/field"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { Commands, powerCommands, siteCommand } from "./command"
import type { Charger, Site } from "./inventory"
import { format, messages } from "./messages"
import { Modal } from "./modal"
import { Notice } from "./notice"
import { Rich } from "./rich"
import type { ChargerRef } from "./router"
import { managementRequest } from "./session"
import { terms } from "./terms"

const text = messages.lifecycle

export type Op = "start" | "stop" | "restart" | "remove" | "kill"
// An action on a whole site, or on chargers of one or more sites.
export type Action = { op: Op; site: string } | { op: Op; chargers: ChargerRef[] }
type Target = { site: Site; charger: Charger }
export type Report = { ok: boolean; summary: string; details: string[] }

type Result = { site: string; id: string; outcome: keyof typeof text.outcomes; message: string }
type Failure = { kind: string; message: string }

export function count(chargers: number) {
  return format(chargers === 1 ? messages.inventory.charger : messages.inventory.chargers, { count: chargers })
}

// The chargers that an action changes. Starting leaves running chargers
// alone, and stopping leaves stopped ones alone.
export function targets(op: Op, chargers: Charger[]) {
  if (op === "remove") return chargers
  return chargers.filter((c) => c.power === (op !== "start"))
}

export function chargerKey({ site, id }: ChargerRef) {
  return JSON.stringify([site, id])
}

// The chargers that an action changes now, in the order of the sites.
function resolve(action: Action, sites: Site[]): Target[] {
  const wanted = "chargers" in action ? new Set(action.chargers.map(chargerKey)) : undefined
  return sites.flatMap((site) => {
    if ("site" in action && site.name !== action.site) return []
    const chosen = wanted ? site.chargers.filter((c) => wanted.has(chargerKey({ site: site.name, id: c.id }))) : site.chargers
    return targets(action.op, chosen).map((charger) => ({ site, charger }))
  })
}

// A site by name, or how many there are.
export function place(sites: string[]) {
  return sites.length === 1 ? sites[0] : format(text.sites, { count: sites.length })
}

// perform returns undefined when the browser session has expired.
async function perform(action: Action, affected: Target[], reset: boolean): Promise<Report | undefined> {
  const { op } = action
  const names = [...new Set(affected.map((t) => t.site.name))]
  const site = "site" in action ? action.site : place(names)
  // A site restarts through its running chargers, so that it keeps its process.
  const whole = "site" in action && op !== "restart"
  const unconfirmed = { ok: false, summary: text.unconfirmed, details: [] }
  let response: Response
  let body: unknown
  try {
    response = await managementRequest(whole ? "/_ui/sites/power" : "/_ui/chargers/power", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(whole ? { op, site, reset } : {
        op: op === "remove" ? "rm" : op,
        // Only stop what the confirmation showed as running.
        chargers: affected.map((t) => ({
          site: t.site.name, id: t.charger.id, force: op === "remove" && !!t.charger.power,
        })),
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
    details: missed.map((r) => format(text.outcomes[r.outcome], {
      id: names.length > 1 ? format(text.scoped, { site: r.site, id: r.id }) : r.id, message: r.message,
    })),
  }
}

function Consequences({ op, whole, sites }: { op: Op; whole: boolean; sites: Site[] }) {
  const unsaved = op === "restart" ? [] : sites.filter((site) => site.unsaved)
  return (
    <>
      {unsaved.length < sites.length && (
        <p>
          {op === "stop" ? text.stopKeeps : op === "kill" ? text.killDrops : op === "restart" ? text.restartBoots
            : <Rich text={text.removeDeletes} values={{ command: <code>{terms.siteUp}</code> }} />}
        </p>
      )}
      {unsaved.map((site) => (
        <p key={site.ref}>
          {whole ? text.unsavedSite : sites.length === 1 ? text.unsavedChargers
            : format(text.unsavedChargersOn, { site: site.name })}
        </p>
      ))}
    </>
  )
}

// Confirm shows what a disruptive action affects. The sites are the live ones,
// so a transaction that starts while the dialog is open appears in it. It
// stops following them once confirmed.
function Confirm({ action, sites: live, busy, onCancel, onConfirm }: {
  action: Action; sites: Site[]; busy: boolean
  onCancel: () => void; onConfirm: (affected: Target[], reset: boolean) => void
}) {
  const [saved, setSaved] = useState<"keep" | "delete">("keep")
  const latest = useRef(live)
  if (!busy) latest.current = live
  const { op } = action
  const whole = "site" in action
  const affected = resolve(action, latest.current)
  const sites = [...new Set(affected.map((t) => t.site))]
  const site = whole ? latest.current.find((s) => s.name === action.site) : undefined
  const transactions = affected.flatMap((t) => t.charger.connectors ?? []).filter((k) => k.transaction).length
  const title = format(text.titles[op], { target: whole ? action.site : count(affected.length) })
  const choice = whole && op === "remove" && !site?.unsaved
  const gone = affected.length === 0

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
  } else consequences = <Consequences op={op} whole={whole} sites={sites} />

  return (
    <Modal label={title} className="confirm" onClose={() => !busy && onCancel()}>
      <div className="flex flex-col gap-4 p-5 text-sm" aria-busy={busy}>
        <div>
          <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
          {!whole && !gone && (
            <p className="text-muted-foreground">
              {sites.length === 1 ? format(text.onSite, { site: sites[0].name })
                : format(text.onSites, { sites: format(text.sites, { count: sites.length }) })}
            </p>
          )}
        </div>
        {gone ? <p>{text.gone}</p> : (
          <>
            <div role="group" className="max-h-52 overflow-auto rounded-md border" aria-label={text.affected} tabIndex={0}>
              {sites.map((on) => (
                <div key={on.ref} role="group" aria-label={on.name} className="border-b last:border-b-0">
                  {sites.length > 1 && <h3 className="bg-muted px-3 py-1.5 font-medium">{on.name}</h3>}
                  <ul>
                    {affected.filter((t) => t.site === on).map(({ charger: c }) => (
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
                </div>
              ))}
            </div>
            <p role="status" className={transactions ? "font-medium text-warning" : ""}>
              {transactions === 0 ? text.noTransactions
                : format(transactions === 1 ? text.transaction : text.transactions, { count: transactions })}
            </p>
            {consequences}
            <Commands lines={whole && op !== "restart" && op !== "kill" ? [siteCommand(op, action.site, choice && saved === "delete")]
              : powerCommands(op, affected.map((t) => ({ site: t.site.name, id: t.charger.id })),
                op === "remove" && affected.some((t) => t.charger.power))} />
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

export const icons = { start: Play, stop: Square, restart: RotateCw, remove: Trash2, kill: PowerOff }

// The actions that would change at least one of the chargers.
// Cutting the power is a simulated interruption, offered where asked for.
export function Actions({ label, names, chargers, only = ["start", "stop", "restart", "remove"], busy, onAct }: {
  label: string; names: Record<Op, string>; chargers: Charger[]; only?: Op[]; busy: boolean; onAct: (op: Op) => void
}) {
  return (
    <div role="group" aria-label={label} className="flex flex-wrap gap-2">
      {only.filter((op) => targets(op, chargers).length > 0).map((op) => {
        const Icon = icons[op]
        return (
          <Button key={op} variant="outline" size="sm" disabled={busy} onClick={() => onAct(op)}>
            <Icon data-icon="inline-start" />
            {names[op]}
          </Button>
        )
      })}
    </div>
  )
}

// useLifecycle runs actions on the live sites, after a confirmation where one
// is needed. Render the dialog that it returns.
export function useLifecycle({ sites, refresh, expire, setReport }: {
  sites: Site[]; refresh: () => Promise<void>; expire: () => void; setReport: (report?: Report) => void
}) {
  const [asked, setAsked] = useState<{ action: Action; onSuccess?: () => void }>()
  const [busy, setBusy] = useState(false)

  async function run({ action, onSuccess }: NonNullable<typeof asked>, affected: Target[], reset = false) {
    setBusy(true)
    setReport(undefined)
    const result = await perform(action, affected, reset)
    setBusy(false)
    setAsked(undefined)
    if (!result) return expire()
    if (result.ok) onSuccess?.()
    setReport(result)
    void refresh()
  }
  return {
    busy,
    act(action: Action, onSuccess?: () => void) {
      if (action.op === "start") void run({ action, onSuccess }, resolve(action, sites))
      else setAsked({ action, onSuccess })
    },
    dialog: asked && (
      <Confirm action={asked.action} sites={sites} busy={busy} onCancel={() => setAsked(undefined)}
        onConfirm={(affected, reset) => void run(asked, affected, reset)} />
    ),
  }
}

// A report takes the focus once. The next page renders it for a moment before
// the previous one has cleared it, and must keep the focus on its heading.
const announced = new WeakSet<Report>()

// The result of the last action. The button that led here may be gone, so the
// result takes the focus. It is news only once, so it does not wait for the
// next visit.
export function ReportNotice({ report, setReport }: { report?: Report; setReport: Dispatch<SetStateAction<Report | undefined>> }) {
  const outcome = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!report || announced.has(report)) return
    announced.add(report)
    outcome.current?.focus()
  }, [report])
  // The action that closes this page may have a result of its own to show next.
  const shown = useRef(report)
  useEffect(() => void (shown.current = report), [report])
  useEffect(() => () => setReport((current) => (current === shown.current ? undefined : current)), [setReport])
  if (!report) return null
  return (
    <div ref={outcome} tabIndex={-1} className="mb-5 overflow-hidden rounded-lg border outline-none">
      <Notice role={report.ok ? "status" : "alert"} tone={report.ok ? "plain" : "warning"} action={
        <Button variant="ghost" size="icon-sm" title={messages.shell.dismiss} aria-label={messages.shell.dismiss}
          onClick={() => {
            setReport(undefined)
            document.getElementById("content")!.focus()
          }}><X /></Button>
      }>
        {report.summary}
        {report.details.length > 0 && (
          <ul className="max-h-52 overflow-auto">{report.details.map((line) => <li key={line}>{line}</li>)}</ul>
        )}
      </Notice>
    </div>
  )
}
