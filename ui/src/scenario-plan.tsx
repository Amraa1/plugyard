import { useEffect, useState } from "react"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Field, FieldDescription, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import { post } from "./create"
import type { Site } from "./inventory"
import { format, messages } from "./messages"

const text = messages.scenarios

type Match = { chargers: string[]; problem?: string }
type Preview = {
  name: string
  // at is in milliseconds of scenario time.
  steps: { number: number; at: number; charger: string; action: string }[]
  // matches is by the charger argument of the steps.
  matches: Record<string, Match>
}

// duration writes milliseconds as in 1h 30m or 2.5s.
export function duration(ms: number) {
  const seconds = Math.round(ms) / 1000
  const [hours, minutes, rest] = [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, +(seconds % 60).toFixed(3)]
  return [hours && hours + "h", minutes && minutes + "m", rest && rest + "s"].filter(Boolean).join(" ") || "0s"
}

const plain = { autoComplete: "off", spellCheck: false }
const usable = (site: Site) => site.status === "running" || site.status === "stopped"

// Plan shows what an edited scenario would do to the chargers of one site. It
// sends nothing to them.
export function Plan({ path, source, sites: all, onExpired }: { path: string; source: string; sites: Site[]; onExpired: () => void }) {
  const sites = all.filter(usable)
  const running = sites.filter((site) => site.status === "running")
  const [chosen, setChosen] = useState<string>()
  const name = chosen ?? (running.length === 1 ? running[0].name : "")
  const site = sites.find((site) => site.name === name)
  const [speed, setSpeed] = useState("")
  const [range, setRange] = useState({ from: "", to: "" })
  const [preview, setPreview] = useState<Preview>()
  const [failure, setFailure] = useState("")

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
  const [from, to] = [bound(range.from, 1), bound(range.to, steps.length)]
  const badRange = steps.length > 0 && !(Number.isInteger(from) && Number.isInteger(to) && from >= 1 && to <= steps.length && from <= to)
  const rate = speed.trim() ? Number(speed) : site?.speed || 1
  const badSpeed = !(rate > 0 && Number.isFinite(rate))
  const picked = badRange ? [] : steps.slice(from - 1, to)
  // A part starts at once, without the wait before its first step.
  const base = picked.length && (range.from.trim() || range.to.trim()) ? picked[0].at : 0
  const length = picked.length ? picked[picked.length - 1].at - base : 0
  const matched = !!site && Object.keys(preview?.matches ?? {}).length > 0
  const unmatched = matched ? picked.filter((step) => !preview!.matches[step.charger]?.chargers.length).length : 0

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
            <NativeSelect id="plan-site" value={site?.name ?? ""} onChange={(event) => setChosen(event.target.value)}>
              <NativeSelectOption value="">{sites.length ? text.chooseSite : text.noSites}</NativeSelectOption>
              {sites.map(({ ref, name, status }) => (
                <NativeSelectOption key={ref} value={name}>{status === "running" ? name : format(text.stoppedSite, { site: name })}</NativeSelectOption>
              ))}
            </NativeSelect>
          </Field>
          <Field className="w-auto basis-40 grow" data-invalid={badSpeed}>
            <FieldLabel htmlFor="plan-speed">{text.speed}</FieldLabel>
            <Input id="plan-speed" {...plain} inputMode="decimal" placeholder={String(site?.speed || 1)} value={speed}
              aria-invalid={badSpeed} aria-describedby="plan-speed-hint" onChange={(event) => setSpeed(event.target.value)} />
            <FieldDescription id="plan-speed-hint">{badSpeed ? text.badSpeed : text.speedHint}</FieldDescription>
          </Field>
          {(["from", "to"] as const).map((end) => (
            <Field key={end} className="w-auto basis-24 grow" data-invalid={badRange}>
              <FieldLabel htmlFor={"plan-" + end}>{text[end]}</FieldLabel>
              <Input id={"plan-" + end} {...plain} inputMode="numeric" placeholder={end === "from" ? "1" : String(steps.length || "")} value={range[end]}
                aria-invalid={badRange} aria-describedby="plan-range" onChange={(event) => setRange((previous) => ({ ...previous, [end]: event.target.value }))} />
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
                            : <details><summary className="cursor-pointer">{format(text.count, { count: match.chargers.length })}</summary>{match.chargers.join(", ")}</details>}
                        </td>
                      )}
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </CardContent>
    </Card>
  )
}
