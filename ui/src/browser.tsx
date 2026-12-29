import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import { CornerLeftUp, FileText, Folder, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { post } from "./create"
import { messages } from "./messages"
import { Modal } from "./modal"

const text = messages.files

type FolderListing = { path: string; parent: string; folders: string[]; files: string[] }

// join adds a name to a folder, in the way of the computer the server runs on.
function join(folder: string, name: string) {
  const separator = folder.includes("\\") ? "\\" : "/"
  return folder.endsWith(separator) ? folder + name : folder + separator + name
}

// FileBrowser chooses a file or a folder on the computer that the server runs on.
export function FileBrowser({ pick, onChoose, onClose, onExpired }: {
  pick: "site" | "model" | "scenario" | "folder"; onChoose: (path: string) => void; onClose: () => void; onExpired: () => void
}) {
  const [folder, setFolder] = useState<FolderListing>()
  const [problem, setProblem] = useState("")
  const list = useRef<HTMLUListElement>(null)
  const visit = useCallback(async (path: string) => {
    try {
      const response = await post("/_ui/files/browse", { path, models: pick === "model" })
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
  }, [onExpired, pick])
  useEffect(() => void visit(""), [visit])

  const row = (key: string, icon: ReactNode, name: string, run: () => void) => (
    <li key={key}>
      <Button type="button" variant="ghost" className="w-full justify-start font-normal" onClick={run}>
        {icon}<span className="truncate">{name}</span>
      </Button>
    </li>
  )
  return (
    <Modal label={text.pick[pick]} className="confirm" onClose={onClose}>
      <div className="flex flex-col gap-4 p-5 text-sm">
        <div className="flex items-start gap-3">
          <div className="min-w-0 flex-1">
            <h2 className="text-lg font-semibold tracking-tight">{text.pick[pick]}</h2>
            <code className="block text-xs break-all text-muted-foreground">{folder?.path}</code>
          </div>
          <Button type="button" variant="ghost" size="icon-sm" title={messages.create.cancel} aria-label={messages.create.cancel} onClick={onClose}><X /></Button>
        </div>
        {problem && <p role="alert" className="break-words text-destructive">{problem}</p>}
        <ul ref={list} className="max-h-80 overflow-y-auto">
          {folder?.parent && row("..", <CornerLeftUp />, text.up, () => void visit(folder.parent))}
          {folder?.folders.map((name) => row("folder-" + name, <Folder />, name, () => void visit(join(folder.path, name))))}
          {pick !== "folder" && folder?.files.map((name) => row("file-" + name, <FileText />, name, () => onChoose(join(folder.path, name))))}
        </ul>
        {pick !== "folder" && folder && !folder.files.length && <p className="text-muted-foreground">{text.noFiles}</p>}
        {pick === "folder" && folder && <Button type="button" className="self-start" onClick={() => onChoose(folder.path)}>{text.useFolder}</Button>}
      </div>
    </Modal>
  )
}

// FileRow is one file with its actions.
export function FileRow({ title, path, tags = [], children, note }: {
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
