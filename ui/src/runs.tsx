import { useCallback, useEffect, useState } from "react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { FileRow } from "./browser"
import { Commands, runCommands } from "./command"
import { post } from "./create"
import { format, messages } from "./messages"
import { Notice } from "./notice"
import { managementRequest, managementStream } from "./session"
import { Summary } from "./summary"
import { terms } from "./terms"

const text = messages.runs
const interval = 2000

export type Run = {
  id: string; site: string; scenario: string; status: keyof typeof text.statuses; speed: number; failFast: boolean
  steps: number; done: number; actions: number; failed: number
  // length is in nanoseconds of scenario time.
  length: number; startedAt: string; endedAt?: string
}
type Result = { chargePointId: string; evse?: number; connector?: number; ok: boolean; message: string }
type Step = { number: number; at: number; charger: string; text: string; results: Result[] }

// duration writes milliseconds as in 1h 30m or 2.5s.
export function duration(ms: number) {
  const seconds = Math.round(ms) / 1000
  const [hours, minutes, rest] = [Math.floor(seconds / 3600), Math.floor(seconds / 60) % 60, +(seconds % 60).toFixed(3)]
  return [hours && hours + "h", minutes && minutes + "m", rest && rest + "s"].filter(Boolean).join(" ") || "0s"
}

const time = (value: string) => new Date(value).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "medium" })
const progress = (run: Run) => format(text.progress, { done: run.done, steps: run.steps }) +
  (run.failed ? " " + format(run.failed === 1 ? text.failedOne : text.failed, { count: run.failed }) : "")
const tone = (run: Run) => (run.status === "running" ? "text-primary" : run.status === "finished" && !run.failed ? "" : "text-warning")

// Runs lists the scenario runs of every running site, whichever interface
// started them.
export function Runs({ onOpen, onExpired }: { onOpen: (run: Run) => void; onExpired: () => void }) {
  const [runs, setRuns] = useState<Run[]>()
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    async function read() {
      if (!document.hidden) {
        try {
          const response = await managementRequest("/_ui/runs", { signal: controller.signal })
          if (response.status === 401 || response.status === 403) return onExpired()
          if (!response.ok) throw Error()
          setRuns((await response.json()).runs)
          setFailed(false)
        } catch {
          if (controller.signal.aborted) return
          setFailed(true)
        }
      }
      if (!controller.signal.aborted) timer = setTimeout(read, interval)
    }
    void read()
    return () => {
      controller.abort()
      clearTimeout(timer)
    }
  }, [onExpired])
  return (
    <Card>
      <CardHeader>
        <CardTitle><h2>{text.title}</h2></CardTitle>
        <CardDescription>{text.hint}</CardDescription>
      </CardHeader>
      <CardContent>
        {failed && <p role="alert" className="text-sm text-destructive">{text.unread}</p>}
        {runs?.length === 0 && <p className="text-sm text-muted-foreground">{text.empty}</p>}
        <ul>
          {runs?.map((run) => (
            <FileRow key={run.site + "/" + run.id} title={format(text.on, { scenario: run.scenario, site: run.site })} note={(
              <p className="text-xs text-muted-foreground">
                <span className={tone(run)}>{text.statuses[run.status]}</span> · {progress(run)} · {time(run.startedAt)} · <code>{run.id}</code>
              </p>
            )}>
              <Button type="button" variant={run.status === "running" ? "default" : "outline"} size="sm" aria-label={format(text.openOf, { run: run.id })}
                onClick={() => onOpen(run)}>{run.status === "running" ? text.follow : text.results}</Button>
            </FileRow>
          ))}
        </ul>
      </CardContent>
    </Card>
  )
}

function Results({ step }: { step: Step }) {
  const failed = step.results.filter((result) => !result.ok)
  const place = ({ chargePointId, evse, connector }: Result) =>
    [chargePointId, evse ? format(text.evse, { evse: terms.evse, number: evse }) : "", connector ? format(text.connector, { connector }) : ""].filter(Boolean).join(" ")
  const list = (results: Result[]) => (
    <ul className="flex flex-col gap-1">
      {results.map((result, i) => (
        <li key={i} className={"break-words" + (result.ok ? "" : " text-warning")}>
          {result.chargePointId && <><span className="font-medium">{place(result)}</span>: </>}{result.ok ? "" : text.failedMark + " "}{result.message}
        </li>
      ))}
    </ul>
  )
  if (step.results.length <= 5) return list(step.results)
  // Failures are what the user looks for among many results.
  return (
    <>
      {failed.length > 0 && list(failed.slice(0, 5))}
      <details>
        <Summary>{format(text.all, { count: step.results.length, failed: failed.length })}</Summary>
        {list(step.results)}
      </details>
    </>
  )
}

// RunView follows one run from its first step. The site carries the run out,
// so closing this view, the tab or the Web UI does not affect it.
export function RunView({ site, id, onClose, onExpired }: { site: string; id: string; onClose: () => void; onExpired: () => void }) {
  const [run, setRun] = useState<Run>()
  const [steps, setSteps] = useState<Step[]>([])
  const [lost, setLost] = useState(false)
  const [failure, setFailure] = useState("")
  const [cancelling, setCancelling] = useState(false)
  const route = `/_ui/runs/${encodeURIComponent(site)}/${encodeURIComponent(id)}`
  useEffect(() => {
    let controller = new AbortController()
    let ended = false
    async function follow() {
      controller.abort()
      controller = new AbortController()
      const { signal } = controller
      while (!ended && !signal.aborted) {
        // The stream tells everything from the start again.
        let seen: Step[] = []
        try {
          await managementStream(route, (event, data) => {
            if (signal.aborted) return
            setLost(false)
            if (event === "step") seen = [...seen, data as Step]
            else {
              setRun(data as Run)
              ended = (data as Run).status !== "running"
            }
            setSteps(seen)
          }, signal)
        } catch (error) {
          if (signal.aborted) return
          if (error instanceof Error && error.message === "unauthorized") return onExpired()
        }
        if (ended || signal.aborted) return
        setLost(true)
        await new Promise((resolve) => setTimeout(resolve, interval))
      }
    }
    // A browser allows a server few connections, so a hidden tab gives its own
    // back. The stream starts from the beginning again.
    const visible = () => {
      if (document.hidden) controller.abort()
      else if (!ended) void follow()
    }
    if (!document.hidden) void follow()
    document.addEventListener("visibilitychange", visible)
    return () => {
      controller.abort()
      document.removeEventListener("visibilitychange", visible)
    }
  }, [route, onExpired])

  const cancel = useCallback(async () => {
    setCancelling(true)
    setFailure("")
    try {
      const response = await post(route + "/cancel", {})
      if (response.status === 401 || response.status === 403) return onExpired()
      if (!response.ok) setFailure((await response.json()).message)
    } catch {
      setFailure(messages.files.unreachable)
    } finally {
      setCancelling(false)
    }
  }, [route, onExpired])

  const active = run?.status === "running"
  const done = steps.length
  const actions = steps.reduce((sum, step) => sum + step.results.length, 0)
  const failed = steps.reduce((sum, step) => sum + step.results.filter((result) => !result.ok).length, 0)
  const shown = run && { ...run, done, actions, failed }
  return (
    <div className="page">
      <h1>{run ? format(text.on, { scenario: run.scenario, site }) : text.run}</h1>
      {lost && <div className="overflow-hidden rounded-lg border"><Notice role="alert">{text.lost}</Notice></div>}
      {failure && <p role="alert" className="text-sm break-words text-destructive">{failure}</p>}
      {shown && (
        <Card className="min-w-0">
          <CardHeader>
            <CardTitle><h2 role="status" className={tone(shown)}>{format(text.endings[shown.status], { site })}</h2></CardTitle>
            <CardDescription>{progress(shown)}</CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4 text-sm">
            <p className="text-muted-foreground">
              {format(text.pace, { time: duration(shown.length / 1e6), real: duration(shown.length / 1e6 / shown.speed), speed: shown.speed })}
              {shown.failFast ? " " + text.failFastOn : ""} {format(text.started, { time: time(shown.startedAt) })}
              {shown.endedAt ? " " + format(text.ended, { time: time(shown.endedAt) }) : ""}
            </p>
            <div className="flex flex-wrap items-center gap-2">
              {active && <Button type="button" aria-disabled={cancelling || lost} className="aria-disabled:opacity-60" onClick={() => !cancelling && !lost && void cancel()}>{cancelling ? text.cancelling : text.cancel}</Button>}
              <Button type="button" variant="outline" onClick={onClose}>{messages.editor.back}</Button>
            </div>
            {active && <p className="text-muted-foreground">{text.cancelHint}</p>}
            <Commands lines={runCommands(id, active)} />
          </CardContent>
        </Card>
      )}
      {!shown && <Button type="button" variant="outline" className="justify-self-start" onClick={onClose}>{messages.editor.back}</Button>}
      {shown && (
        <Card className="min-w-0">
          <CardHeader><CardTitle><h2>{text.steps}</h2></CardTitle></CardHeader>
          <CardContent>
            {!steps.length && <p className="text-sm text-muted-foreground">{active ? text.waiting : text.noSteps}</p>}
            <ol aria-label={text.steps} className="flex flex-col text-sm">
              {steps.map((step) => (
                <li key={step.number} className="flex flex-col gap-1 border-t py-3 first:border-t-0 first:pt-0 last:pb-0">
                  <p className="font-medium">{format(text.step, { number: step.number, time: duration(step.at / 1e6) })} <code>{step.text}</code> {format(text.stepOn, { charger: step.charger })}</p>
                  <Results step={step} />
                </li>
              ))}
            </ol>
          </CardContent>
        </Card>
      )}
    </div>
  )
}
