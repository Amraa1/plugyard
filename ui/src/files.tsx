import { useCallback, useEffect, useRef, useState, type FormEvent, type ReactNode } from "react"
import { CornerLeftUp, FileText, Folder, FolderOpen, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Field, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { post, type Created } from "./create"
import type { Report } from "./lifecycle"
import { format, messages } from "./messages"
import { Modal } from "./modal"
import { Rich } from "./rich"
import { managementRequest } from "./session"
import { terms } from "./terms"

const text = messages.files

type Project = { path: string; name: string; models: string[]; workspace: boolean; saved: boolean; problem?: string }
type Listing = { workspace: string; projects: Project[]; elsewhere: { site: string; path: string }[]; unfiled: string[] }
type FolderListing = { path: string; parent: string; folders: string[]; files: string[] }

// join adds a name to a folder, in the way of the computer the server runs on.
function join(folder: string, name: string) {
  const separator = folder.includes("\\") ? "\\" : "/"
  return folder.endsWith(separator) ? folder + name : folder + separator + name
}

function Browser({ start, onChoose, onClose, onExpired }: {
  start: string; onChoose: (path: string) => void; onClose: () => void; onExpired: () => void
}) {
  const [folder, setFolder] = useState<FolderListing>()
  const [problem, setProblem] = useState("")
  const list = useRef<HTMLUListElement>(null)
  const visit = useCallback(async (path: string) => {
    try {
      const response = await post("/_ui/files/browse", { path })
      if (response.status === 401 || response.status === 403) return onExpired()
      const body = await response.json()
      if (!response.ok) return setProblem(body.message)
      setProblem("")
      setFolder(body)
      // The button that was used is gone, so stay in the list.
      requestAnimationFrame(() => list.current?.querySelector("button")?.focus())
    } catch {
      setProblem(text.unreachable)
    }
  }, [onExpired])
  useEffect(() => void visit(start), [visit, start])

  const row = (key: string, icon: ReactNode, name: string, run: () => void) => (
    <li key={key}>
      <Button type="button" variant="ghost" className="w-full justify-start font-normal" onClick={run}>
        {icon}<span className="truncate">{name}</span>
      </Button>
    </li>
  )
  return (
    <Modal label={text.browse} className="confirm" onClose={onClose}>
      <div className="flex flex-col gap-4 p-5 text-sm">
        <div className="flex items-start gap-3">
          <div className="min-w-0 flex-1">
            <h2 className="text-lg font-semibold tracking-tight">{text.browse}</h2>
            <code className="block text-xs break-all text-muted-foreground">{folder?.path}</code>
          </div>
          <Button type="button" variant="ghost" size="icon-sm" title={messages.create.cancel} aria-label={messages.create.cancel} onClick={onClose}><X /></Button>
        </div>
        {problem && <p role="alert" className="break-words text-destructive">{problem}</p>}
        <ul ref={list} className="max-h-80 overflow-y-auto">
          {folder?.parent && row("..", <CornerLeftUp />, text.up, () => void visit(folder.parent))}
          {folder?.folders.map((name) => row("folder-" + name, <Folder />, name, () => void visit(join(folder.path, name))))}
          {folder?.files.map((name) => row("file-" + name, <FileText />, name, () => onChoose(join(folder.path, name))))}
        </ul>
        {folder && !folder.files.length && <p className="text-muted-foreground">{text.noFiles}</p>}
      </div>
    </Modal>
  )
}

function Row({ title, path, tags = [], children, note }: {
  title: string; path?: string; tags?: string[]; children: ReactNode; note?: ReactNode
}) {
  return (
    <li className="flex flex-wrap items-center gap-x-4 gap-y-2 border-t py-3 first:border-t-0 first:pt-0 last:pb-0" aria-label={title}>
      <div className="min-w-0 flex-1 basis-72">
        <p className="flex flex-wrap items-center gap-2 font-medium">
          {title}
          {tags.map((tag) => <span key={tag} className="rounded-full border px-2 py-0.5 text-xs font-normal text-muted-foreground">{tag}</span>)}
        </p>
        {path && <code className="block text-xs break-all text-muted-foreground">{path}</code>}
        {note}
      </div>
      <div className="flex flex-wrap gap-2">{children}</div>
    </li>
  )
}

export function FilesPage({ preferences, setReport, refresh, onExpired }: {
  preferences: ReactNode; setReport: (report?: Report) => void; refresh: () => Promise<unknown>; onExpired: () => void
}) {
  const [listing, setListing] = useState<Listing>()
  const [failed, setFailed] = useState("")
  const [path, setPath] = useState("")
  const [error, setError] = useState("")
  const [browsing, setBrowsing] = useState(false)
  const [busy, setBusy] = useState(false)
  const sending = useRef(false)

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
    const saved = await run<{ file: string }>("save", { site }, refuse)
    if (!saved) return
    setReport({ ok: true, summary: format(text.saved, { site }), details: [saved.file] })
    await read()
  }

  const reveal = (path: string, label: string) => (
    <Button type="button" variant="outline" size="sm" aria-disabled={busy} aria-label={label}
      onClick={() => void run("reveal", { path }, refuse)}><FolderOpen data-icon="inline-start" />{text.openFolder}</Button>
  )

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
              {!listing.projects.length && !listing.elsewhere.length && !listing.unfiled.length && (
                <p className="text-sm text-muted-foreground">{text.empty}</p>
              )}
              <ul>
                {listing.projects.map((project) => (
                  <Row key={project.path} title={project.name} path={project.path}
                    tags={[project.workspace ? "" : text.outside, project.saved ? text.inUse : ""].filter(Boolean)}
                    note={(
                      <div id={"project-" + project.path} tabIndex={-1} className="text-xs break-words text-muted-foreground outline-none">
                        {project.models.length > 0 && format(text.models, { models: project.models.map((model) => model.split(/[\\/]/).pop()).join(", ") })}
                        {project.problem && <p className="whitespace-pre-wrap text-warning">{project.problem}</p>}
                      </div>
                    )}>
                    {!project.saved && !project.problem && (
                      <>
                        <Button type="button" size="sm" aria-disabled={busy} onClick={() => void add(project, true)}>{text.start}</Button>
                        <Button type="button" variant="outline" size="sm" aria-disabled={busy} onClick={() => void add(project, false)}>{text.add}</Button>
                      </>
                    )}
                    {!project.workspace && (
                      <Button type="button" variant="outline" size="sm" aria-disabled={busy} onClick={() => void copy(project)}>{text.import}</Button>
                    )}
                    {reveal(project.path, format(text.openFolderOf, { site: project.name }))}
                  </Row>
                ))}
                {listing.elsewhere.map(({ site, path }) => (
                  <Row key={path + site} title={site} path={path} tags={[text.outside, text.inUse]}>
                    <Button type="button" variant="outline" size="sm" aria-disabled={busy}
                      onClick={() => void run("open", { path }, refuse).then((opened) => opened && read())}>{text.use}</Button>
                  </Row>
                ))}
                {listing.unfiled.map((site) => (
                  <Row key={site} title={site} tags={[text.inUse]} note={<p className="text-xs text-muted-foreground">{text.unfiled}</p>}>
                    <Button type="button" variant="outline" size="sm" aria-disabled={busy} onClick={() => void save(site)}>{text.save}</Button>
                  </Row>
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
      {browsing && (
        <Browser start="" onClose={() => setBrowsing(false)} onExpired={onExpired} onChoose={(chosen) => {
          setBrowsing(false)
          setPath(chosen)
          void open(chosen)
        }} />
      )}
    </div>
  )
}
