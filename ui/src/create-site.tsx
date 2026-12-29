import { useEffect, useRef, useState, type FormEvent, type ReactNode } from "react"
import { Plus, Trash2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { Field, FieldContent, FieldDescription, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import { errorText, ModelSelect, post, useModels, type Created } from "./create"
import type { Report } from "./lifecycle"
import { format, messages } from "./messages"
import { Notice } from "./notice"
import { Rich } from "./rich"
import { protocolName, terms } from "./terms"
import type { Preferences } from "./use-preferences"

const text = messages.site
const common = messages.create

type Group = { key: number; model: string; list: boolean; id: string; count: string; from: string; ids: string }
type Preview = { groups: { count: number; first: string[]; last: string }[]; total: number; errors: Record<string, string> }

const newGroup = (key: number, id = ""): Group => ({ key, model: "", list: false, id, count: "10", from: "1", ids: "" })

// A problem with a template comes in the simulator's own words.
function reasonText(reason: string) {
  if (Object.hasOwn(text.errors, reason)) return text.errors[reason as keyof typeof text.errors]
  return reason.includes(" ") ? reason[0].toUpperCase() + reason.slice(1) + "." : errorText(reason)
}

export function CreateSitePage({ defaults, other, files, onCreated, onCancel, onExpired }: {
  defaults?: Preferences; other: ReactNode; files: ReactNode; onCreated: (ref: string, report: Report) => void; onCancel: () => void; onExpired: () => void
}) {
  const [site, setSite] = useState({ name: "", csmsUrl: defaults?.csmsUrl ?? "", speed: "1", insecureSkipVerify: false })
  const [groups, setGroups] = useState([newGroup(1, "CP-{n:03}")])
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [preview, setPreview] = useState<Preview>()
  const [problem, setProblem] = useState<{ summary: ReactNode; detail?: string }>()
  const [advanced, setAdvanced] = useState(false)
  const [busy, setBusy] = useState(false)
  const sending = useRef(false)
  const nextKey = useRef(2)
  const { models, problem: modelsProblem } = useModels(onExpired)

  // The server expands the IDs, so they are exactly those it would create.
  useEffect(() => {
    const controller = new AbortController()
    const timer = setTimeout(async () => {
      try {
        const response = await post("/_ui/sites/preview", { groups }, controller.signal)
        const next = response.ok ? await response.json() : undefined
        if (!controller.signal.aborted) setPreview(next)
      } catch {
        if (!controller.signal.aborted) setPreview(undefined)
      }
    }, 150)
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [groups])

  function clear(...names: string[]) {
    setErrors((previous) => Object.fromEntries(Object.entries(previous).filter(([name]) => !names.includes(name))))
  }
  function editSite(change: Partial<typeof site>) {
    setSite((previous) => ({ ...previous, ...change }))
    clear(...Object.keys(change))
  }
  function editGroup(index: number, change: Partial<Group>) {
    setGroups((previous) => previous.map((group, i) => (i === index ? { ...group, ...change } : group)))
    clear(...Object.keys(change).map((name) => `groups.${index}.${name}`))
  }

  async function create(start: boolean) {
    // A state change shows only after a render, too late for a double click.
    if (sending.current) return
    sending.current = true
    setBusy(true)
    setProblem(undefined)
    try {
      const response = await post("/_ui/sites", { ...site, groups, start })
      if (response.status === 401 || response.status === 403) return onExpired()
      const body = await response.json()
      if (response.status === 422) {
        setErrors(body.errors)
        if (body.errors.speed) setAdvanced(true)
        requestAnimationFrame(() => document.querySelector<HTMLElement>("main [aria-invalid=true]")?.focus())
        return
      }
      if (!response.ok) {
        setProblem(body.kind === "fileExists"
          ? { summary: <Rich text={text.fileExists} values={{ path: <code className="break-all">{body.path}</code>, files }} /> }
          : body.kind === "conflict"
          ? { summary: format(text.conflict, { site: site.name.trim() }) }
          : { summary: text.failed, detail: body.message })
        return
      }
      const { result, site: name, ref, file, startError } = body as Created
      onCreated(ref, startError
        ? { ok: false, summary: format(common.notStarted, { site: name }), details: [startError, ...(file ? [file] : [])] }
        : { ok: true, summary: format(common[result], { site: name }), details: file ? [file] : [] })
    } catch {
      setProblem({ summary: text.unconfirmed })
    } finally {
      sending.current = false
      setBusy(false)
    }
  }

  // An empty field is only wrong once the form was sent.
  const errorOf = (name: string) => {
    const early = preview?.errors[name]
    return errors[name] ?? (early !== "required" ? early : undefined)
  }
  function row(name: string, label: string, hint: ReactNode, control: (props: object) => ReactNode, className?: string) {
    const error = errorOf(name)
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
  const plain = { autoComplete: "off", spellCheck: false }

  return (
    <div className="page">
      <h1>{messages.pages.site}</h1>
      <p className="text-sm text-muted-foreground">{format(text.intro, { csms: terms.csms })} {other}</p>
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
          <CardHeader><CardTitle><h2>{text.site}</h2></CardTitle></CardHeader>
          <CardContent>
            <FieldGroup>
              {row("name", text.name, <Rich text={text.nameHint} values={{ example: <code>plugyard site start -s Depot</code> }} />, (props) => (
                <Input {...props} {...plain} value={site.name} onChange={(event) => editSite({ name: event.target.value })} />
              ))}
              {row("csmsUrl", format(messages.preferences.url, { csms: terms.csms }),
                <Rich text={messages.preferences.urlHint} values={{ example: <code>{terms.exampleURL}</code> }} />, (props) => (
                  <Input {...props} {...plain} inputMode="url" value={site.csmsUrl} onChange={(event) => editSite({ csmsUrl: event.target.value })} />
                ))}
              {modelsProblem}
              <details open={advanced} onToggle={(event) => setAdvanced(event.currentTarget.open)}>
                <summary className="w-fit cursor-pointer text-sm font-medium">{common.advanced}</summary>
                <FieldGroup className="pt-5">
                  {row("speed", common.speed, common.speedHint, (props) => (
                    <Input {...props} {...plain} inputMode="decimal" value={site.speed} onChange={(event) => editSite({ speed: event.target.value })} />
                  ))}
                  <Field orientation="horizontal">
                    <Checkbox id="insecureSkipVerify" checked={site.insecureSkipVerify} aria-describedby="insecure-hint"
                      onCheckedChange={(on) => editSite({ insecureSkipVerify: on === true })} />
                    <FieldContent>
                      <FieldLabel htmlFor="insecureSkipVerify">{common.insecure}</FieldLabel>
                      <FieldDescription id="insecure-hint">{format(common.insecureHint, { csms: terms.csms })}</FieldDescription>
                    </FieldContent>
                  </Field>
                </FieldGroup>
              </details>
            </FieldGroup>
          </CardContent>
        </Card>
        {groups.map((group, index) => {
          const at = (name: string) => `groups.${index}.${name}`
          const title = format(text.group, { number: index + 1 })
          const shown = preview?.groups[index]
          const model = models.find((m) => m.id === group.model)
          return (
            <Card key={group.key} role="group" aria-label={title}>
              <CardHeader className="flex items-center justify-between">
                <CardTitle><h2>{title}</h2></CardTitle>
                {groups.length > 1 && (
                  <Button type="button" variant="ghost" size="icon-sm" title={format(text.remove, { number: index + 1 })}
                    aria-label={format(text.remove, { number: index + 1 })} onClick={() => {
                      setGroups((previous) => previous.filter((other) => other !== group))
                      // The errors of later groups would move to other fields.
                      setErrors((previous) => Object.fromEntries(Object.entries(previous).filter(([name]) => !name.startsWith("groups."))))
                      document.getElementById("add-group")?.focus()
                    }}><Trash2 /></Button>
                )}
              </CardHeader>
              <CardContent>
                <FieldGroup>
                  {row(at("model"), common.model, model ? format(common.modelProtocol, { protocol: protocolName(model.protocol) }) : common.modelHint, (props) => (
                    <ModelSelect {...props} models={models} preferred={defaults?.protocol} value={group.model}
                      onChange={(event) => editGroup(index, { model: event.target.value })} />
                  ))}
                  {row(at("list"), text.kind, "", (props) => (
                    <NativeSelect {...props} value={group.list ? "list" : "template"}
                      onChange={(event) => editGroup(index, { list: event.target.value === "list" })}>
                      <NativeSelectOption value="template">{text.template}</NativeSelectOption>
                      <NativeSelectOption value="list">{text.list}</NativeSelectOption>
                    </NativeSelect>
                  ))}
                  {group.list ? row(at("ids"), text.ids, text.idsHint, (props) => (
                    <textarea {...props} spellCheck={false} rows={3} value={group.ids} onChange={(event) => editGroup(index, { ids: event.target.value })}
                      className="w-full rounded-md border border-input bg-transparent px-3 py-2 font-mono text-sm outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-invalid:border-destructive" />
                  )) : (
                    <>
                      {row(at("id"), text.id, <Rich text={text.idHint} values={{ n: <code>{"{n}"}</code>, padded: <code>{"{n:03}"}</code> }} />, (props) => (
                        <Input {...props} {...plain} className="font-mono" value={group.id} onChange={(event) => editGroup(index, { id: event.target.value })} />
                      ))}
                      <div className="flex gap-4">
                        {row(at("count"), text.count, "", (props) => (
                          <Input {...props} {...plain} inputMode="numeric" value={group.count} onChange={(event) => editGroup(index, { count: event.target.value })} />
                        ))}
                        {row(at("from"), text.from, "", (props) => (
                          <Input {...props} {...plain} inputMode="numeric" value={group.from} onChange={(event) => editGroup(index, { from: event.target.value })} />
                        ))}
                      </div>
                    </>
                  )}
                  {!!shown?.count && (
                    <output className="block rounded-md border bg-muted px-3 py-2 text-sm break-all" aria-label={title}>
                      <span className="block text-muted-foreground">
                        {shown.count === 1 ? text.one : format(text.many, { count: shown.count })}
                      </span>
                      <code>{shown.last ? format(text.upTo, { first: shown.first.join(", "), last: shown.last }) : shown.first.join(", ")}</code>
                    </output>
                  )}
                </FieldGroup>
              </CardContent>
            </Card>
          )
        })}
        <div className="flex flex-wrap items-center gap-4">
          <Button type="button" id="add-group" variant="outline" size="sm" onClick={() => {
            const key = nextKey.current++
            setGroups((previous) => [...previous, newGroup(key)])
          }}><Plus data-icon="inline-start" />{text.add}</Button>
          <small role="status" className="text-muted-foreground">
            {preview && groups.length > 1 ? format(text.total, { count: preview.total }) : ""}
          </small>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button type="submit" value="start" aria-disabled={busy} className="aria-disabled:opacity-60">{busy ? common.working : common.start}</Button>
          <Button type="submit" value="save" variant="outline" aria-disabled={busy} className="aria-disabled:opacity-60">{common.save}</Button>
          <Button type="button" variant="ghost" onClick={onCancel}>{common.cancel}</Button>
        </div>
      </form>
    </div>
  )
}
