import { useCallback, useEffect, useRef, useState } from "react"
import { Zap } from "lucide-react"
import { Button } from "@/components/ui/button"
import { applyCommands, Commands } from "./command"
import { post } from "./create"
import { drafts } from "./drafts"
import type { Site } from "./inventory"
import { count, type Report } from "./lifecycle"
import { format, messages } from "./messages"
import { Modal } from "./modal"
import { terms } from "./terms"

const text = messages.apply

type Review = {
  site: string; saved: boolean; running: boolean; from?: string; renamed: string[]
  added: string[]; removed: string[]; reset: string[]; changed: { id: string; settings: string[] }[]
  settings: string[]; starts: number; token: string
}
type Applied = { site: string; result: "started" | "saved" | "all_declared_stopped" | "outdated"; startError?: string }

// name says what a saved setting is called in the interface.
function name(setting: string) {
  return format(text.settings[setting as keyof typeof text.settings] ?? setting, { csms: terms.csms })
}

// Chargers with the same changes share a line, since a file describes them in
// groups.
function lines(review: Review) {
  const groups = new Map<string, string[]>()
  const add = (label: string, id: string) => groups.set(label, [...(groups.get(label) ?? []), id])
  for (const id of review.added) add(text.added, id)
  for (const id of review.removed) add(text.removed, id)
  for (const { id, settings } of review.changed) {
    add(format(review.reset.includes(id) ? text.reset : text.changed, { settings: settings.map(name).join(", ") }), id)
  }
  return [...groups]
}

// Apply shows what a site file would change, and brings the site up from the
// file once the user agrees. The sites are the live ones, so a transaction
// that starts while the dialog is open appears in it.
export function Apply({ path, sites, onDone, onExpired, onClose }: {
  path: string; sites: Site[]; onDone: (report: Report) => void; onExpired: () => void; onClose: () => void
}) {
  const [review, setReview] = useState<Review>()
  const [failure, setFailure] = useState("")
  const [outdated, setOutdated] = useState(false)
  const [busy, setBusy] = useState(false)
  const sending = useRef(false)

  const ask = useCallback(async <T,>(route: string, body: object) => {
    try {
      const response = await post("/_ui/files/" + route, { path, ...body })
      if (response.status === 401 || response.status === 403) return void onExpired()
      const answer = await response.json()
      if (response.ok) return answer as T
      setFailure(answer.message ?? messages.files.nameTaken)
    } catch {
      setFailure(route === "apply" ? text.unconfirmed : messages.files.unreachable)
    }
  }, [path, onExpired])
  const read = useCallback(() => ask<Review>("review", {}).then((answer) => answer && setReview(answer)), [ask])
  useEffect(() => void read(), [read])

  async function apply() {
    // A state change shows only after a render, too late for a double click.
    if (sending.current || !review) return
    sending.current = true
    setBusy(true)
    const applied = await ask<Applied>("apply", { token: review.token })
    if (applied?.result === "outdated") {
      setOutdated(true)
      await read()
    } else if (applied) {
      onDone(applied.startError
        ? { ok: false, summary: format(text.notStarted, applied), details: [applied.startError] }
        : { ok: true, summary: format(applied.result === "started" ? text.started : text.allStopped, applied), details: [] })
    }
    sending.current = false
    setBusy(false)
  }

  const live = review?.running ? sites.find((site) => site.name === review.site) : undefined
  const charging = (live?.chargers ?? []).flatMap((c) => (c.connectors ?? []).filter((k) => k.transaction).map((k) => ({ id: c.id, evse: k.evse, key: c.id + "-" + k.evse + "-" + k.connector })))
  const groups = review ? lines(review) : []
  const loses = !!review && review.removed.length + review.reset.length > 0
  const title = review ? format(text.title, review) : text.reading

  return (
    <Modal label={title} className="confirm" onClose={() => !busy && onClose()}>
      <div className="flex flex-col gap-4 p-5 text-sm" aria-busy={busy}>
        <div>
          <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
          <p className="break-all text-muted-foreground"><code>{path}</code></p>
        </div>
        {failure && <p role="alert" className="whitespace-pre-wrap text-destructive">{failure}</p>}
        {outdated && !failure && <p role="status" className="font-medium text-warning">{text.outdated}</p>}
        {review && !failure && (
          <>
            {drafts.has(path) && <p className="text-warning">{text.draft}</p>}
            {review.from && <p className="break-words text-warning">{format(text.from, { file: review.from })}</p>}
            {review.renamed.length > 0 && <p className="text-warning">{format(text.renamed, { site: review.site, others: review.renamed.join(", ") })}</p>}
            {groups.length + review.settings.length > 0 ? (
              <div role="group" className="max-h-52 overflow-auto rounded-md border" aria-label={text.changes} tabIndex={0}>
                <ul>
                  {review.settings.length > 0 && (
                    <li className="border-b px-3 py-2 last:border-b-0">{format(text.site, { settings: review.settings.map(name).join(", ") })}</li>
                  )}
                  {groups.map(([label, ids]) => (
                    <li key={label} className="border-b px-3 py-2 last:border-b-0">
                      {label}
                      <span className="block font-mono text-xs break-words text-muted-foreground">{ids.join(", ")}</span>
                    </li>
                  ))}
                </ul>
              </div>
            ) : <p>{text.same}</p>}
            <p className="text-muted-foreground">{text.passwords}</p>
            {review.running && (
              <div role="group" aria-label={text.transactions}>
                <p role="status" className={charging.length ? "font-medium text-warning" : ""}>
                  {charging.length === 0 ? messages.lifecycle.noTransactions
                    : format(charging.length === 1 ? messages.lifecycle.transaction : messages.lifecycle.transactions, { count: charging.length })}
                </p>
                <ul className="max-h-32 overflow-auto">
                  {charging.map(({ id, evse, key }) => (
                    <li key={key} className="flex items-center gap-1 text-warning">
                      <Zap size={14} /><strong className="font-mono">{id}</strong>
                      {format(messages.lifecycle.transactionOn, { evse: terms.evse, number: evse })}
                    </li>
                  ))}
                </ul>
              </div>
            )}
            <p>
              {review.running ? text.stops + " " : ""}
              {review.starts ? format(text.starts, { chargers: count(review.starts) }) : text.startsNone}
            </p>
            <Commands lines={applyCommands(review.site, path, review.running, loses)} />
          </>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button type="button" variant="outline" autoFocus disabled={busy} onClick={onClose}>{failure ? messages.editor.back : messages.create.cancel}</Button>
          {review && !failure && (
            <Button type="button" variant={loses ? "destructive" : "default"} disabled={busy} onClick={() => void apply()}>
              {busy ? messages.lifecycle.working : review.running ? text.stopAndApply : review.starts ? text.applyAndStart : text.apply}
            </Button>
          )}
        </div>
      </div>
    </Modal>
  )
}
