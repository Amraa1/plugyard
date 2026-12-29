import { useEffect, useMemo, useRef, useState, type ComponentProps, type FormEvent, type ReactNode } from "react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { Field, FieldContent, FieldDescription, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { NativeSelect, NativeSelectOptGroup, NativeSelectOption } from "@/components/ui/native-select"
import { Commands, runCommand } from "./command"
import type { Report } from "./lifecycle"
import { format, messages } from "./messages"
import { Notice } from "./notice"
import { errorText as urlErrorText } from "./preferences"
import { Rich } from "./rich"
import { managementRequest } from "./session"
import { protocolName, terms } from "./terms"
import type { Preferences } from "./use-preferences"

const text = messages.create

export type Model = {
  id: string; name: string; protocol: string; connector: string; vendor: string; firmware: string
  evses: { power: number; connectors: string[] }[]; path?: string; library?: boolean; usedBy: string[]; problem?: string
}
export type Values = { id: string; csmsUrl: string; model: string; name: string; speed: string; insecureSkipVerify: boolean }
type FieldName = keyof Values
export type Created = { result: "created" | "existing" | "started"; site: string; ref: string; file?: string; startError?: string }

const order: FieldName[] = ["id", "csmsUrl", "model", "name", "speed"]
const advancedFields: FieldName[] = ["name", "speed"]

export function errorText(reason: string) {
  return Object.hasOwn(text.errors, reason) ? text.errors[reason as keyof typeof text.errors] : urlErrorText(reason)
}

export function post(path: string, body: unknown, signal?: AbortSignal) {
  return managementRequest(path, {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), signal,
  })
}

// useModels reads the models that a charger can have.
export function useModels(onExpired: () => void) {
  const [all, setAll] = useState<Model[]>()
  const [failed, setFailed] = useState(false)
  async function read() {
    try {
      const response = await managementRequest("/_ui/models")
      if (response.status === 401 || response.status === 403) return onExpired()
      if (!response.ok) throw Error()
      setAll(await response.json())
      setFailed(false)
    } catch {
      setFailed(true)
    }
  }
  useEffect(() => void read(), [])
  const problem = failed && (
    <div role="alert" className="flex items-center gap-3 text-sm text-destructive">
      {text.modelsFailed}
      <Button type="button" variant="outline" size="sm" onClick={() => void read()}>
        {messages.shell.retry}
      </Button>
    </div>
  )
  const models = useMemo(() => (all ?? []).filter((model) => !model.problem), [all])
  // A model that is broken has users too. They are unknown until it is read.
  const usersOf = (path: string) => all && (all.find((model) => model.path === path)?.usedBy ?? [])
  return { models, usersOf, problem }
}

// ModelSelect lists the models of the preferred protocol version first.
export function ModelSelect({ models, preferred = "1.6", ...props }: ComponentProps<typeof NativeSelect> & { models: Model[]; preferred?: string }) {
  const protocols = [...new Set(models.map((m) => m.protocol))].sort((a, b) => Number(b === preferred) - Number(a === preferred))
  const label = (m: Model) => format(text.modelOption, { name: m.library ? m.vendor + " " + m.name : m.name, connector: m.connector })
  // Two files can hold models with the same name.
  const shared = (m: Model) => m.library && models.some((other) => other !== m && other.protocol === m.protocol && label(other) === label(m))
  return (
    <NativeSelect {...props}>
      <NativeSelectOption value="" disabled>{text.choose}</NativeSelectOption>
      {protocols.map((protocol) => (
        <NativeSelectOptGroup key={protocol} label={protocolName(protocol)}>
          {models.filter((m) => m.protocol === protocol).map((m) => (
            <NativeSelectOption key={m.id} value={m.id}>{label(m)}{shared(m) && " (" + m.id.replace("file:", "") + ")"}</NativeSelectOption>
          ))}
        </NativeSelectOptGroup>
      ))}
    </NativeSelect>
  )
}

// With values, the form corrects the charger that they made.
export function CreatePage({ defaults, corrected, guided, other, onCreated, onCancel, onExpired }: {
  defaults?: Preferences; corrected?: Values; guided?: boolean; other?: ReactNode; onCreated: (ref: string, report: Report, site: string) => void; onCancel: () => void; onExpired: () => void
}) {
  const [values, setValues] = useState<Values>(corrected ?? {
    id: "", csmsUrl: defaults?.csmsUrl ?? "", model: "", name: "", speed: "1", insecureSkipVerify: false,
  })
  const { models, problem: modelsProblem } = useModels(onExpired)
  // A first charge does not depend on the model, so one is chosen already.
  const suggested = guided ? models.find((m) => m.id === "dc-50-" + (defaults?.protocol ?? "1.6")) : undefined
  useEffect(() => {
    if (suggested) setValues((previous) => (previous.model ? previous : { ...previous, model: suggested.id }))
  }, [suggested])
  const [errors, setErrors] = useState<Partial<Record<FieldName, string>>>({})
  const [problem, setProblem] = useState<{ summary: string; detail?: string }>()
  const [address, setAddress] = useState("")
  const [advanced, setAdvanced] = useState(false)
  const [busy, setBusy] = useState(false)
  const sending = useRef(false)

  // The server builds the address, so it is exactly the one the charger uses.
  const { id, csmsUrl, model } = values
  useEffect(() => {
    const controller = new AbortController()
    const timer = setTimeout(async () => {
      try {
        // Every model connects to the same address.
        const response = await post("/_ui/chargers/preview", { id, csmsUrl, model: model || models[0]?.id }, controller.signal)
        const next = response.ok ? (await response.json()).url : ""
        if (!controller.signal.aborted) setAddress(next)
      } catch {
        if (!controller.signal.aborted) setAddress("")
      }
    }, 150)
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [id, csmsUrl, model, models])

  function edit<Name extends FieldName>(field: Name, value: Values[Name]) {
    setValues((previous) => ({ ...previous, [field]: value }))
    setErrors((previous) => ({ ...previous, [field]: undefined }))
  }

  async function create(start: boolean) {
    // A state change shows only after a render, too late for a double click.
    if (sending.current) return
    sending.current = true
    setBusy(true)
    setProblem(undefined)
    try {
      const response = await post("/_ui/chargers", { ...values, start, replaces: corrected?.id.trim() })
      if (response.status === 401 || response.status === 403) return onExpired()
      const body = await response.json()
      if (response.status === 422) {
        const invalid = body.errors as Partial<Record<FieldName, string>>
        setErrors(invalid)
        if (advancedFields.some((field) => invalid[field])) setAdvanced(true)
        const first = order.find((field) => invalid[field])
        requestAnimationFrame(() => first && document.getElementById(first)?.focus())
        return
      }
      if (!response.ok) {
        setProblem(body.kind === "conflict"
          ? { summary: format(text.conflict, { site: values.id.trim() }) }
          : { summary: text.failed, detail: body.message })
        return
      }
      const { result, site, ref, startError } = body as Created
      onCreated(ref, startError
        ? { ok: false, summary: format(text.notStarted, { site }), details: [startError] }
        : { ok: true, summary: format(text[result], { site }), details: [] }, site)
    } catch {
      setProblem({ summary: text.unconfirmed })
    } finally {
      sending.current = false
      setBusy(false)
    }
  }

  function described(field: FieldName) {
    return { "aria-invalid": !!errors[field], "aria-describedby": (errors[field] ? field + "-error " : "") + field + "-hint" }
  }
  function row(field: FieldName, label: string, hint: ReactNode, control: ReactNode) {
    const error = errors[field]
    return (
      <Field data-invalid={!!error}>
        <FieldLabel htmlFor={field}>{label}</FieldLabel>
        {control}
        {error && <FieldError id={field + "-error"}>{errorText(error)}</FieldError>}
        <FieldDescription id={field + "-hint"}>{hint}</FieldDescription>
      </Field>
    )
  }
  const input = (field: "id" | "csmsUrl" | "name" | "speed", inputMode?: "url" | "decimal") => (
    <Input id={field} name={field} inputMode={inputMode} autoComplete="off" spellCheck={false} value={values[field]}
      onChange={(event) => edit(field, event.target.value)} {...described(field)} />
  )

  const chosen = models.find((m) => m.id === model)

  return (
    <div className="page">
      <h1>{messages.pages.create}</h1>
      <p className="text-sm text-muted-foreground">{corrected ? format(text.correct, { id: corrected.id.trim() }) : text.intro} {other}</p>
      {problem && (
        <div className="overflow-hidden rounded-lg border">
          <Notice role="alert">{problem.summary}{problem.detail && <p>{problem.detail}</p>}</Notice>
        </div>
      )}
      <form noValidate className="contents" onSubmit={(event: FormEvent<HTMLFormElement>) => {
        event.preventDefault()
        const button = (event.nativeEvent as SubmitEvent).submitter as HTMLButtonElement | null
        void create(button?.value !== "save")
      }}>
        <Card>
          <CardHeader><CardTitle><h2>{text.charger}</h2></CardTitle></CardHeader>
          <CardContent>
            <FieldGroup>
              {row("id", text.id, <Rich text={text.idHint} values={{ csms: terms.csms, example: <code>{terms.exampleID}</code> }} />,
                input("id"))}
              {row("csmsUrl", format(messages.preferences.url, { csms: terms.csms }),
                <Rich text={messages.preferences.urlHint} values={{ example: <code>{terms.exampleURL}</code> }} />,
                input("csmsUrl", "url"))}
              {row("model", text.model, [text.modelHint, text.modelGeneric, chosen && format(text.modelProtocol, { protocol: protocolName(chosen.protocol) }), guided && text.modelGuided].filter(Boolean).join(" "), (
                <ModelSelect id="model" name="model" models={models} preferred={defaults?.protocol} value={values.model} {...described("model")}
                  onChange={(event) => edit("model", event.target.value)} />
              ))}
              {modelsProblem}
              <div className="rounded-md border bg-muted px-3 py-2 text-sm">
                <span className="text-muted-foreground">{text.preview}</span>
                <output className="block break-all" htmlFor="id csmsUrl" aria-label={text.preview}>
                  {address ? <code>{address}</code> : text.previewEmpty}
                </output>
              </div>
              <details open={advanced} onToggle={(event) => setAdvanced(event.currentTarget.open)}>
                <summary className="w-fit cursor-pointer text-sm font-medium">{text.advanced}</summary>
                <FieldGroup className="pt-5">
                  {row("name", text.name, text.nameHint, input("name"))}
                  {row("speed", text.speed, text.speedHint, input("speed", "decimal"))}
                  <Field orientation="horizontal">
                    <Checkbox id="insecureSkipVerify" checked={values.insecureSkipVerify} aria-describedby="insecure-hint"
                      onCheckedChange={(on) => edit("insecureSkipVerify", on === true)} />
                    <FieldContent>
                      <FieldLabel htmlFor="insecureSkipVerify">{text.insecure}</FieldLabel>
                      <FieldDescription id="insecure-hint">{format(text.insecureHint, { csms: terms.csms })}</FieldDescription>
                    </FieldContent>
                  </Field>
                  <FieldDescription>
                    <Rich text={text.password} values={{ csms: terms.csms, command: <code>{terms.runPassword}</code> }} />
                  </FieldDescription>
                </FieldGroup>
              </details>
            </FieldGroup>
          </CardContent>
        </Card>
        <div className="text-sm">
          <Commands lines={[runCommand(values, true, chosen?.path)].filter(Boolean)}
            note={runCommand(values, true) ? (chosen?.path ? undefined : messages.command.chargerfile) : messages.command.incomplete} />
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" value="start" aria-disabled={busy} className="aria-disabled:opacity-60">
            {busy ? text.working : text.start}
          </Button>
          <Button type="submit" value="save" variant="outline" aria-disabled={busy} className="aria-disabled:opacity-60">
            {text.save}
          </Button>
          <Button type="button" variant="ghost" onClick={onCancel}>{text.cancel}</Button>
        </div>
      </form>
    </div>
  )
}
