import { lazy, Suspense, useCallback, useEffect, useRef, useState, type FormEvent, type ReactNode } from "react"
import { FolderOpen } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Field, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Apply } from "./apply"
import { FileBrowser, FileRow } from "./browser"
import { post, type Created } from "./create"
import { drafts } from "./drafts"
import type { Site } from "./inventory"
import type { Report } from "./lifecycle"
import { format, messages } from "./messages"
import { Rich } from "./rich"
import { managementRequest } from "./session"
import { terms } from "./terms"

const text = messages.files
const Editor = lazy(() => import("./editor"))

type Project = { path: string; name: string; models: string[]; workspace: boolean; saved: boolean; pending?: boolean; problem?: string }
type Recovery = { site: string; path?: string; down?: boolean; passwords?: number }
type Listing = { workspace: string; projects: Project[]; elsewhere: { site: string; path: string }[]; recover: Recovery[] }
export function FilesPage({ sites, preferences, setReport, refresh, onExpired }: {
  sites: Site[]; preferences: ReactNode; setReport: (report?: Report) => void; refresh: () => Promise<unknown>; onExpired: () => void
}) {
  const [listing, setListing] = useState<Listing>()
  const [failed, setFailed] = useState("")
  const [path, setPath] = useState("")
  const [error, setError] = useState("")
  const [browsing, setBrowsing] = useState(false)
  const [busy, setBusy] = useState(false)
  const sending = useRef(false)
  const [editing, setEditing] = useState<Project>()
  const [applying, setApplying] = useState<Project>()
  const [finding, setFinding] = useState("")

  const read = useCallback(async () => {
    try {
      const response = await managementRequest("/_ui/files")
      if (response.status === 401 || response.status === 403) return onExpired()
      const body = await response.json()
      if (!response.ok) return setFailed(body.message)
      setListing(body)
      setFailed("")
    } catch {
      setFailed(text.unreachable)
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
      const response = await post("/_ui/files/" + route, body)
      if (response.status === 401 || response.status === 403) return onExpired()
      const answer = await response.json()
      if (!response.ok) return explain(answer.message ?? text.nameTaken)
      return answer as T
    } catch {
      explain(text.unreachable)
    } finally {
      sending.current = false
      setBusy(false)
    }
  }
  const refuse = (message: string) => setReport({ ok: false, summary: text.failed, details: [message] })

  async function open(chosen: string) {
    setError("")
    if (!chosen.trim()) return setError(messages.create.errors.required)
    const project = await run<Project>("open", { path: chosen }, setError)
    if (!project) return
    setPath("")
    await read()
    document.getElementById("project-" + project.path)?.focus()
  }
  async function add({ path }: Project, start: boolean) {
    const added = await run<Created>("add", { path, start }, refuse)
    if (!added) return
    setReport(added.startError
      ? { ok: false, summary: format(messages.create.notStarted, { site: added.site }), details: [added.startError] }
      : { ok: true, summary: format(messages.create[added.result], { site: added.site }), details: [] })
    await Promise.all([read(), refresh()])
  }
  async function copy({ path, name }: Project) {
    const copied = await run<Project>("import", { path }, refuse)
    if (!copied) return
    setReport({ ok: true, summary: format(text.imported, { site: name }), details: [copied.path] })
    await read()
  }
  async function save(site: string) {
    const saved = await run<{ file: string; passwordVariable?: string; variables?: string[] }>("save", { site }, refuse)
    if (!saved) return
    const password = saved.passwordVariable ? [format(text.setPassword, { variable: saved.passwordVariable })] : []
    const secrets = saved.variables ? [format(text.setSecrets, { variables: saved.variables.join(", ") })] : []
    setReport({ ok: true, summary: format(text.saved, { site }), details: [saved.file, ...password, ...secrets] })
    await read()
  }
  async function relink(site: string, path: string) {
    const found = await run<Project>("relink", { site, path }, refuse)
    if (!found) return
    setReport({ ok: true, summary: format(found.pending ? text.foundPending : text.found, { site }), details: [found.path] })
    await read()
    document.getElementById("project-" + found.path)?.focus()
  }

  const reveal = (path: string, label: string) => (
    <Button type="button" variant="outline" size="sm" aria-disabled={busy} aria-label={label}
      onClick={() => void run("reveal", { path }, refuse)}><FolderOpen data-icon="inline-start" />{text.openFolder}</Button>
  )

  if (editing) {
    return (
      <Suspense>
        <Editor path={editing.path} title={editing.name} saved={editing.saved} setReport={setReport} onExpired={onExpired} onClose={() => {
          setEditing(undefined)
          void read().then(() => document.getElementById("project-" + editing.path)?.focus())
        }} />
      </Suspense>
    )
  }
  return (
    <div className="page">
      <h1>{messages.pages.files}</h1>
      <p className="text-sm text-muted-foreground"><Rich text={text.intro} values={{ command: <code>{terms.siteUp} -f</code> }} /></p>
      {failed && (
        <div role="alert" className="flex items-center gap-3 text-sm text-destructive">
          <span className="min-w-0 break-words">{failed}</span>
          <Button type="button" variant="outline" size="sm" onClick={() => void read()}>{messages.shell.retry}</Button>
        </div>
      )}
      {listing && (
        <>
          <Card>
            <CardHeader>
              <CardTitle><h2>{text.workspace}</h2></CardTitle>
              <CardDescription>{text.workspaceHint} {preferences}</CardDescription>
            </CardHeader>
            <CardContent className="flex flex-wrap items-center gap-4">
              <code className="min-w-0 flex-1 basis-72 text-sm break-all">{listing.workspace}</code>
              {reveal("", text.openWorkspace)}
            </CardContent>
          </Card>
          <Card>
            <CardHeader><CardTitle><h2>{text.sites}</h2></CardTitle></CardHeader>
            <CardContent>
              {!listing.projects.length && !listing.elsewhere.length && !listing.recover.length && (
                <p className="text-sm text-muted-foreground">{text.empty}</p>
              )}
              <ul>
                {listing.projects.map((project) => (
                  <FileRow key={project.path} title={project.name} path={project.path}
                    tags={[project.workspace ? "" : text.outside, project.saved ? text.inUse : "", project.pending ? text.pending : "", drafts.has(project.path) ? messages.editor.dirty : ""].filter(Boolean)}
                    note={(
                      <div id={"project-" + project.path} tabIndex={-1} className="text-xs break-words text-muted-foreground outline-none">
                        {project.models.length > 0 && format(text.models, { models: project.models.map((model) => model.split(/[\\/]/).pop()).join(", ") })}
                        {project.problem && <p className="whitespace-pre-wrap text-warning">{project.problem}</p>}
                      </div>
                    )}>
                    {(project.saved || project.pending) && !project.problem && (
                      <Button type="button" variant={project.pending ? "default" : "outline"} size="sm" aria-label={format(text.applyOf, { site: project.name })} onClick={() => {
                        setReport(undefined)
                        setApplying(project)
                      }}>{text.apply}</Button>
                    )}
                    {!project.saved && !project.pending && !project.problem && (
                      <>
                        <Button type="button" size="sm" aria-disabled={busy} onClick={() => void add(project, true)}>{text.start}</Button>
                        <Button type="button" variant="outline" size="sm" aria-disabled={busy} onClick={() => void add(project, false)}>{text.add}</Button>
                      </>
                    )}
                    <Button type="button" variant="outline" size="sm" aria-label={format(text.editOf, { site: project.name })} onClick={() => {
                      setReport(undefined)
                      setEditing(project)
                    }}>{text.edit}</Button>
                    {!project.workspace && (
                      <Button type="button" variant="outline" size="sm" aria-disabled={busy} onClick={() => void copy(project)}>{text.import}</Button>
                    )}
                    {reveal(project.path, format(text.openFolderOf, { site: project.name }))}
                  </FileRow>
                ))}
                {listing.elsewhere.map(({ site, path }) => (
                  <FileRow key={path + site} title={site} path={path} tags={[text.outside, text.inUse]}>
                    <Button type="button" variant="outline" size="sm" aria-disabled={busy}
                      onClick={() => void run("open", { path }, refuse).then((opened) => opened && read())}>{text.use}</Button>
                  </FileRow>
                ))}
                {listing.recover.map(({ site, path, down, passwords = 0 }) => (
                  <FileRow key={site} title={site} path={path} tags={[path ? text.missing : "", down ? "" : text.inUse].filter(Boolean)} note={(
                    <div className="flex flex-col gap-1 text-xs text-muted-foreground">
                      <p>{path ? (down ? text.goneDown : text.gone) : (down ? text.unfiledDown : text.unfiled)}</p>
                      {passwords > 0 && <p className="text-warning">{passwords === 1 ? text.passwordOne : format(text.passwordMany, { count: passwords })}</p>}
                      {path && <p>{text.rewriteHint}</p>}
                    </div>
                  )}>
                    {path && (
                      <Button type="button" size="sm" aria-label={format(text.findOf, { site })} onClick={() => {
                        setReport(undefined)
                        setFinding(site)
                      }}>{text.find}</Button>
                    )}
                    <Button type="button" variant="outline" size="sm" aria-disabled={busy} aria-label={path ? format(text.rewriteOf, { site }) : undefined}
                      onClick={() => void save(site)}>{path ? text.rewrite : text.save}</Button>
                  </FileRow>
                ))}
              </ul>
            </CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle><h2>{text.other}</h2></CardTitle>
              <CardDescription>{text.otherHint}</CardDescription>
            </CardHeader>
            <CardContent>
              <form noValidate onSubmit={(event: FormEvent) => {
                event.preventDefault()
                void open(path)
              }}>
                <Field data-invalid={!!error}>
                  <FieldLabel htmlFor="path">{text.path}</FieldLabel>
                  <div className="flex flex-wrap gap-2">
                    <Input id="path" autoComplete="off" spellCheck={false} className="min-w-0 flex-1 basis-64 font-mono" value={path}
                      aria-invalid={!!error} aria-describedby={(error ? "path-error " : "") + "path-hint"}
                      onChange={(event) => {
                        setPath(event.target.value)
                        setError("")
                      }} />
                    <Button type="button" variant="outline" onClick={() => setBrowsing(true)}>{text.browseAction}</Button>
                    <Button type="submit" aria-disabled={busy}>{text.open}</Button>
                  </div>
                  {error && <FieldError id="path-error" className="whitespace-pre-wrap">{error}</FieldError>}
                  <FieldDescription id="path-hint">{text.pathHint}</FieldDescription>
                </Field>
              </form>
            </CardContent>
          </Card>
        </>
      )}
      {applying && (
        <Apply path={applying.path} sites={sites} onExpired={onExpired} onClose={() => {
          setApplying(undefined)
          void read() // It may have changed since the list was read.
        }} onDone={(report) => {
          setApplying(undefined)
          setReport(report)
          void Promise.all([read(), refresh()])
        }} />
      )}
      {finding && (
        <FileBrowser pick="site" onClose={() => setFinding("")} onExpired={onExpired} onChoose={(chosen) => {
          setFinding("")
          void relink(finding, chosen)
        }} />
      )}
      {browsing && (
        <FileBrowser pick="site" onClose={() => setBrowsing(false)} onExpired={onExpired} onChoose={(chosen) => {
          setBrowsing(false)
          setPath(chosen)
          void open(chosen)
        }} />
      )}
    </div>
  )
}
