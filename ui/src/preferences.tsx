import { useEffect, useState, type FormEvent, type ReactNode } from "react"
import { Power } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Field, FieldContent, FieldDescription, FieldError, FieldGroup, FieldLabel, FieldLegend, FieldSet } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { drafts } from "./drafts"
import { format, messages } from "./messages"
import { Rich } from "./rich"
import { managementRequest } from "./session"
import { EVEntries, TagEntries } from "./simulation"
import { protocolName, terms } from "./terms"
import type { Changes, Preferences, PreferencesState, SaveResult } from "./use-preferences"

const text = messages.preferences

// The fields saved with the button. A draft remembers the saved value it
// started from, to notice when another tab changes that value.
type FieldName = "csmsUrl" | "protocol" | "port" | "workspace"
type Draft = { value: string; base: string }

export function errorText(reason: string) {
  if (reason === "scheme") return format(text.errors.scheme, { ws: terms.ws, wss: terms.wss })
  return Object.hasOwn(text.errors, reason) ? text.errors[reason as keyof typeof text.errors] : text.errors.other
}

function focusField(field: FieldName) {
  const element = document.getElementById(field)
  const choice = element?.querySelector<HTMLElement>('[role="radio"][data-state="checked"]')
  ;(choice ?? element)?.focus()
}

function Section({ title, hint, reset, onReset, children }: {
  title: string; hint?: string; reset?: string; onReset?: () => void; children: ReactNode
}) {
  return (
    <Card>
      <CardHeader className="flex flex-wrap items-center">
        <CardTitle className="mr-auto"><h2>{title}</h2></CardTitle>
        {reset && <Button type="button" variant="outline" size="sm" onClick={onReset}>{reset}</Button>}
        {hint && <CardDescription className="basis-full">{hint}</CardDescription>}
      </CardHeader>
      <CardContent><FieldGroup>{children}</FieldGroup></CardContent>
    </Card>
  )
}

function Choices({ name, label, hint, value, options, onChange, children }: {
  name: string; label: string; hint?: string; value: string; options: [string, string][]
  onChange: (value: string) => void; children?: ReactNode
}) {
  return (
    <FieldSet>
      <FieldLegend id={name + "-label"} variant="label">{label}</FieldLegend>
      <RadioGroup id={name} value={value} onValueChange={onChange} className="flex flex-wrap gap-2"
        aria-labelledby={name + "-label"} aria-describedby={hint ? name + "-hint" : undefined}>
        {options.map(([option, title]) => (
          <FieldLabel key={option} className="h-9 cursor-pointer items-center rounded-md border border-input px-3">
            <RadioGroupItem value={option} />
            {title}
          </FieldLabel>
        ))}
      </RadioGroup>
      {hint && <FieldDescription id={name + "-hint"}>{hint}</FieldDescription>}
      {children}
    </FieldSet>
  )
}

// The system decides whether Plugyard opens at sign-in, so read it again when
// the user comes back from its settings.
function ThisComputer({ onQuit, onExpired }: { onQuit: () => void; onExpired: () => void }) {
  const [app, setApp] = useState<{ signIn?: boolean }>()
  const [problem, setProblem] = useState("")
  const [busy, setBusy] = useState(false)

  async function ask(path: string, failed: string, options?: RequestInit) {
    try {
      const response = await managementRequest(path, options)
      if (response.status === 401 || response.status === 403) return void onExpired()
      if (!response.ok) throw Error()
      setProblem("")
      return response
    } catch {
      setProblem(format(failed, { product: terms.product }))
    }
  }
  async function read(options?: RequestInit) {
    const response = await ask("/_ui/app" + (options ? "/sign-in" : ""), text.appFailed, options)
    if (response) setApp(await response.json())
  }
  useEffect(() => {
    const again = () => void read()
    again()
    window.addEventListener("focus", again)
    return () => window.removeEventListener("focus", again)
  }, [])

  return (
    <Section title={format(text.app, { product: terms.product })}>
      {app && (app.signIn === undefined
        ? <p className="text-sm text-muted-foreground">{format(text.signInUnavailable, { variable: terms.dataDir })}</p>
        : (
          <Field orientation="horizontal">
            <Checkbox id="signIn" checked={app.signIn} disabled={busy} aria-describedby="signIn-hint" onCheckedChange={(on) => {
              setBusy(true)
              void read({ method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(on === true) }).finally(() => setBusy(false))
            }} />
            <FieldContent>
              <FieldLabel htmlFor="signIn">{format(text.signIn, { product: terms.product })}</FieldLabel>
              <FieldDescription id="signIn-hint">{text.signInHint}</FieldDescription>
            </FieldContent>
          </Field>
        ))}
      {problem && <FieldError>{problem}</FieldError>}
      <div className="flex flex-wrap items-center gap-3">
        <Button type="button" variant="outline" size="sm" aria-describedby="quit-hint"
          onClick={() => {
            if (drafts.size) return setProblem(text.quitUnsaved)
            void ask("/_ui/app/quit", text.quitFailed, { method: "POST" }).then((response) => response && onQuit())
          }}>
          <Power data-icon="inline-start" />{text.quit}
        </Button>
        <span id="quit-hint" className="text-sm text-muted-foreground">{text.quitHint}</span>
      </div>
    </Section>
  )
}

export function PreferencesPage({ state, saved, onQuit, onExpired }: {
  state: PreferencesState; saved: Preferences; onQuit: () => void; onExpired: () => void
}) {
  const [drafts, setDrafts] = useState<Partial<Record<FieldName, Draft>>>({})
  const [errors, setErrors] = useState<Partial<Record<string, string>>>({})
  const [status, setStatus] = useState("")
  const [busy, setBusy] = useState(false)

  const savedText = (field: FieldName) => String(saved[field])
  const shown = (field: FieldName) => drafts[field]?.value ?? savedText(field)
  function edit(field: FieldName, value: string) {
    // An edit that was undone is no longer a change to save.
    const undone = value === savedText(field)
    setDrafts((previous) => ({
      ...previous,
      [field]: undone ? undefined : { value, base: previous[field]?.base ?? savedText(field) },
    }))
    setErrors((previous) => ({ ...previous, [field]: undefined }))
    setStatus("")
  }
  function discard(...fields: FieldName[]) {
    setDrafts((previous) => ({ ...previous, ...Object.fromEntries(fields.map((field) => [field, undefined])) }))
    setErrors((previous) => ({ ...previous, ...Object.fromEntries(fields.map((field) => [field, undefined])) }))
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (busy) return
    const changes: Changes = {}
    const sent = { ...drafts }
    for (const field of Object.keys(sent) as FieldName[]) {
      const value = sent[field]?.value.trim()
      if (value === undefined || value === savedText(field)) continue
      changes[field] = field === "port" && /^\d+$/.test(value) ? Number(value) : value
    }
    if (!Object.keys(changes).length) {
      discard(...(Object.keys(sent) as FieldName[]))
      setStatus(text.unchanged)
      return
    }
    setBusy(true)
    setStatus("")
    const result: SaveResult = await state.save(changes)
    setBusy(false)
    if (result === "failed") return
    if (result !== "saved") {
      setErrors(result.errors)
      const first = (["csmsUrl", "protocol", "workspace", "port"] as const).find((field) => result.errors[field])
      if (first) focusField(first)
      return
    }
    setErrors({})
    // Keep anything typed while the save was on its way, now based on it.
    setDrafts((previous) => Object.fromEntries(
      (Object.entries(previous) as [FieldName, Draft | undefined][])
        .filter(([field, draft]) => draft && draft.value !== sent[field]?.value)
        .map(([field, draft]) => [field, field in changes ? { ...draft!, base: String(changes[field]) } : draft]),
    ))
    setStatus(text.saved)
  }

  async function reset(changes: Changes, ...fields: FieldName[]) {
    setStatus("")
    if ((await state.save(changes)) !== "saved") return
    discard(...fields)
    setStatus(text.reset)
  }

  function changedElsewhere(field: FieldName, display = (value: string) => value) {
    const draft = drafts[field]
    const current = savedText(field)
    if (!draft || current === draft.base || current === draft.value.trim()) return null
    return (
      <div role="status" className="flex flex-wrap items-center gap-2 text-sm text-warning">
        <span className="break-all">
          {current ? format(text.changedElsewhere, { value: display(current) }) : text.clearedElsewhere}
        </span>
        <Button type="button" variant="outline" size="sm" onClick={() => {
          discard(field)
          focusField(field)
        }}>{text.useSaved}</Button>
      </div>
    )
  }

  function input(field: "csmsUrl" | "port" | "workspace", label: string, hint: ReactNode, inputMode: "url" | "numeric" | "text") {
    const error = errors[field]
    return (
      <Field data-invalid={!!error}>
        <FieldLabel htmlFor={field}>{label}</FieldLabel>
        <Input id={field} name={field} inputMode={inputMode} autoComplete="off" spellCheck={false}
          value={shown(field)} onChange={(event) => edit(field, event.target.value)}
          aria-invalid={!!error} aria-describedby={(error ? field + "-error " : "") + field + "-hint"} />
        {error && <FieldError id={field + "-error"}>{errorText(error)}</FieldError>}
        <FieldDescription id={field + "-hint"}>{hint}</FieldDescription>
        {changedElsewhere(field)}
      </Field>
    )
  }

  return (
    <div className="page">
      <h1>{messages.pages.preferences}</h1>
      <p className="text-sm text-muted-foreground">{text.intro}</p>
      <Section title={text.appearance} reset={text.resetAppearance}
        onReset={() => void reset({ theme: null, sidebar: null, chargerView: null })}>
        <Choices name="theme" label={text.theme} value={state.theme}
          options={[["light", text.light], ["system", text.system], ["dark", text.dark]]}
          onChange={(theme) => void state.choose({ theme: theme as Preferences["theme"] })} />
        <Choices name="sidebar" label={text.sidebar} value={state.sidebar}
          options={[["expanded", text.expanded], ["collapsed", text.collapsed]]}
          onChange={(sidebar) => void state.choose({ sidebar: sidebar as Preferences["sidebar"] })} />
        <Choices name="chargerView" label={text.chargerView} value={state.chargerView}
          options={[["table", text.table], ["cards", text.cards]]}
          onChange={(view) => void state.choose({ chargerView: view as Preferences["chargerView"] })} />
      </Section>
      <Section title={messages.simulation.tags.title} hint={messages.simulation.tags.hint}>
        <TagEntries tags={saved.tags} onSave={state.save} />
      </Section>
      <Section title={messages.simulation.evs.title} hint={messages.simulation.evs.hint}>
        <EVEntries evs={saved.evs} onSave={state.save} />
      </Section>
      <ThisComputer onQuit={onQuit} onExpired={onExpired} />
      <form noValidate onSubmit={(event) => void submit(event)} className="contents">
        <Section title={text.connection} hint={text.connectionHint} reset={text.resetConnection}
          onReset={() => void reset({ csmsUrl: null, protocol: null }, "csmsUrl", "protocol")}>
          {input("csmsUrl", format(text.url, { csms: terms.csms }),
            <Rich text={text.urlHint} values={{ example: <code>{terms.exampleURL}</code> }} />, "url")}
          <Choices name="protocol" label={text.protocol} hint={text.protocolHint} value={shown("protocol")}
            options={["1.6", "2.0.1"].map((version) => [version, protocolName(version)])}
            onChange={(protocol) => edit("protocol", protocol)}>
            {errors.protocol && <FieldError>{errorText(errors.protocol)}</FieldError>}
            {changedElsewhere("protocol", protocolName)}
          </Choices>
        </Section>
        <Section title={text.files} reset={text.resetFiles} onReset={() => void reset({ workspace: null }, "workspace")}>
          {input("workspace", text.workspace, text.workspaceHint, "text")}
        </Section>
        <Section title={text.address} reset={text.resetAddress} onReset={() => void reset({ port: null }, "port")}>
          {input("port", text.port, format(text.portHint, { address: location.host }), "numeric")}
        </Section>
        <div className="flex items-center gap-3">
          <Button type="submit" className="px-5 aria-disabled:opacity-60" aria-disabled={busy}>{text.save}</Button>
          <span role="status" className="text-sm">{status}</span>
        </div>
      </form>
    </div>
  )
}
