import { lazy, Suspense, useCallback, useEffect, useRef, useState, type FormEvent, type ReactNode } from "react"
import { FolderOpen, Plus, Trash2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel, FieldSet } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import { FileBrowser, FileRow } from "./browser"
import { errorText, post, type Model } from "./create"
import { drafts } from "./drafts"
import type { Report } from "./lifecycle"
import { format, messages } from "./messages"
import { Modal } from "./modal"
import { managementRequest } from "./session"
import { power, protocolName, terms } from "./terms"

const text = messages.models
const Editor = lazy(() => import("./editor"))

const supplies = {
  ac1: { phases: "1", voltage: "230" }, ac3: { phases: "3", voltage: "230" },
  dc400: { phases: "1", voltage: "400" }, dc800: { phases: "1", voltage: "800" },
}
type Supply = keyof typeof supplies
type EVSE = { key: number; power: string; connectors: string }
type Errors = Record<string, string>
// send answers with the result, or shows why there is none.
type Send = <T>(route: string, body: object, invalid?: (errors: Errors) => void) => Promise<T | undefined>

// A problem with a Chargerfile comes in the simulator's own words.
export function reasonText(reason: string) {
  if (Object.hasOwn(text.errors, reason)) return text.errors[reason as keyof typeof text.errors]
  return reason.includes(" ") ? reason[0].toUpperCase() + reason.slice(1) + "." : errorText(reason)
}

function Row({ name, label, hint, error, className, control }: {
  name: string; label: string; hint?: string; error?: string; className?: string; control: (props: object) => ReactNode
}) {
  const described = [error && name + "-error", hint && name + "-hint"].filter(Boolean).join(" ")
  return (
    <Field data-invalid={!!error} className={className}>
      <FieldLabel htmlFor={name}>{label}</FieldLabel>
      {control({ id: name, "aria-invalid": !!error, "aria-describedby": described || undefined })}
      {error && <FieldError id={name + "-error"}>{reasonText(error)}</FieldError>}
      {hint && <FieldDescription id={name + "-hint"}>{hint}</FieldDescription>}
    </Field>
  )
}

function NewModel({ busy, send, onSaved, onCancel }: { busy: boolean; send: Send; onSaved: (model: Model) => void; onCancel: () => void }) {
  const [values, setValues] = useState({ vendor: "", model: "", firmware: "1.0.0", protocol: "1.6" })
  const [supply, setSupply] = useState<Supply>("dc400")
  const [evses, setEVSEs] = useState<EVSE[]>([{ key: 1, power: "50kW", connectors: "CCS2" }])
  const [errors, setErrors] = useState<Errors>({})
  const nextKey = useRef(2)
  useEffect(() => document.getElementById("vendor")?.focus(), [])

  function edit(change: Partial<typeof values>) {
    setValues((previous) => ({ ...previous, ...change }))
    setErrors((previous) => ({ ...previous, ...Object.fromEntries(Object.keys(change).map((name) => [name, ""])) }))
  }
  function editEVSE(index: number, change: Partial<EVSE>) {
    setEVSEs((previous) => previous.map((evse, i) => (i === index ? { ...evse, ...change } : evse)))
    setErrors((previous) => ({ ...previous, ...Object.fromEntries(Object.keys(change).map((name) => [`evses.${index}.${name}`, ""])) }))
  }
  async function save(event: FormEvent) {
    event.preventDefault()
    const saved = await send<Model>("", { ...values, ...supplies[supply], evses }, (invalid) => {
      setErrors(invalid)
      requestAnimationFrame(() => document.querySelector<HTMLElement>("main [aria-invalid=true]")?.focus())
    })
    if (saved) onSaved(saved)
  }
  const input = (name: keyof typeof values, label: string) => (
    <Row name={name} label={label} error={errors[name]} control={(props) => (
      <Input {...props} autoComplete="off" spellCheck={false} value={values[name]} onChange={(event) => edit({ [name]: event.target.value })} />
    )} />
  )
  return (
    <Card>
      <CardHeader><CardTitle><h2>{text.create}</h2></CardTitle></CardHeader>
      <CardContent>
        <form noValidate onSubmit={(event) => void save(event)}>
          <FieldGroup>
            {input("vendor", text.vendor)}
            {input("model", text.name)}
            {input("firmware", text.firmware)}
            <Row name="protocol" label={text.protocol} error={errors.protocol} control={(props) => (
              <NativeSelect {...props} value={values.protocol} onChange={(event) => edit({ protocol: event.target.value })}>
                {["1.6", "2.0.1"].map((version) => <NativeSelectOption key={version} value={version}>{protocolName(version)}</NativeSelectOption>)}
              </NativeSelect>
            )} />
            <Row name="supply" label={text.supply} hint={format(text.supplyHint, { csms: terms.csms })} error={errors.phases || errors.voltage} control={(props) => (
              <NativeSelect {...props} value={supply} onChange={(event) => setSupply(event.target.value as Supply)}>
                {(Object.keys(supplies) as Supply[]).map((name) => <NativeSelectOption key={name} value={name}>{text.supplies[name]}</NativeSelectOption>)}
              </NativeSelect>
            )} />
            {evses.map((evse, index) => {
              const at = (name: string) => `evses.${index}.${name}`
              const values = { evse: terms.evse, number: index + 1 }
              return (
                <FieldSet key={evse.key} aria-label={format(text.evseTitle, values)} className="rounded-md border p-4">
                  <div className="flex items-center justify-between">
                    <span className="text-sm font-medium">{format(text.evseTitle, values)}</span>
                    {evses.length > 1 && (
                      <Button type="button" variant="ghost" size="icon-sm" title={format(text.removeEvse, values)} aria-label={format(text.removeEvse, values)}
                        onClick={() => {
                          setEVSEs((previous) => previous.filter((other) => other !== evse))
                          setErrors({}) // The errors of later ones would move to other fields.
                          document.getElementById("add-evse")?.focus()
                        }}><Trash2 /></Button>
                    )}
                  </div>
                  <div className="flex flex-wrap gap-4">
                    <Row name={at("power")} label={text.power} error={errors[at("power")]} className="basis-32 grow" control={(props) => (
                      <Input {...props} autoComplete="off" spellCheck={false} value={evse.power} onChange={(event) => editEVSE(index, { power: event.target.value })} />
                    )} />
                    <Row name={at("connectors")} label={text.connectors} hint={format(text.connectorsHint, { example: "CCS2, CHAdeMO" })} error={errors[at("connectors")]}
                      className="basis-56 grow-2" control={(props) => (
                        <Input {...props} autoComplete="off" spellCheck={false} value={evse.connectors} onChange={(event) => editEVSE(index, { connectors: event.target.value })} />
                      )} />
                  </div>
                </FieldSet>
              )
            })}
            <div className="flex flex-wrap items-center gap-4">
              <Button type="button" id="add-evse" variant="outline" size="sm" onClick={() => {
                const key = nextKey.current++
                setEVSEs((previous) => [...previous, { ...previous[previous.length - 1], key }])
              }}><Plus data-icon="inline-start" />{format(text.addEvse, { evse: terms.evse })}</Button>
              <small className="text-muted-foreground">{format(text.evseHint, { evse: terms.evse })}</small>
            </div>
            <div className="flex gap-2">
              <Button type="submit" aria-disabled={busy}>{text.save}</Button>
              <Button type="button" variant="ghost" onClick={onCancel}>{messages.create.cancel}</Button>
            </div>
          </FieldGroup>
        </form>
      </CardContent>
    </Card>
  )
}

function Duplicate({ model, busy, send, onSaved, onClose }: {
  model: Model; busy: boolean; send: Send; onSaved: (model: Model) => void; onClose: () => void
}) {
  const [name, setName] = useState(model.name + " copy")
  const [error, setError] = useState("")
  const title = format(text.duplicateOf, { model: model.name })
  return (
    <Modal label={title} className="confirm" onClose={onClose}>
      <form noValidate className="flex flex-col gap-4 p-5 text-sm" onSubmit={(event) => {
        event.preventDefault()
        void send<Model>("/duplicate", { id: model.id, name }, (invalid) => setError(invalid.name)).then((saved) => saved && onSaved(saved))
      }}>
        <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
        <Row name="copy" label={text.name} hint={text.duplicateHint} error={error} control={(props) => (
          <Input {...props} autoFocus autoComplete="off" spellCheck={false} value={name} onChange={(event) => {
            setName(event.target.value)
            setError("")
          }} />
        )} />
        <div className="flex gap-2">
          <Button type="submit" aria-disabled={busy}>{text.duplicate}</Button>
          <Button type="button" variant="ghost" onClick={onClose}>{messages.create.cancel}</Button>
        </div>
      </form>
    </Modal>
  )
}

export function ModelsPage({ setReport, onExpired }: { setReport: (report?: Report) => void; onExpired: () => void }) {
  const [models, setModels] = useState<Model[]>()
  const [failed, setFailed] = useState(false)
  const [busy, setBusy] = useState(false)
  const [creating, setCreating] = useState(false)
  const [duplicating, setDuplicating] = useState<Model>()
  const [exporting, setExporting] = useState<Model>()
  const [importing, setImporting] = useState(false)
  const [editing, setEditing] = useState<Model>()
  const sending = useRef(false)

  const read = useCallback(async () => {
    try {
      const response = await managementRequest("/_ui/models")
      if (response.status === 401 || response.status === 403) return onExpired()
      if (!response.ok) throw Error()
      setModels(await response.json())
      setFailed(false)
    } catch {
      setFailed(true)
    }
  }, [onExpired])
  useEffect(() => void read(), [read])

  const refuse = (message: string) => setReport({ ok: false, summary: text.failed, details: [message] })
  const request = async <T,>(path: string, body: object, invalid?: (errors: Errors) => void) => {
    // A state change shows only after a render, too late for a double click.
    if (sending.current) return
    sending.current = true
    setBusy(true)
    try {
      const response = await post(path, body)
      if (response.status === 401 || response.status === 403) return void onExpired()
      const answer = await response.json()
      if (response.status === 422 && invalid) return void invalid(answer.errors)
      if (!response.ok) return void refuse(answer.message)
      return answer as T
    } catch {
      refuse(text.unreachable)
    } finally {
      sending.current = false
      setBusy(false)
    }
  }
  const send: Send = (route, body, invalid) => request("/_ui/models" + route, body, invalid)

  function added(model: Model) {
    setCreating(false)
    setDuplicating(undefined)
    setReport({ ok: true, summary: format(text.saved, { model: model.name }), details: model.path ? [model.path] : [] })
    void read()
  }

  const row = (model: Model) => {
    const evses = model.evses.map((evse) => format(text.evse, { power: power(evse.power), connectors: evse.connectors.join(" / ") }))
    return (
      <FileRow key={model.id} title={model.name} path={model.path} tags={[model.protocol ? protocolName(model.protocol) : "", model.path && drafts.has(model.path) ? messages.editor.dirty : ""].filter(Boolean)} note={(
        <div className="text-xs break-words text-muted-foreground">
          {model.problem
            ? <p className="whitespace-pre-wrap text-warning">{model.problem}</p>
            : <p>{format(text.details, { vendor: model.vendor, firmware: model.firmware, evses: evses.join(", ") })}</p>}
          {(model.library || model.usedBy.length > 0) && (
            <p>{model.usedBy.length ? format(text.usedBy, { sites: model.usedBy.join(", ") }) : text.unused}</p>
          )}
        </div>
      )}>
        {model.library && (
          <Button type="button" variant="outline" size="sm" aria-label={format(text.editOf, { model: model.name })} onClick={() => {
            setReport(undefined)
            setEditing(model)
          }}>{text.edit}</Button>
        )}
        {!model.problem && (
          <>
            <Button type="button" variant="outline" size="sm" aria-label={format(text.duplicateOf, { model: model.name })} onClick={() => setDuplicating(model)}>{text.duplicate}</Button>
            <Button type="button" variant="outline" size="sm" aria-label={format(text.exportOf, { model: model.name })} onClick={() => setExporting(model)}>{text.export}</Button>
          </>
        )}
        {model.library && (
          <Button type="button" variant="outline" size="sm" aria-disabled={busy} aria-label={format(text.openFolderOf, { model: model.name })}
            onClick={() => void request("/_ui/files/reveal", { path: model.path })}><FolderOpen data-icon="inline-start" />{messages.files.openFolder}</Button>
        )}
      </FileRow>
    )
  }
  const library = models?.filter((model) => model.library) ?? []

  if (editing) {
    return (
      <Suspense>
        <Editor kind="model" path={editing.path!} title={editing.name} setReport={setReport} onExpired={onExpired} onClose={() => {
          setEditing(undefined)
          void read()
        }} />
      </Suspense>
    )
  }

  return (
    <div className="page">
      <h1>{messages.pages.models}</h1>
      <p className="text-sm text-muted-foreground">{text.intro}</p>
      {failed && (
        <div role="alert" className="flex items-center gap-3 text-sm text-destructive">
          {messages.create.modelsFailed}
          <Button type="button" variant="outline" size="sm" onClick={() => void read()}>{messages.shell.retry}</Button>
        </div>
      )}
      {creating ? <NewModel busy={busy} send={send} onSaved={added} onCancel={() => setCreating(false)} /> : (
        <div className="flex flex-wrap gap-2">
          <Button type="button" onClick={() => setCreating(true)}><Plus data-icon="inline-start" />{text.create}</Button>
          <Button type="button" variant="outline" onClick={() => setImporting(true)}>{text.import}</Button>
        </div>
      )}
      {models && (
        <>
          <Card>
            <CardHeader><CardTitle><h2>{text.yours}</h2></CardTitle></CardHeader>
            <CardContent>{library.length ? <ul>{library.map(row)}</ul> : <p className="text-sm text-muted-foreground">{text.none}</p>}</CardContent>
          </Card>
          <Card>
            <CardHeader><CardTitle><h2>{text.readyMade}</h2></CardTitle></CardHeader>
            <CardContent><ul>{models.filter((model) => !model.library).map(row)}</ul></CardContent>
          </Card>
        </>
      )}
      {duplicating && <Duplicate model={duplicating} busy={busy} send={send} onSaved={added} onClose={() => setDuplicating(undefined)} />}
      {importing && (
        <FileBrowser pick="model" onExpired={onExpired} onClose={() => setImporting(false)} onChoose={(path) => {
          setImporting(false)
          void send<Model>("/import", { path }).then((saved) => saved && added(saved))
        }} />
      )}
      {exporting && (
        <FileBrowser pick="folder" onExpired={onExpired} onClose={() => setExporting(undefined)} onChoose={(folder) => {
          setExporting(undefined)
          void send<{ path: string }>("/export", { id: exporting.id, folder }).then((out) => out && setReport({
            ok: true, summary: format(text.exported, { model: exporting.name }), details: [out.path],
          }))
        }} />
      )}
    </div>
  )
}
