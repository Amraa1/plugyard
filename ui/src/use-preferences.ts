import { useCallback, useLayoutEffect, useRef, useState } from "react"
import { managementRequest } from "./session"
import type { EV, Tag } from "./simulation"

export type Preferences = {
  theme: "light" | "system" | "dark"
  sidebar: "expanded" | "collapsed"
  port: number
  csmsUrl: string
  protocol: string
  chargerView: "table" | "cards"
  guide: "offered" | "dismissed"
  tags: Tag[]
  evs: EV[]
  workspace: string
}
// Choices that show at once, without a Save button.
type Choices = Partial<Pick<Preferences, "theme" | "sidebar" | "chargerView" | "guide">>
export type Snapshot = {
  values: Preferences
  revision: number
  damaged: boolean
  server: { port: number; preferredPort: number }
}
// A null restores the default. The server validates the rest, so a port that
// is not a number is sent as typed.
export type Changes = { [Name in keyof Preferences]?: string | number | null | Tag[] | EV[] }
export type SaveResult = "saved" | "failed" | { errors: Partial<Record<keyof Preferences, string>> }

const path = "/_ui/preferences"

// The file on the server decides. This copy only avoids a flash of the wrong
// theme while the page loads.
const cacheKey = "theme"
function cachedTheme() {
  try {
    const saved = localStorage.getItem(cacheKey)
    if (saved === "light" || saved === "dark") return saved
  } catch { /* Storage may be disabled. */ }
  return "system"
}

function showTheme(theme: Preferences["theme"]) {
  document.documentElement.dataset.theme = theme
}

export function showCachedTheme() {
  showTheme(cachedTheme())
}

export async function loadPreferences(): Promise<Snapshot | undefined> {
  try {
    const response = await managementRequest(path)
    if (response.ok) return await response.json()
  } catch { /* The caller offers another try. */ }
}

export function usePreferences(connected: boolean, initial: Snapshot | undefined, onExpired: () => void) {
  const [snapshot, setSnapshot] = useState(initial)
  const [chosen, setChosen] = useState<Choices>({})
  const [problem, setProblem] = useState<"read" | "save" | undefined>(connected && !initial ? "read" : undefined)
  const choices = useRef(0)
  const lastSave = useRef<Promise<unknown>>(Promise.resolve())

  const accept = useCallback((next: Snapshot) => {
    setSnapshot((previous) => (previous && previous.revision > next.revision ? previous : next))
    setProblem((previous) => (previous === "read" ? undefined : previous))
  }, [])

  // save waits for earlier saves, so the last choice made is the last written.
  function save(changes: Changes) {
    const result = lastSave.current.then(() => send(changes))
    lastSave.current = result
    return result
  }

  async function send(changes: Changes): Promise<SaveResult> {
    try {
      const response = await managementRequest(path, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(changes),
      })
      if (response.status === 401 || response.status === 403) {
        onExpired()
        return "failed"
      }
      if (response.status === 422) return await response.json()
      if (!response.ok) throw Error()
      accept(await response.json())
      setProblem(undefined)
      return "saved"
    } catch {
      setProblem("save")
      return "failed"
    }
  }

  // choose shows a choice at once and saves it. Without a session it lasts as
  // long as the page.
  async function choose(changes: Choices) {
    setChosen((previous) => ({ ...previous, ...changes }))
    if (!connected) return
    const choice = ++choices.current
    await save(changes)
    if (choice === choices.current) setChosen({})
  }

  async function retry() {
    const next = await loadPreferences()
    if (next) accept(next)
  }

  const theme = chosen.theme ?? snapshot?.values.theme ?? cachedTheme()
  const sidebar = chosen.sidebar ?? snapshot?.values.sidebar ?? "expanded"
  const chargerView = chosen.chargerView ?? snapshot?.values.chargerView ?? "table"
  useLayoutEffect(() => {
    showTheme(theme)
    try {
      localStorage.setItem(cacheKey, theme)
    } catch { /* The server still has the choice. */ }
  }, [theme])

  const guide = chosen.guide ?? snapshot?.values.guide ?? "dismissed"
  return { snapshot, theme, sidebar, chargerView, guide, problem, accept, save, choose, retry }
}
export type PreferencesState = ReturnType<typeof usePreferences>
