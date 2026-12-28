import { useRef, useState, type FormEvent, type ReactNode } from "react"
import { Button } from "./button"
import { format, messages } from "./messages"
import { Rich } from "./rich"
import { protocolName, terms } from "./terms"
import type { Changes, Preferences, PreferencesState, SaveResult } from "./use-preferences"

const text = messages.preferences

// The fields saved with the button. A draft remembers the saved value it
// started from, to notice when another tab changes that value.
type Field = "csmsUrl" | "protocol" | "port"
type Draft = { value: string; base: string }

function errorText(reason: string) {
  if (reason === "scheme") return format(text.errors.scheme, { ws: terms.ws, wss: terms.wss })
  return Object.hasOwn(text.errors, reason) ? text.errors[reason as keyof typeof text.errors] : text.errors.other
}

function Section({ title, hint, reset, onReset, children }: {
  title: string; hint?: string; reset: string; onReset: () => void; children: ReactNode
}) {
  return (
    <section className="card">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="mr-auto">{title}</h2>
        <Button type="button" size="text" onClick={onReset}>{reset}</Button>
      </div>
      {hint && <p className="hint">{hint}</p>}
      <div className="mt-4 grid gap-5">{children}</div>
    </section>
  )
}

function Choices({ name, label, hint, value, options, onChange, children }: {
  name: string; label: string; hint?: string; value: string; options: [string, string][]
  onChange: (value: string) => void; children?: ReactNode
}) {
  return (
    <fieldset aria-describedby={hint ? name + "-hint" : undefined}>
      <legend>{label}</legend>
      <div className="mt-1.5 flex flex-wrap gap-2">
        {options.map(([option, title]) => (
          <label key={option} className="choice">
            <input type="radio" name={name} value={option} checked={value === option}
              onChange={() => onChange(option)} />
            {title}
          </label>
        ))}
      </div>
      {hint && <p id={name + "-hint"} className="hint">{hint}</p>}
      {children}
    </fieldset>
  )
}

export function PreferencesPage({ state, saved }: { state: PreferencesState; saved: Preferences }) {
  const [drafts, setDrafts] = useState<Partial<Record<Field, Draft>>>({})
  const [errors, setErrors] = useState<Partial<Record<string, string>>>({})
  const [status, setStatus] = useState("")
  const [busy, setBusy] = useState(false)
  const form = useRef<HTMLFormElement>(null)

  const savedText = (field: Field) => String(saved[field])
  const shown = (field: Field) => drafts[field]?.value ?? savedText(field)
  function edit(field: Field, value: string) {
    // An edit that was undone is no longer a change to save.
    const undone = value === savedText(field)
    setDrafts((previous) => ({
      ...previous,
      [field]: undone ? undefined : { value, base: previous[field]?.base ?? savedText(field) },
    }))
    setErrors((previous) => ({ ...previous, [field]: undefined }))
    setStatus("")
  }
  function discard(...fields: Field[]) {
    setDrafts((previous) => ({ ...previous, ...Object.fromEntries(fields.map((field) => [field, undefined])) }))
    setErrors((previous) => ({ ...previous, ...Object.fromEntries(fields.map((field) => [field, undefined])) }))
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (busy) return
    const changes: Changes = {}
    const sent = { ...drafts }
    for (const field of Object.keys(sent) as Field[]) {
      const value = sent[field]?.value.trim()
      if (value === undefined || value === savedText(field)) continue
      changes[field] = field === "port" && /^\d+$/.test(value) ? Number(value) : value
    }
    if (!Object.keys(changes).length) {
      discard(...(Object.keys(sent) as Field[]))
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
      const first = (["csmsUrl", "protocol", "port"] as const).find((field) => result.errors[field])
      if (first) form.current?.querySelector<HTMLElement>(`[name="${first}"]`)?.focus()
      return
    }
    setErrors({})
    // Keep anything typed while the save was on its way, now based on it.
    setDrafts((previous) => Object.fromEntries(
      (Object.entries(previous) as [Field, Draft | undefined][])
        .filter(([field, draft]) => draft && draft.value !== sent[field]?.value)
        .map(([field, draft]) => [field, field in changes ? { ...draft!, base: String(changes[field]) } : draft]),
    ))
    setStatus(text.saved)
  }

  async function reset(changes: Changes, ...fields: Field[]) {
    setStatus("")
    if ((await state.save(changes)) !== "saved") return
    discard(...fields)
    setStatus(text.reset)
  }

  function changedElsewhere(field: Field, display = (value: string) => value) {
    const draft = drafts[field]
    const current = savedText(field)
    if (!draft || current === draft.base || current === draft.value.trim()) return null
    return (
      <div role="status" className="mt-2 flex flex-wrap items-center gap-2 text-[13px] text-[var(--amber)]">
        <span className="break-all">
          {current ? format(text.changedElsewhere, { value: display(current) }) : text.clearedElsewhere}
        </span>
        <Button type="button" size="text" onClick={() => {
          discard(field)
          form.current?.querySelector<HTMLElement>(`[name="${field}"]`)?.focus()
        }}>{text.useSaved}</Button>
      </div>
    )
  }

  function input(field: "csmsUrl" | "port", label: string, hint: ReactNode, inputMode: "url" | "numeric") {
    const error = errors[field]
    return (
      <div>
        <label htmlFor={field}>{label}</label>
        <input id={field} name={field} className="input" inputMode={inputMode} autoComplete="off" spellCheck={false}
          value={shown(field)} onChange={(event) => edit(field, event.target.value)}
          aria-invalid={!!error} aria-describedby={(error ? field + "-error " : "") + field + "-hint"} />
        {error && <p id={field + "-error"} className="error">{errorText(error)}</p>}
        <p id={field + "-hint"} className="hint">{hint}</p>
        {changedElsewhere(field)}
      </div>
    )
  }

  return (
    <div className="page">
      <h1>{messages.pages.preferences}</h1>
      <p className="hint">{text.intro}</p>
      <Section title={text.appearance} reset={text.resetAppearance}
        onReset={() => void reset({ theme: null, sidebar: null })}>
        <Choices name="theme" label={text.theme} value={state.theme}
          options={[["light", text.light], ["system", text.system], ["dark", text.dark]]}
          onChange={(theme) => void state.choose({ theme: theme as Preferences["theme"] })} />
        <Choices name="sidebar" label={text.sidebar} value={state.sidebar}
          options={[["expanded", text.expanded], ["collapsed", text.collapsed]]}
          onChange={(sidebar) => void state.choose({ sidebar: sidebar as Preferences["sidebar"] })} />
      </Section>
      <form ref={form} noValidate onSubmit={(event) => void submit(event)} className="contents">
        <Section title={text.connection} hint={text.connectionHint} reset={text.resetConnection}
          onReset={() => void reset({ csmsUrl: null, protocol: null }, "csmsUrl", "protocol")}>
          {input("csmsUrl", format(text.url, { csms: terms.csms }),
            <Rich text={text.urlHint} values={{ example: <code>{terms.exampleURL}</code> }} />, "url")}
          <Choices name="protocol" label={text.protocol} hint={text.protocolHint} value={shown("protocol")}
            options={["1.6", "2.0.1"].map((version) => [version, protocolName(version)])}
            onChange={(protocol) => edit("protocol", protocol)}>
            {errors.protocol && <p className="error">{errorText(errors.protocol)}</p>}
            {changedElsewhere("protocol", protocolName)}
          </Choices>
        </Section>
        <Section title={text.address} reset={text.resetAddress} onReset={() => void reset({ port: null }, "port")}>
          {input("port", text.port, format(text.portHint, { address: location.host }), "numeric")}
        </Section>
        <div className="flex items-center gap-3">
          <Button type="submit" size="primary" aria-disabled={busy}>{text.save}</Button>
          <span role="status" className="text-sm">{status}</span>
        </div>
      </form>
    </div>
  )
}
