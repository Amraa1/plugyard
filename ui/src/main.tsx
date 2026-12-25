import { useLayoutEffect, useState } from "react"
import { createRoot } from "react-dom/client"
import { LayoutGrid, Monitor, Moon, PanelLeftClose, PanelLeftOpen, Sun, Terminal } from "lucide-react"
import logo from "../../logo.png"
import { Button } from "./button"
import { Inventory } from "./inventory"
import { ChargerArt } from "./charger-art"
import { connect } from "./session"
import "./style.css"

const version = document.querySelector<HTMLMetaElement>('meta[name="version"]')!.content
const themes = { light: Sun, system: Monitor, dark: Moon } as const
type Theme = keyof typeof themes

function ThemeSwitcher() {
  const [theme, setTheme] = useState<Theme>(() => {
    try {
      const saved = localStorage.getItem("theme")
      if (saved === "light" || saved === "dark") return saved
    } catch { /* Storage may be disabled. */ }
    return "system"
  })

  useLayoutEffect(() => {
    document.documentElement.dataset.theme = theme
    try {
      localStorage.setItem("theme", theme)
    } catch { /* Keep the selection for this page. */ }
  }, [theme])

  return (
    <div role="group" aria-label="Appearance" className="flex gap-0.5 rounded-lg border bg-[var(--panel)] p-0.5">
      {(Object.keys(themes) as Theme[]).map(name => {
        const Icon = themes[name]
        const label = "Use " + name + " theme"
        return (
          <Button key={name} title={label} aria-label={label} aria-pressed={theme === name}
            className="size-7 text-[var(--muted)] aria-pressed:bg-[var(--surface)] aria-pressed:text-[var(--ink)] aria-pressed:shadow-sm"
            onClick={() => setTheme(name)}>
            <Icon />
          </Button>
        )
      })}
    </div>
  )
}

function App({ connected }: { connected: boolean }) {
  const [collapsed, setCollapsed] = useState(false)
  const action = collapsed ? "Expand sidebar" : "Collapse sidebar"
  return (
    <div className="flex min-h-dvh">
      <aside className="hidden flex-col border-r bg-[var(--panel)] md:flex" data-collapsed={collapsed}>
        <div className="flex h-15 items-center gap-2.5 px-4">
          <img src={logo} alt="" className="size-8 rounded-lg" />
          {!collapsed && <span className="text-lg font-semibold tracking-tight">Plugyard</span>}
        </div>
        <nav className="flex-1 p-3">
          <Button asChild size="nav" className="active-link w-full">
            <a href="/" aria-current="page" aria-label="Overview" title="Overview">
              <LayoutGrid />{!collapsed && "Overview"}
            </a>
          </Button>
        </nav>
        <div className="flex items-center gap-2 border-t px-6 py-4 text-[var(--muted)]">
          <Terminal size={16} />
          {!collapsed && <code className="truncate text-xs" title={version}>{version}</code>}
        </div>
      </aside>
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-15 items-center gap-3 border-b px-5">
          <Button className="hidden md:flex" title={action} aria-label={action}
            aria-expanded={!collapsed} onClick={() => setCollapsed(!collapsed)}>
            {collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
          </Button>
          <img src={logo} alt="Plugyard" className="size-7 rounded-md md:hidden" />
          <span className="flex-1 text-sm font-medium md:border-l md:pl-4">Overview</span>
          <ThemeSwitcher />
        </header>
        <Inventory connected={connected}>
          <div className="flex flex-1 flex-col items-center justify-center px-5 pt-8 pb-20 text-center">
            <ChargerArt />
            <h1 className="mt-4 text-3xl font-semibold tracking-tight sm:text-4xl">Welcome to Plugyard</h1>
            <p className="mt-3 text-sm text-[var(--muted)] sm:text-base">{connected ? "Your local Web UI is ready." : "Run plugyard ui to open a connected tab."}</p>
            <div className="mt-6 flex items-center gap-2.5 rounded-full border bg-[var(--panel)] px-3.5 py-1.5">
              <span className="size-1.5 rounded-full bg-[var(--accent)] ring-4 ring-[var(--tint)]" />
              <code className="text-xs">{location.host}</code>
            </div>
            <code className="mt-5 text-xs text-[var(--muted)] md:hidden">{version}</code>
          </div>
        </Inventory>
      </div>
    </div>
  )
}

void connect().then(connected => {
  createRoot(document.getElementById("root")!).render(<App connected={connected} />)
})
