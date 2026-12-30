import { useEffect, useRef, useState } from "react"
import { Play } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { Field, FieldDescription, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import { Commands, scenarioCommand } from "./command"
import { post } from "./create"
import type { Site } from "./inventory"
import { format, messages } from "./messages"
import { duration, type Run } from "./runs"
import { Summary } from "./summary"

const text = messages.scenarios

type Match = { chargers: string[]; problem?: string }
type Preview = {
  name: string
  // at is in milliseconds of scenario time.
  steps: { number: number; at: number; charger: string; action: string }[]
  // matches is by the charger argument of the steps.
  matches: Record<string, Match>
}

// Options are the choices for a run. Empty means that of the site, and the
// first and last step.
export type Options = { site?: string; speed: string; from: string; to: string; failFast: boolean }
export const noOptions: Options = { speed: "", from: "", to: "", failFast: false }

const plain = { autoComplete: "off", spellCheck: false }
const usable = (site: Site) => site.status === "running" || site.status === "stopped"

// Plan shows what an edited scenario would do to the chargers of one site, and
// sends nothing to them before the user starts a run.
export function Plan({ path, source, saved, sites: all, options, setOptions, onStarted, onExpired }: {
  path: string; source: string; saved: boolean; sites: Site[]
  options: Options; setOptions: (options: Options) => void; onStarted: (run: Run) => void; onExpired: () => void
}) {
  const sites = all.filter(usable)
  const running = sites.filter((site) => site.status === "running")
  const { speed, from: first, to: last, failFast } = options
  const set = (change: Partial<Options>) => setOptions({ ...options, ...change })
  const name = options.site ?? (running.length === 1 ? running[0].name : "")
  const site = sites.find((site) => site.name === name)
  const [preview, setPreview] = useState<Preview>()
  const [failure, setFailure] = useState("")
  // planned is the text and the site that the preview is of.
  const [planned, setPlanned] = useState<{ source: string; target: string }>()
  const [starting, setStarting] = useState(false)
  const [refused, setRefused] = useState("")
  const sending = useRef(false)

  // The matches change with the chargers of the site too.
  const known = site ? JSON.stringify(site.chargers.map(({ id, name }) => [id, name])) : ""
  const target = site?.name ?? ""
  useEffect(() => {
    const controller = new AbortController()
    const timer = setTimeout(async () => {
      try {
        const response = await post("/_ui/scenarios/preview", { path, text: source, site: target }, controller.signal)
        if (response.status === 401 || response.status === 403) return onExpired()
        const body = await response.json()
        if (controller.signal.aborted) return
        setPreview(response.ok ? body : undefined)
        setPlanned({ source, target })
        setFailure(response.ok ? "" : response.status === 422 ? text.mistakes : body.message)
      } catch {
        if (!controller.signal.aborted) setFailure(messages.editor.unreachable)
      }
    }, 250)
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [path, source, target, known, onExpired])

  const steps = preview?.steps ?? []
  const bound = (value: string, otherwise: number) => (value.trim() ? Number(value) : otherwise)
  const [from, to] = [bound(first, 1), bound(last, steps.length)]
  const badRange = steps.length > 0 && !(Number.isInteger(from) && Number.isInteger(to) && from >= 1 && to <= steps.length && from <= to)
  const rate = speed.trim() ? Number(speed) : site?.speed || 1
  const badSpeed = !(rate > 0 && Number.isFinite(rate))
  const picked = badRange ? [] : steps.slice(from - 1, to)
  // A part starts at once, without the wait before its first step.
  const base = picked.length && (first.trim() || last.trim()) ? picked[0].at : 0
  const length = picked.length ? picked[picked.length - 1].at - base : 0
  const matched = !!site && planned?.target === target && Object.keys(preview?.matches ?? {}).length > 0
  const unmatched = matched ? picked.filter((step) => !preview!.matches[step.charger]?.chargers.length).length : 0

  // What is started is what the plan shows.
  const blocked = !site ? text.needSite : site.status !== "running" ? format(text.needRunning, { site: site.name })
    : !picked.length || badSpeed || failure || planned?.source !== source || planned.target !== target ? text.needPlan : ""
  async function start() {
    // A state change shows only after a render, too late for a double click.
    if (blocked || sending.current) return
    sending.current = true
    setStarting(true)
    setRefused("")
    try {
      const response = await post("/_ui/runs", {
        path, text: source, site: site!.name, speed: speed.trim() ? rate : 0, from: first.trim() ? from : 0, to: last.trim() ? to : 0, failFast,
      })
      if (response.status === 401 || response.status === 403) return onExpired()
      const body = await response.json()
      if (response.ok) onStarted(body)
      else setRefused(body.message ?? text.mistakes)
    } catch {
      setRefused(messages.editor.unreachable)
    } finally {
      sending.current = false
      setStarting(false)
    }
  }

  return (
    <Card className="min-w-0">
      <CardHeader>
        <CardTitle><h2>{text.plan}</h2></CardTitle>
        <CardDescription>{text.planHint}</CardDescription>
      </CardHeader>
      <CardContent className="flex flex-col gap-4">
        <FieldGroup className="flex-row flex-wrap items-start gap-4">
          <Field className="w-auto basis-full">
            <FieldLabel htmlFor="plan-site">{text.site}</FieldLabel>
            <NativeSelect id="plan-site" value={site?.name ?? ""} onChange={(event) => set({ site: event.target.value })}>
              <NativeSelectOption value="">{sites.length ? text.chooseSite : text.noSites}</NativeSelectOption>
              {sites.map(({ ref, name, status }) => (
                <NativeSelectOption key={ref} value={name}>{status === "running" ? name : format(text.stoppedSite, { site: name })}</NativeSelectOption>
              ))}
            </NativeSelect>
          </Field>
          <Field className="w-auto basis-40 grow" data-invalid={badSpeed}>
            <FieldLabel htmlFor="plan-speed">{text.speed}</FieldLabel>
            <Input id="plan-speed" {...plain} inputMode="decimal" placeholder={String(site?.speed || 1)} value={speed}
              aria-invalid={badSpeed} aria-describedby="plan-speed-hint" onChange={(event) => set({ speed: event.target.value })} />
            <FieldDescription id="plan-speed-hint">{badSpeed ? text.badSpeed : text.speedHint}</FieldDescription>
          </Field>
          {(["from", "to"] as const).map((end) => (
            <Field key={end} className="w-auto basis-24 grow" data-invalid={badRange}>
              <FieldLabel htmlFor={"plan-" + end}>{text[end]}</FieldLabel>
              <Input id={"plan-" + end} {...plain} inputMode="numeric" placeholder={end === "from" ? "1" : String(steps.length || "")} value={options[end]}
                aria-invalid={badRange} aria-describedby="plan-range" onChange={(event) => set({ [end]: event.target.value })} />
            </Field>
          ))}
        </FieldGroup>
        <div id="plan-range" role="status" className="flex flex-col gap-1 text-sm">
          {failure ? <p className="break-words text-destructive">{failure}</p>
            : badRange ? <p className="text-destructive">{format(text.badRange, { steps: steps.length })}</p>
            : picked.length > 0 && !badSpeed && (
              <p>{format(picked.length === 1 ? text.oneStep : text.summary, { count: picked.length, steps: steps.length, time: duration(length), real: duration(length / rate), speed: rate })}</p>
            )}
          {unmatched > 0 && <p className="text-warning">{unmatched === 1 ? text.unmatchedOne : format(text.unmatched, { count: unmatched })}</p>}
        </div>
        {steps.length > 0 && (
          <div className="overflow-x-auto" role="region" aria-label={text.plan} tabIndex={0}>
            <table className="w-full text-left text-sm">
              <thead className="text-muted-foreground">
                <tr className="border-b">
                  {[text.step, text.at, text.runsAfter, text.charger, text.action, ...(matched ? [format(text.matches, { site: site!.name })] : [])]
                    .map((heading) => <th key={heading} scope="col" className="py-2 pr-4 font-medium whitespace-nowrap">{heading}</th>)}
                </tr>
              </thead>
              <tbody>
                {steps.map((step) => {
                  const skipped = !picked.includes(step)
                  const match = preview!.matches[step.charger]
                  return (
                    <tr key={step.number} className={"border-b align-top last:border-b-0" + (skipped ? " text-muted-foreground" : "")}>
                      <td className="py-2 pr-4">{step.number}</td>
                      <td className="py-2 pr-4 whitespace-nowrap">{duration(step.at)}</td>
                      <td className="py-2 pr-4 whitespace-nowrap">{skipped ? text.skipped : badSpeed ? "" : duration((step.at - base) / rate)}</td>
                      <td className="py-2 pr-4 whitespace-nowrap"><code>{step.charger}</code></td>
                      <td className="py-2 pr-4 whitespace-nowrap"><code>{step.action}</code></td>
                      {matched && (
                        <td className="min-w-40 py-2">
                          {match?.problem ? <span className="text-warning">{match.problem}</span>
                            : !match?.chargers.length ? <span className={skipped ? "" : "text-warning"}>{text.none}</span>
                            : match.chargers.length <= 3 ? match.chargers.join(", ")
                            : <details><Summary>{format(text.count, { count: match.chargers.length })}</Summary>{match.chargers.join(", ")}</details>}
                        </td>
                      )}
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
        <Field orientation="horizontal">
          <Checkbox id="plan-fail-fast" checked={failFast} onCheckedChange={(checked) => set({ failFast: checked === true })} />
          <FieldLabel htmlFor="plan-fail-fast">{text.failFast}</FieldLabel>
        </Field>
        <div className="flex flex-wrap items-center gap-3 text-sm">
          <Button type="button" aria-disabled={!!blocked || starting} aria-describedby="plan-blocked" className="aria-disabled:opacity-60" onClick={() => void start()}>
            <Play data-icon="inline-start" />{site ? format(text.runOn, { site: site.name }) : text.run}
          </Button>
          <span id="plan-blocked" className="min-w-0 text-muted-foreground">{blocked || (saved ? "" : text.runsUnsaved)}</span>
        </div>
        {refused && <p role="alert" className="text-sm break-words text-destructive">{refused}</p>}
        {!blocked && <Commands lines={saved ? [scenarioCommand(path, site!.name, options)] : []} note={saved ? undefined : text.saveFirst} />}
      </CardContent>
    </Card>
  )
}
