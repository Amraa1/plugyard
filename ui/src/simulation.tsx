import { createContext, useContext, useEffect, useId, useState, type FormEvent, type ReactNode } from "react"
import { flushSync } from "react-dom"
import { Plus } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Field, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import { format, messages } from "./messages"
import { managementRequest } from "./session"
import { terms } from "./terms"
import type { Changes, SaveResult } from "./use-preferences"

const text = messages.simulation

export type Tag = { name: string; tag: string }
// Charges are percentages. A maximum power of 0 is no limit.
export type EV = { name: string; batteryKwh: number; soc: number; targetSoc: number; maxPowerKw: number; curve: string }

// What the charger controls offer by name, and the way to change it.
export const Saved = createContext<{ tags: Tag[]; evs: EV[]; manage?: ReactNode }>({ tags: [], evs: [] })
export const useSaved = () => useContext(Saved)

// usePresets reads the names of the EVs in a site file.
export function usePresets(site: string) {
  const [presets, setPresets] = useState<string[]>([])
  useEffect(() => {
    const controller = new AbortController()
    void managementRequest("/_ui/presets?" + new URLSearchParams({ site }), { signal: controller.signal })
      .then(async (response) => response.ok && setPresets(await response.json()))
      // The other EVs still work, and an expired session shows elsewhere.
      .catch(() => {})
    return () => controller.abort()
  }, [site])
  return presets
}

const curves = ["standard", "dc-fast"] as const
type Draft = Record<keyof EV, string>
type Errors<Name extends string> = Partial<Record<Name, string>>

export const newEV: Draft = { name: "", batteryKwh: "60", soc: "20", targetSoc: "100", maxPowerKw: "", curve: "standard" }

export function editEV(ev: EV): Draft {
  return {
    name: ev.name, batteryKwh: String(ev.batteryKwh), soc: String(ev.soc), targetSoc: String(ev.targetSoc),
    maxPowerKw: ev.maxPowerKw ? String(ev.maxPowerKw) : "", curve: ev.curve,
  }
}

// readEV returns the EV that was typed, or what to fix.
export function readEV(draft: Draft): { ev: EV } | { errors: Errors<keyof EV> } {
  const errors: Errors<keyof EV> = {}
  const number = (field: "batteryKwh" | "soc" | "targetSoc" | "maxPowerKw", ok: (value: number) => boolean, error: string) => {
    const typed = draft[field].trim()
    const value = typed === "" && field === "maxPowerKw" ? 0 : Number(typed)
    if ((typed === "" && field !== "maxPowerKw") || !Number.isFinite(value) || !ok(value)) errors[field] = error
    return value
  }
  const ev = {
    name: draft.name.trim(), curve: draft.curve,
    batteryKwh: number("batteryKwh", (v) => v > 0, text.errors.positive),
    soc: number("soc", (v) => v >= 0 && v <= 100, text.errors.percent),
    targetSoc: number("targetSoc", (v) => v > 0 && v <= 100, text.errors.percent),
    maxPowerKw: number("maxPowerKw", (v) => v >= 0, text.errors.power),
  }
  if (!errors.soc && !errors.targetSoc && ev.targetSoc < ev.soc) errors.targetSoc = text.errors.target
  return Object.keys(errors).length ? { errors } : { ev }
}

export function focusFirst(id: string, errors: Partial<Record<string, string>>, order: readonly string[]) {
  const first = order.find((field) => errors[field])
  if (first) document.getElementById(id + first)?.focus()
}
export const evFields = ["name", "batteryKwh", "soc", "targetSoc", "maxPowerKw", "curve"] as const

function TextField({ id, label, hint, error, value, onChange, decimal }: {
  id: string; label: string; hint?: string; error?: string; value: string; onChange: (value: string) => void; decimal?: boolean
}) {
  const described = [error && id + "-error", hint && id + "-hint"].filter(Boolean).join(" ")
  return (
    <Field data-invalid={!!error}>
      <FieldLabel htmlFor={id}>{label}</FieldLabel>
      <Input id={id} value={value} inputMode={decimal ? "decimal" : undefined} autoComplete="off" spellCheck={false}
        aria-invalid={!!error} aria-describedby={described || undefined} onChange={(event) => onChange(event.target.value)} />
      {error && <FieldError id={id + "-error"}>{error}</FieldError>}
      {hint && <FieldDescription id={id + "-hint"}>{hint}</FieldDescription>}
    </Field>
  )
}

export function EVFields({ id, draft, errors, onChange }: {
  id: string; draft: Draft; errors: Errors<keyof EV>; onChange: (draft: Draft) => void
}) {
  const field = (name: "batteryKwh" | "soc" | "targetSoc" | "maxPowerKw", hint?: string) => (
    <TextField id={id + name} label={text.fields[name]} hint={hint} error={errors[name]} value={draft[name]} decimal
      onChange={(value) => onChange({ ...draft, [name]: value })} />
  )
  return (
    <div className="ev-fields">
      {field("batteryKwh")}
      {field("maxPowerKw", text.noLimit)}
      {field("soc")}
      {field("targetSoc")}
      <Field>
        <FieldLabel htmlFor={id + "curve"}>{text.fields.curve}</FieldLabel>
        <NativeSelect id={id + "curve"} value={draft.curve} aria-describedby={id + "curve-hint"}
          onChange={(event) => onChange({ ...draft, curve: event.target.value })}>
          {curves.map((curve) => <NativeSelectOption key={curve} value={curve}>{text.curves[curve]}</NativeSelectOption>)}
        </NativeSelect>
        <FieldDescription id={id + "curve-hint"}>{text.curveHint}</FieldDescription>
      </Field>
    </div>
  )
}

export function evSummary(ev: EV) {
  return [
    format(text.battery, { kwh: ev.batteryKwh }), format(text.charge, { soc: ev.soc, target: ev.targetSoc }),
    ev.maxPowerKw ? format(text.power, { kw: ev.maxPowerKw }) : "", text.curves[ev.curve as (typeof curves)[number]] ?? ev.curve,
  ].filter(Boolean).join(" · ")
}

// Entries is an editable list of saved things. Every change is saved at once.
function Entries<Entry extends { name: string }, Draft extends { name: string }>({
  entries, words, blank, edit, read, order, describe, fields, onSave,
}: {
  entries: Entry[]; words: { add: string; empty: string; removed: string; saved: string }
  blank: Draft; edit: (entry: Entry) => Draft
  read: (draft: Draft) => { entry: Entry } | { errors: Errors<string> }; order: readonly string[]
  describe: (entry: Entry) => string
  fields: (id: string, draft: Draft, errors: Errors<string>, change: (draft: Draft) => void) => ReactNode
  onSave: (entries: Entry[]) => Promise<SaveResult>
}) {
  const id = useId()
  // The entry that is being edited, by its saved name. A new one has none.
  const [form, setForm] = useState<{ original?: string; draft: Draft }>()
  const [errors, setErrors] = useState<Errors<string>>({})
  const [status, setStatus] = useState("")
  const [busy, setBusy] = useState(false)

  function open(original: string | undefined, draft: Draft) {
    // The focus moves before anything else can be typed.
    flushSync(() => {
      setForm({ original, draft })
      setErrors({})
      setStatus("")
    })
    document.getElementById(id + "name")?.focus()
  }
  function close(message: string) {
    flushSync(() => {
      setForm(undefined)
      setStatus(message)
    })
    document.getElementById(id + "add")?.focus()
  }
  async function save(next: Entry[], message: string) {
    if (busy) return
    setBusy(true)
    const result = await onSave(next)
    setBusy(false)
    if (result === "saved") close(message)
    else if (result !== "failed") setErrors({ name: text.errors.refused })
  }
  function submit(event: FormEvent) {
    event.preventDefault()
    const { original, draft } = form!
    const result = read(draft)
    const found: Errors<string> = "errors" in result ? { ...result.errors } : {}
    const name = draft.name.trim()
    if (!name || name.length > 50) found.name = text.errors.name
    else if (name !== original && entries.some((entry) => entry.name === name)) found.name = text.errors.duplicate
    setErrors(found)
    if ("errors" in result || found.name) return focusFirst(id, found, order)
    // An entry that another tab removed meanwhile comes back.
    const known = entries.some((entry) => entry.name === original)
    void save(known ? entries.map((entry) => (entry.name === original ? result.entry : entry)) : [...entries, result.entry],
      format(words.saved, { name }))
  }

  return (
    <div className="flex flex-col gap-4">
      {entries.length === 0 && !form && <p className="text-sm text-muted-foreground">{words.empty}</p>}
      {entries.length > 0 && (
        <ul className="entries">
          {entries.map((entry) => (
            <li key={entry.name}>
              <div className="min-w-0 flex-1">
                <strong>{entry.name}</strong>
                <small>{describe(entry)}</small>
              </div>
              <Button type="button" variant="ghost" size="sm" aria-label={format(text.editName, entry)}
                onClick={() => open(entry.name, edit(entry))}>{text.edit}</Button>
              <Button type="button" variant="ghost" size="sm" aria-label={format(text.removeName, entry)} aria-disabled={busy}
                onClick={() => void save(entries.filter((other) => other !== entry), format(words.removed, entry))}>{text.remove}</Button>
            </li>
          ))}
        </ul>
      )}
      {form ? (
        <form noValidate className="flex flex-col gap-4 rounded-lg border p-4" onSubmit={submit}
          aria-label={form.original ? format(text.editName, { name: form.original }) : words.add}>
          <TextField id={id + "name"} label={text.name} error={errors.name} value={form.draft.name}
            onChange={(name) => setForm({ ...form, draft: { ...form.draft, name } })} />
          {fields(id, form.draft, errors, (draft) => setForm({ ...form, draft }))}
          <div className="flex gap-2">
            <Button type="submit" size="sm" aria-disabled={busy}>{text.save}</Button>
            <Button type="button" variant="outline" size="sm" onClick={() => close("")}>{text.cancel}</Button>
          </div>
        </form>
      ) : (
        <Button type="button" id={id + "add"} variant="outline" size="sm" className="w-fit" onClick={() => open(undefined, blank)}>
          <Plus data-icon="inline-start" />{words.add}
        </Button>
      )}
      <span role="status" className="text-sm empty:hidden">{status}</span>
    </div>
  )
}

export function TagEntries({ tags, onSave }: { tags: Tag[]; onSave: (changes: Changes) => Promise<SaveResult> }) {
  return (
    <Entries entries={tags} words={text.tags} blank={{ name: "", tag: "" }} edit={(entry) => entry}
      order={["name", "tag"]} describe={(entry) => entry.tag}
      read={(draft) => {
        const tag = draft.tag.trim()
        if (!tag || tag.length > 36) return { errors: { tag: text.errors.tag } }
        return { entry: { name: draft.name.trim(), tag } }
      }}
      fields={(id, draft, errors, change) => (
        <TextField id={id + "tag"} label={text.tag} hint={format(text.tagHint, { ocpp: terms.ocpp })} error={errors.tag} value={draft.tag}
          onChange={(tag) => change({ ...draft, tag })} />
      )}
      onSave={(next) => onSave({ tags: next })} />
  )
}

export function EVEntries({ evs, onSave }: { evs: EV[]; onSave: (changes: Changes) => Promise<SaveResult> }) {
  return (
    <Entries entries={evs} words={text.evs} blank={newEV} edit={editEV} order={evFields} describe={evSummary}
      read={(draft) => {
        const result = readEV(draft)
        return "ev" in result ? { entry: result.ev } : result
      }}
      fields={(id, draft, errors, change) => <EVFields id={id} draft={draft} errors={errors} onChange={change} />}
      onSave={(next) => onSave({ evs: next })} />
  )
}
