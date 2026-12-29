import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import { Plus, Trash2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import { CodeChanges, CodeEditor, type Problem } from "./code-editor"
import { ModelSelect, post, useModels, type Model } from "./create"
import { drafts, type Draft } from "./drafts"
import type { Report } from "./lifecycle"
import { format, messages } from "./messages"
import { Modal } from "./modal"
import { reasonText } from "./models"
import { Notice } from "./notice"
import { Rich } from "./rich"
import { addEntry, change, mistakes, number, readSite, type Entry, type Site } from "./site-yaml"
import { terms } from "./terms"

const text = messages.editor
const plain = { autoComplete: "off", spellCheck: false }

// RefModel is a model that the text refers to, with its ID in the library.
type RefModel = { ref: string; id?: string; name: string; protocol: string; connector: string }
type Edit = (path: string[], value: Parameters<typeof change>[2]) => void

function Row({ id, label, hint, control }: { id: string; label: ReactNode; hint?: ReactNode; control: (props: object) => ReactNode }) {
  return (
    <Field>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      {control({ id, "aria-describedby": hint ? id + "-hint" : undefined })}
      {hint && <FieldDescription id={id + "-hint"}>{hint}</FieldDescription>}
    </Field>
  )
}

function SiteFields({ site, edit }: { site: Site; edit: Edit }) {
  const others = [...(site.password ? [text.password] : []), ...site.others]
  return (
    <Card>
      <CardHeader><CardTitle><h2>{text.site}</h2></CardTitle></CardHeader>
      <CardContent>
        <FieldGroup>
          <Row id="name" label={messages.site.name} control={(props) => (
            <Input {...props} {...plain} value={site.name} onChange={(event) => edit(["name"], event.target.value)} />
          )} />
          {site.simple ? (
            <>
              <Row id="url" label={format(messages.preferences.url, { csms: terms.csms })}
                hint={<Rich text={text.variables} values={{ example: <code>{"${CSMS_URL}"}</code> }} />} control={(props) => (
                  <Input {...props} {...plain} inputMode="url" value={site.url} onChange={(event) => edit(["csms", "url"], event.target.value || undefined)} />
                )} />
              <Field orientation="horizontal">
                <Checkbox id="insecure" checked={site.insecure} onCheckedChange={(on) => edit(["csms", "insecureSkipVerify"], on === true || undefined)} />
                <FieldLabel htmlFor="insecure">{text.insecure}</FieldLabel>
              </Field>
            </>
          ) : <p className="text-sm text-muted-foreground">{format(text.noSiteForm, { csms: terms.csms })}</p>}
          <Row id="speed" label={text.speed} hint={text.speedHint} control={(props) => (
            <Input {...props} {...plain} inputMode="decimal" value={site.speed} onChange={(event) => edit(["speed"], event.target.value ? number(event.target.value) : undefined)} />
          )} />
          {others.length > 0 && <p className="text-sm text-muted-foreground">{format(text.others, { settings: others.join(", ") })}</p>}
        </FieldGroup>
      </CardContent>
    </Card>
  )
}

// IDs keeps the list as it is typed, so that a comma can be followed by an ID.
function IDs({ ids, onChange, ...props }: { ids: string[]; onChange: (ids: string[]) => void }) {
  const [typed, setTyped] = useState(ids.join(", "))
  const split = (list: string) => list.split(/[\s,;]+/).filter(Boolean)
  useEffect(() => setTyped((previous) => (split(previous).join() === ids.join() ? previous : ids.join(", "))), [ids.join()])
  return (
    <textarea {...props} spellCheck={false} rows={3} value={typed} onChange={(event) => {
      setTyped(event.target.value)
      onChange(split(event.target.value))
    }} className="w-full rounded-md border border-input bg-transparent px-3 py-2 font-mono text-sm outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50" />
  )
}

function EntryFields({ entry, site, models, refs, checked, edit, onModel, onRemove }: {
  entry: Entry; site: Site; models: Model[]; refs: RefModel[]; checked: boolean; edit: Edit; onModel: (id: string) => void; onRemove?: () => void
}) {
  const at = (name: string) => entry.name + "." + name
  const set: Edit = (path, value) => edit(["chargers", entry.name, ...path], value)
  const ref = refs.find((ref) => ref.ref === entry.model)
  const known = models.find((model) => model.id === ref?.id)
  // A Chargerfile outside the library can stay, but not be chosen again.
  const own = !ref || known ? undefined : { ...ref, id: "own", evses: [], usedBy: [], vendor: "", firmware: "" }
  const optional = (value: string) => value || undefined
  return (
    <Card role="group" aria-label={entry.name}>
      <CardHeader className="flex items-center justify-between">
        <CardTitle><h2>{entry.name}</h2></CardTitle>
        {onRemove && (
          <Button type="button" variant="ghost" size="icon-sm" title={format(text.remove, { group: entry.name })}
            aria-label={format(text.remove, { group: entry.name })} onClick={onRemove}><Trash2 /></Button>
        )}
      </CardHeader>
      <CardContent>
        {entry.simple ? (
          <FieldGroup>
            <Row id={at("model")} label={messages.create.model} hint={ref || !checked ? entry.model : format(text.unknownModel, { file: entry.model })} control={(props) => (
              <ModelSelect {...props} models={own ? [own, ...models] : models} value={known?.id ?? own?.id ?? ""} onChange={(event) => onModel(event.target.value)} />
            )} />
            <Row id={at("kind")} label={messages.site.kind} control={(props) => (
              <NativeSelect {...props} value={entry.ids ? "list" : "template"} onChange={(event) => {
                if (event.target.value === "list") {
                  for (const name of ["id", "count", "start"]) set([name], undefined)
                  set(["ids"], entry.id && !entry.id.includes("{") ? [entry.id] : [])
                } else {
                  set(["ids"], undefined)
                  set(["id"], entry.ids?.[0] ?? "")
                }
              }}>
                <NativeSelectOption value="template">{messages.site.template}</NativeSelectOption>
                <NativeSelectOption value="list">{messages.site.list}</NativeSelectOption>
              </NativeSelect>
            )} />
            {entry.ids ? (
              <Row id={at("ids")} label={messages.site.ids} hint={messages.site.idsHint} control={(props) => (
                <IDs {...props} ids={entry.ids!} onChange={(ids) => set(["ids"], ids)} />
              )} />
            ) : (
              <>
                <Row id={at("id")} label={messages.site.id} hint={<Rich text={messages.site.idHint} values={{ n: <code>{"{n}"}</code>, padded: <code>{"{n:03}"}</code> }} />} control={(props) => (
                  <Input {...props} {...plain} className="font-mono" value={entry.id} onChange={(event) => set(["id"], event.target.value)} />
                )} />
                <div className="flex gap-4">
                  {(["count", "start"] as const).map((name) => (
                    <Row key={name} id={at(name)} label={name === "count" ? messages.site.count : messages.site.from} control={(props) => (
                      <Input {...props} {...plain} inputMode="numeric" placeholder="1" value={entry[name]}
                        onChange={(event) => set([name], event.target.value ? number(event.target.value) : undefined)} />
                    )} />
                  ))}
                </div>
              </>
            )}
            {(site.evs.length > 0 || entry.ev) && (
              <Row id={at("ev")} label={text.ev} control={(props) => (
                <NativeSelect {...props} value={entry.ev} onChange={(event) => set(["ev"], optional(event.target.value))}>
                  <NativeSelectOption value="">{text.noEV}</NativeSelectOption>
                  {[...new Set([...site.evs, entry.ev])].filter(Boolean).map((ev) => <NativeSelectOption key={ev} value={ev}>{ev}</NativeSelectOption>)}
                </NativeSelect>
              )} />
            )}
            <Row id={at("url")} label={format(text.url, { csms: terms.csms })} hint={text.urlHint} control={(props) => (
              <Input {...props} {...plain} inputMode="url" value={entry.url} onChange={(event) => set(["csms", "url"], optional(event.target.value))} />
            )} />
            {entry.others.length > 0 && <p className="text-sm text-muted-foreground">{format(text.others, { settings: entry.others.join(", ") })}</p>}
          </FieldGroup>
        ) : <p className="text-sm text-muted-foreground">{text.shared}</p>}
      </CardContent>
    </Card>
  )
}

// NewCopy saves the text as another model, for sites that are to keep this one.
function NewCopy({ name: suggested, busy, onSave }: { name: string; busy: boolean; onSave: (name: string, invalid: (reason: string) => void) => void }) {
  const [name, setName] = useState(suggested)
  const [error, setError] = useState("")
  return (
    <form noValidate className="flex flex-col gap-3 border-t pt-4" onSubmit={(event) => {
      event.preventDefault()
      onSave(name, setError)
    }}>
      <h3 className="font-medium">{text.copyTitle}</h3>
      <Field data-invalid={!!error}>
        <FieldLabel htmlFor="copy">{text.copyName}</FieldLabel>
        <Input id="copy" {...plain} value={name} aria-invalid={!!error} aria-describedby={(error ? "copy-error " : "") + "copy-hint"} onChange={(event) => {
          setName(event.target.value)
          setError("")
        }} />
        {error && <FieldError id="copy-error">{reasonText(error)}</FieldError>}
        <FieldDescription id="copy-hint">{text.copyHint}</FieldDescription>
      </Field>
      <Button type="submit" variant="outline" className="self-start" aria-disabled={busy}>{text.copy}</Button>
    </form>
  )
}

// Editor changes a site file, or a Chargerfile of the library. Nothing is written before the user has seen the
// changes and confirmed them.
export default function Editor({ path, title, kind = "site", saved = false, below, setReport, onExpired, onClose }: {
  path: string; title: string; kind?: "site" | "model" | "scenario"; saved?: boolean
  // below shows what follows from the edited text.
  below?: (text: string, saved: boolean) => ReactNode
  setReport: (report?: Report) => void; onExpired: () => void; onClose: () => void
}) {
  const model = kind === "model"
  const scenario = kind === "scenario"
  const [draft, setDraft] = useState<Draft | undefined>(() => drafts.get(path))
  const [failure, setFailure] = useState("")
  const [mode, setMode] = useState<"form" | "yaml">(kind === "site" ? "form" : "yaml")
  const [line, setLine] = useState<{ number: number }>()
  const [found, setFound] = useState<Problem[]>([])
  const [refs, setRefs] = useState<RefModel[]>([])
  const [checked, setChecked] = useState<string>()
  const [fileVersion, setFileVersion] = useState("")
  const [kept, setKept] = useState(false)
  const [reviewing, setReviewing] = useState(false)
  const [busy, setBusy] = useState(false)
  const sending = useRef(false)
  const { models, usersOf, problem: modelsProblem } = useModels(onExpired)

  // ask answers with the status and the body, or explains why there is none.
  const ask = useCallback(async (route: string, body: object, signal?: AbortSignal) => {
    const response = await post("/_ui/files/" + route, { path, kind, ...body }, signal)
    if (response.status === 401 || response.status === 403) {
      onExpired()
      throw Error()
    }
    return { status: response.status, body: await response.json() }
  }, [path, kind, onExpired])

  // read takes the file as it is now. With keep, the edited text stays.
  const read = useCallback(async (keep: boolean) => {
    try {
      const { status, body } = await ask("read", {})
      if (status !== 200) return setFailure(body.message)
      setDraft((previous) => ({ base: body.text, version: body.version, text: keep && previous ? previous.text : body.text }))
      setFileVersion(body.version)
      setFailure("")
    } catch {
      setFailure(text.unreachable)
    }
  }, [ask])
  useEffect(() => {
    if (!drafts.has(path)) void read(false)
  }, [path, read])

  const dirty = !!draft && draft.text !== draft.base
  useEffect(() => {
    if (draft && dirty) drafts.set(path, draft)
    else drafts.delete(path)
  }, [path, draft, dirty])

  // The server checks each text as "site up" would, and sees if the file
  // has changed.
  const [visits, setVisits] = useState(0)
  useEffect(() => {
    const visit = () => setVisits((count) => count + 1)
    window.addEventListener("focus", visit)
    return () => window.removeEventListener("focus", visit)
  }, [])
  const current = draft?.text
  useEffect(() => {
    if (current === undefined) return
    const controller = new AbortController()
    const timer = setTimeout(async () => {
      try {
        const { status, body } = await ask("check", { text: current }, controller.signal)
        if (controller.signal.aborted) return
        if (status !== 200) return setFailure(body.message)
        setFailure("")
        setFound(body.problems)
        setRefs(body.models)
        setChecked(current)
        setFileVersion(body.version)
      } catch {
        if (!controller.signal.aborted) setFailure(text.unreachable)
      }
    }, 250)
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [ask, current, visits])
  const changed = !!draft && !!fileVersion && fileVersion !== draft.version
  useEffect(() => {
    if (changed && !dirty) void read(false)
  }, [changed, dirty, read])

  if (!draft) {
    return (
      <div className="page">
        <h1>{format(text.title, { site: title })}</h1>
        {failure && <p role="alert" className="text-sm whitespace-pre-wrap text-destructive">{failure}</p>}
        <Button type="button" variant="outline" className="justify-self-start" onClick={onClose}>{text.back}</Button>
      </div>
    )
  }

  const setText = (next: (text: string) => string) => {
    setKept(false)
    setDraft((previous) => previous && { ...previous, text: next(previous.text) })
  }
  const edit: Edit = (at, value) => setText((previous) => change(previous, at, value))
  async function chooseModel(id: string, use: (text: string, ref: string) => string) {
    if (id === "own") return
    try {
      const { status, body } = await ask("model", { id })
      if (status !== 200) return setFailure(body.message)
      setRefs((previous) => [...previous.filter(({ ref }) => ref !== body.ref), body])
      setText((previous) => use(previous, body.ref))
    } catch {
      setFailure(text.unreachable)
    }
  }
  const users = usersOf(path)
  async function save(name?: string, invalid?: (reason: string) => void) {
    // A state change shows only after a render, too late for a double click.
    if (sending.current) return
    sending.current = true
    setBusy(true)
    try {
      const { status, body } = await ask(name === undefined ? "write" : "copy", { text: draft!.text, version: draft!.version, name })
      if (status === 422 && body.errors) return invalid?.(body.errors.name)
      setReviewing(false)
      if (status === 422) setFound(body.problems)
      else if (body.kind === "fileChanged") setVisits((count) => count + 1)
      else if (status !== 200) setFailure(body.message)
      else if (scenario) {
        // It stays open, since trying it comes next.
        setDraft({ base: body.text, version: body.version, text: body.text })
        setFileVersion(body.version)
        setReport({ ok: true, summary: format(text.scenarioSaved, { scenario: title }), details: [] })
      } else {
        drafts.delete(path)
        if (name !== undefined) setReport({ ok: true, summary: format(messages.models.saved, { model: body.name }), details: [body.path] })
        else if (model) {
          setReport({ ok: true, summary: format(text.updated, { model: title }), details: users?.length ? [format(text.applyTo, { sites: users.join(", ") })] : [] })
        } else setReport({ ok: true, summary: format(text.saved, { site: title }), details: [saved ? text.apply : path] })
        onClose()
      }
    } catch {
      setReviewing(false)
      setFailure(text.unreachable)
    } finally {
      sending.current = false
      setBusy(false)
    }
  }

  const syntax = mistakes(draft.text)
  const problems: Problem[] = syntax.length ? syntax : found
  const errors = problems.filter((problem) => !problem.warning)
  const warnings = problems.filter((problem) => problem.warning)
  const site = kind === "site" ? readSite(draft.text) : undefined
  const list = (title: string, items: Problem[], look: string) => items.length > 0 && (
    <div className={"text-sm " + look}>
      <p className="font-medium">{title}</p>
      <ul>
        {items.map((problem, i) => (
          <li key={i} className="flex items-baseline gap-2">
            <button type="button" className="shrink-0 cursor-pointer underline underline-offset-2" onClick={() => {
              setMode("yaml")
              setLine({ number: problem.line })
            }}>{format(text.line, { line: problem.line })}</button>
            <span className="min-w-0 break-words">{problem.message}</span>
          </li>
        ))}
      </ul>
    </div>
  )
  const mark = /•••[0-9a-f]{8}/.exec(draft.text)?.[0]

  return (
    <div className="page">
      <h1>{format(text.title, { site: title })}</h1>
      <p className="text-sm break-all text-muted-foreground"><code>{path}</code></p>
      {changed && dirty && (
        <div className="overflow-hidden rounded-lg border">
          <Notice role="alert" action={(
            <div className="flex flex-wrap gap-2">
              <Button type="button" variant="outline" size="sm" onClick={() => void read(true).then(() => setKept(true))}>{text.keep}</Button>
              <Button type="button" variant="outline" size="sm" onClick={() => void read(false)}>{text.useFile}</Button>
            </div>
          )}>{text.changed}</Notice>
        </div>
      )}
      {kept && <p role="status" className="text-sm">{text.kept}</p>}
      {failure && <p role="alert" className="text-sm whitespace-pre-wrap text-destructive">{failure}</p>}
      {kind === "site" && <div role="group" aria-label={text.view} className="flex w-fit gap-0.5 rounded-lg border bg-muted p-0.5">
        {(["form", "yaml"] as const).map((name) => (
          <Button key={name} type="button" variant="ghost" size="sm" aria-pressed={mode === name} onClick={() => setMode(name)}
            className="h-7 text-muted-foreground aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-sm">{text[name]}</Button>
        ))}
      </div>}
      <div aria-live="polite" className="contents">
        {list(text.problems, errors, "text-destructive")}
        {list(text.warnings, warnings, "text-warning")}
      </div>
      {mark && <p className="text-sm text-muted-foreground"><Rich text={text.hidden} values={{ mark: <code>{mark}</code> }} /></p>}
      {mode === "yaml" ? (
        <div className="flex flex-col gap-2">
          <CodeEditor label={text.labels[kind]} describedBy="yaml-hint" text={draft.text} problems={problems} line={line} onChange={(next) => setText(() => next)} />
          <small id="yaml-hint" className="text-muted-foreground">{text.yamlHint}</small>
        </div>
      ) : site ? (
        <>
          <SiteFields site={site} edit={edit} />
          {modelsProblem}
          {site.entries.map((entry) => (
            <EntryFields key={entry.name} entry={entry} site={site} models={models} refs={refs} checked={checked === draft.text} edit={edit}
              onModel={(id) => void chooseModel(id, (previous, ref) => change(previous, ["chargers", entry.name, "model"], ref))}
              onRemove={site.entries.length > 1 ? () => {
                edit(["chargers", entry.name], undefined)
                document.getElementById("add-entry")?.focus()
              } : undefined} />
          ))}
          <Button type="button" id="add-entry" variant="outline" size="sm" className="justify-self-start" onClick={() => {
            const last = site.entries.at(-1)?.model ?? ""
            setText((previous) => addEntry(previous, last).text)
          }}><Plus data-icon="inline-start" />{text.add}</Button>
        </>
      ) : <p className="text-sm text-muted-foreground">{text.noForm}</p>}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" aria-disabled={!dirty || changed || errors.length > 0} className="aria-disabled:opacity-60"
          onClick={() => dirty && !changed && !errors.length && setReviewing(true)}>{text.review}</Button>
        <Button type="button" variant="outline" onClick={onClose}>{text.back}</Button>
        {dirty && <Button type="button" variant="ghost" onClick={() => setText(() => draft.base)}>{text.discard}</Button>}
        <span role="status" className="text-sm text-muted-foreground">{dirty ? text.dirty : text.clean}</span>
      </div>
      {below?.(draft.text, !dirty)}
      {reviewing && (
        <Modal label={text.reviewTitle} className="confirm wide" onClose={() => setReviewing(false)}>
          <div className="flex flex-col gap-4 p-5 text-sm">
            <h2 className="text-lg font-semibold tracking-tight">{text.reviewTitle}</h2>
            <p className="break-all"><code>{path}</code></p>
            <CodeChanges label={text.reviewTitle} before={draft.base} after={draft.text} />
            {list(text.warnings, warnings, "text-warning")}
            <p>{scenario ? text.scenarioHint : text.reviewHint}</p>
            {model && (
              <p className="font-medium">
                {!users ? text.unknownUsers : users.length ? format(text.users, { sites: users.join(", ") }) : text.noUsers}
              </p>
            )}
            <div className="flex gap-2">
              <Button type="button" aria-disabled={busy} onClick={() => void save()}>{model ? text.update : text.save}</Button>
              <Button type="button" variant="ghost" autoFocus onClick={() => setReviewing(false)}>{messages.create.cancel}</Button>
            </div>
            {model && <NewCopy name={title + " copy"} busy={busy} onSave={(name, invalid) => void save(name, invalid)} />}
          </div>
        </Modal>
      )}
    </div>
  )
}
