import { lazy, Suspense, useCallback, useEffect, useRef, useState, type FormEvent } from "react"
import { FolderOpen } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Field, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { FileBrowser, FileRow } from "./browser"
import { post } from "./create"
import { drafts } from "./drafts"
import type { Site } from "./inventory"
import type { Report } from "./lifecycle"
import { format, messages } from "./messages"
import { duration, Runs, RunView } from "./runs"
import { noOptions, Plan } from "./scenario-plan"
import { managementRequest } from "./session"

const text = messages.scenarios
const Editor = lazy(() => import("./editor"))

type Scenario = { path: string; name: string; steps: number; length: number; workspace: boolean; problem?: string }

export function ScenariosPage({ sites, setReport, onExpired }: {
  sites: Site[]; setReport: (report?: Report) => void; onExpired: () => void
}) {
  const [scenarios, setScenarios] = useState<Scenario[]>()
  const [failed, setFailed] = useState("")
  const [values, setValues] = useState({ name: "", path: "" })
  const [errors, setErrors] = useState({ name: "", path: "" })
  const [browsing, setBrowsing] = useState(false)
  const [busy, setBusy] = useState(false)
  const sending = useRef(false)
  const [editing, setEditing] = useState<Scenario>()
  const [options, setOptions] = useState(noOptions)
  const [watching, setWatching] = useState<{ site: string; id: string }>()

  const read = useCallback(async () => {
    try {
      const response = await managementRequest("/_ui/scenarios")
      if (response.status === 401 || response.status === 403) return onExpired()
      const body = await response.json()
      if (!response.ok) return setFailed(body.message)
      setScenarios(body.scenarios)
      setFailed("")
    } catch {
      setFailed(messages.files.unreachable)
    }
  }, [onExpired])
  useEffect(() => void read(), [read])

  // run sends one request and answers with its result, or explains why there
  // is none.
  async function run<T>(route: string, body: object, explain: (message: string) => void) {
    // A state change shows only after a render, too late for a double click.
    if (sending.current) return
    sending.current = true
    setBusy(true)
    try {
      const response = await post("/_ui/" + route, body)
      if (response.status === 401 || response.status === 403) return onExpired()
      const answer = await response.json()
      if (!response.ok) return explain(answer.message)
      return answer as T
    } catch {
      explain(messages.files.unreachable)
    } finally {
      sending.current = false
      setBusy(false)
    }
  }
  const refuse = (message: string) => setReport({ ok: false, summary: messages.files.failed, details: [message] })
  function edit(scenario: Scenario) {
    setReport(undefined)
    setOptions(noOptions)
    setEditing(scenario)
  }

  // Both forms lead to the editor.
  async function submit(field: "name" | "path", value: string) {
    const explain = (message: string) => setErrors((previous) => ({ ...previous, [field]: message }))
    if (!value.trim()) return explain(messages.create.errors.required)
    const scenario = await run<Scenario>(field === "name" ? "scenarios" : "scenarios/open", { [field]: value }, explain)
    if (!scenario) return
    setValues((previous) => ({ ...previous, [field]: "" }))
    edit(scenario)
  }
  async function copy({ path, name }: Scenario) {
    const copied = await run<Scenario>("scenarios/import", { path }, refuse)
    if (!copied) return
    setReport({ ok: true, summary: format(messages.files.imported, { site: name }), details: [copied.path] })
    await read()
  }

  function watch({ site, id }: { site: string; id: string }) {
    setReport(undefined)
    setWatching({ site, id })
    window.scrollTo(0, 0)
  }

  // Closing a run leads back to where it was opened.
  if (watching) return <RunView key={watching.id} {...watching} onExpired={onExpired} onClose={() => setWatching(undefined)} />
  if (editing) {
    return (
      <Suspense>
        <Editor kind="scenario" path={editing.path} title={editing.name} setReport={setReport} onExpired={onExpired}
          below={(source, saved) => <Plan path={editing.path} source={source} saved={saved} sites={sites} options={options} setOptions={setOptions} onStarted={watch} onExpired={onExpired} />}
          onClose={() => {
            setEditing(undefined)
            void read().then(() => document.getElementById("scenario-" + editing.path)?.focus())
          }} />
      </Suspense>
    )
  }
  const form = (field: "name" | "path", label: string, hint: string, action: string) => (
    <form noValidate onSubmit={(event: FormEvent) => {
      event.preventDefault()
      void submit(field, values[field])
    }}>
      <Field data-invalid={!!errors[field]}>
        <FieldLabel htmlFor={"scenario-" + field}>{label}</FieldLabel>
        <div className="flex flex-wrap gap-2">
          <Input id={"scenario-" + field} autoComplete="off" spellCheck={false} className={"min-w-0 flex-1 basis-64" + (field === "path" ? " font-mono" : "")} value={values[field]}
            aria-invalid={!!errors[field]} aria-describedby={(errors[field] ? `scenario-${field}-error ` : "") + `scenario-${field}-hint`}
            onChange={(event) => {
              setValues((previous) => ({ ...previous, [field]: event.target.value }))
              setErrors((previous) => ({ ...previous, [field]: "" }))
            }} />
          {field === "path" && <Button type="button" variant="outline" onClick={() => setBrowsing(true)}>{messages.files.browseAction}</Button>}
          <Button type="submit" aria-disabled={busy}>{action}</Button>
        </div>
        {errors[field] && <FieldError id={`scenario-${field}-error`} className="whitespace-pre-wrap">{errors[field]}</FieldError>}
        <FieldDescription id={`scenario-${field}-hint`}>{hint}</FieldDescription>
      </Field>
    </form>
  )
  return (
    <div className="page">
      <h1>{messages.pages.scenarios}</h1>
      <p className="text-sm text-muted-foreground">{text.intro}</p>
      {failed && (
        <div role="alert" className="flex items-center gap-3 text-sm text-destructive">
          <span className="min-w-0 break-words">{failed}</span>
          <Button type="button" variant="outline" size="sm" onClick={() => void read()}>{messages.shell.retry}</Button>
        </div>
      )}
      <Runs onOpen={watch} onExpired={onExpired} />
      {scenarios && (
        <>
          <Card>
            <CardHeader><CardTitle><h2>{text.yours}</h2></CardTitle></CardHeader>
            <CardContent>
              {!scenarios.length && <p className="text-sm text-muted-foreground">{text.empty}</p>}
              <ul>
                {scenarios.map((scenario) => (
                  <FileRow key={scenario.path} title={scenario.name} path={scenario.path}
                    tags={[scenario.workspace ? "" : messages.files.outside, drafts.has(scenario.path) ? messages.editor.dirty : ""].filter(Boolean)}
                    note={(
                      <div id={"scenario-" + scenario.path} tabIndex={-1} className="text-xs break-words text-muted-foreground outline-none">
                        {scenario.problem
                          ? <p className="whitespace-pre-wrap text-warning">{scenario.problem}</p>
                          : format(scenario.steps === 1 ? text.lengthOne : text.length, { steps: scenario.steps, time: duration(scenario.length) })}
                      </div>
                    )}>
                    <Button type="button" size="sm" aria-label={format(messages.files.editOf, { site: scenario.name })} onClick={() => edit(scenario)}>{text.edit}</Button>
                    {!scenario.workspace && (
                      <Button type="button" variant="outline" size="sm" aria-disabled={busy} onClick={() => void copy(scenario)}>{messages.files.import}</Button>
                    )}
                    <Button type="button" variant="outline" size="sm" aria-disabled={busy} aria-label={format(messages.files.openFolderOf, { site: scenario.name })}
                      onClick={() => void run("files/reveal", { path: scenario.path }, refuse)}><FolderOpen data-icon="inline-start" />{messages.files.openFolder}</Button>
                  </FileRow>
                ))}
              </ul>
            </CardContent>
          </Card>
          <Card>
            <CardHeader><CardTitle><h2>{text.create}</h2></CardTitle></CardHeader>
            <CardContent>{form("name", text.name, text.nameHint, text.createAction)}</CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle><h2>{text.other}</h2></CardTitle>
              <CardDescription>{text.otherHint}</CardDescription>
            </CardHeader>
            <CardContent>{form("path", messages.files.path, text.pathHint, messages.files.open)}</CardContent>
          </Card>
        </>
      )}
      {browsing && (
        <FileBrowser pick="scenario" onClose={() => setBrowsing(false)} onExpired={onExpired} onChoose={(chosen) => {
          setBrowsing(false)
          setValues((previous) => ({ ...previous, path: chosen }))
          void submit("path", chosen)
        }} />
      )}
    </div>
  )
}
