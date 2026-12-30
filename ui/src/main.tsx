import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import { createRoot } from "react-dom/client"
import {
  Boxes, CircleHelp, EvCharger, FolderOpen, LayoutGrid, Menu, Monitor, Moon, PanelLeftClose, PanelLeftOpen, Plus, Route, ScrollText, Search, SlidersHorizontal, Sun, Terminal, Timer, X,
} from "lucide-react"
import logo from "../../logo.png"
import { Button } from "@/components/ui/button"
import { useActivity } from "./activity"
import { ChargerArt } from "./charger-art"
import { ChargersPage, useChargerList } from "./chargers"
import { CreatePage, type Values } from "./create"
import { CreateSitePage } from "./create-site"
import { ChargerPage } from "./details"
import { FilesPage } from "./files"
import { Guide, noGuide, type GuideState } from "./guide"
import { Help } from "./help"
import { Inventory, useInventory } from "./inventory"
import { ReportNotice, useLifecycle } from "./lifecycle"
import { useLive } from "./live"
import { LogsPage } from "./logs"
import { format, messages } from "./messages"
import { ModelsPage } from "./models"
import { Notice } from "./notice"
import { Palette, shortcut, usePalette } from "./palette"
import { PreferencesPage } from "./preferences"
import { Rich } from "./rich"
import { PageLink, usePage, type Address } from "./router"
import { connect } from "./session"
import { ScenariosPage } from "./scenarios"
import { Sheet } from "./sheet"
import { Saved } from "./simulation"
import { terms } from "./terms"
import {
  loadPreferences, showCachedTheme, usePreferences, type Preferences, type Snapshot,
} from "./use-preferences"
import "./style.css"

const version = document.querySelector<HTMLMetaElement>('meta[name="version"]')!.content
const text = messages.shell
const themes = [
  ["light", Sun, text.useLight],
  ["system", Monitor, text.useSystem],
  ["dark", Moon, text.useDark],
] as const
const pages = [
  ["overview", LayoutGrid],
  ["chargers", EvCharger],
  ["logs", ScrollText],
  ["models", Boxes],
  ["scenarios", Timer],
  ["files", FolderOpen],
  ["preferences", SlidersHorizontal],
  ["help", CircleHelp],
] as const

function ThemeSwitcher({ theme, onChange }: { theme: string; onChange: (theme: Preferences["theme"]) => void }) {
  return (
    <div role="group" aria-label={text.appearance} className="flex gap-0.5 rounded-lg border bg-muted p-0.5">
      {themes.map(([name, Icon, label]) => (
        <Button key={name} variant="ghost" size="icon-sm" title={label} aria-label={label} aria-pressed={theme === name}
          className="size-7 text-muted-foreground aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-sm"
          onClick={() => onChange(name)}>
          <Icon />
        </Button>
      ))}
    </div>
  )
}

function Brand({ collapsed }: { collapsed?: boolean }) {
  return (
    <>
      <img src={logo} alt="" className="size-8 rounded-lg" />
      {!collapsed && <span className="flex-1 text-lg font-semibold tracking-tight">{terms.product}</span>}
    </>
  )
}

function Navigation({ page: address, navigate, collapsed }: {
  page: Address; navigate: (page: Address) => void; collapsed?: boolean
}) {
  // A charger belongs to the list that leads to it.
  const page = typeof address === "string" ? address : "chargers"
  return (
    <>
      <nav aria-label={text.navigation} className="grid flex-1 content-start gap-1 p-3">
        {pages.map(([name, Icon]) => (
          <Button key={name} asChild variant="ghost" className={"w-full justify-start gap-3 px-3" + (page === name ? " active-link" : "")}>
            <PageLink page={name} navigate={navigate} aria-current={address === name ? "page" : undefined}
              aria-label={messages.pages[name]} title={messages.pages[name]}>
              <Icon />{!collapsed && messages.pages[name]}
            </PageLink>
          </Button>
        ))}
      </nav>
      <div className="flex items-center gap-2 border-t px-6 py-4 text-muted-foreground">
        <Terminal size={16} className="shrink-0" />
        {!collapsed && <code className="truncate text-xs" title={version}>{version}</code>}
      </div>
    </>
  )
}

function Reconnect() {
  return (
    <Rich text={format(messages.welcome.reconnect, { product: terms.product, command: "{command}" })} values={{ command: <code className="whitespace-nowrap">{terms.ui}</code> }} />
  )
}

function Disconnected({ expired }: { expired: boolean }) {
  return (
    <div className="flex flex-1 flex-col items-center justify-center px-5 pt-8 pb-20 text-center">
      <ChargerArt />
      <h1 className="mt-4 text-3xl font-semibold tracking-tight">{expired ? messages.welcome.expired : messages.welcome.disconnected}</h1>
      <p className="mt-3 max-w-lg text-sm text-muted-foreground sm:text-base"><Reconnect /></p>
    </div>
  )
}

function Welcome({ navigate }: { navigate: (to: Address) => void }) {
  return (
    <div className="flex flex-1 flex-col items-center justify-center px-5 pt-8 pb-20 text-center">
      <ChargerArt />
      <h1 className="mt-4 text-3xl font-semibold tracking-tight sm:text-4xl">
        {format(messages.welcome.heading, { product: terms.product })}
      </h1>
      <p className="mt-3 max-w-lg text-sm text-muted-foreground sm:text-base">
        {format(messages.welcome.about, terms)}
      </p>
      <Button asChild className="mt-6"><PageLink page="guide" navigate={navigate}><Route />{messages.guide.open}</PageLink></Button>
      <div className="mt-6 flex items-center gap-2.5 rounded-full border bg-muted px-3.5 py-1.5">
        <span className="size-1.5 rounded-full bg-primary ring-4 ring-tint" />
        <code className="text-xs">{location.host}</code>
      </div>
      <code className="mt-5 text-xs text-muted-foreground md:hidden">{version}</code>
    </div>
  )
}

function Quit() {
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => heading.current?.focus(), [])
  return (
    <main className="flex min-h-dvh flex-col items-center justify-center px-5 pb-20 text-center">
      <ChargerArt />
      <h1 ref={heading} tabIndex={-1} className="mt-4 text-3xl font-semibold tracking-tight outline-none">{text.quit}</h1>
      <p className="mt-3 max-w-lg text-sm text-muted-foreground sm:text-base">
        <Rich text={format(text.quitNext, { product: terms.product, command: "{command}" })} values={{ command: <code>{terms.ui}</code> }} />
      </p>
    </main>
  )
}

function App({ connected, initial }: { connected: boolean; initial?: Snapshot }) {
  const { address: page, navigate } = usePage()
  const [menu, setMenu] = useState(false)
  const [expired, setExpired] = useState(false)
  const [quit, setQuit] = useState(false)
  const [portNotice, setPortNotice] = useState(true)
  const [damageNotice, setDamageNotice] = useState(true)
  const expire = useCallback(() => setExpired(true), [])
  const preferences = usePreferences(connected, initial, expire)
  const inventory = useInventory(connected, expire)
  const activity = useActivity(connected && !expired && !quit, expire)
  const list = useChargerList()
  const palette = usePalette(connected && !expired)
  const lifecycle = useLifecycle({
    sites: inventory.snapshot?.sites ?? [], refresh: inventory.refresh, expire, setReport: inventory.setReport,
  })
  useLive(connected && !expired && !quit, {
    onEvent(event, data) {
      if (event === "preferences") preferences.accept(data as Snapshot)
      else inventory.receive(event, data)
    },
    onLost: inventory.lost,
    onExpired: expire,
  })

  const [guide, setGuide] = useState<GuideState>(noGuide)
  // The settings that the form corrects, and the page that they came from.
  const [correcting, setCorrecting] = useState<{ values: Values; back: Address }>()
  const correct = (values: Values) => {
    setCorrecting({ values, back: page })
    navigate("create")
  }
  // Creating belongs to the guide only while that page is open.
  useEffect(() => {
    if (page === "create") return
    setGuide((previous) => (previous.creating ? { ...previous, creating: undefined } : previous))
    setCorrecting(undefined)
  }, [page])

  const title = typeof page === "string" ? messages.pages[page] : format(messages.details.title, page)
  useEffect(() => {
    document.title = format(text.title, { page: title, product: terms.product })
  }, [title])

  const { snapshot, problem } = preferences
  const collapsed = preferences.sidebar === "collapsed"
  const toggle = collapsed ? text.expand : text.collapse
  const dismiss = (close: () => void) => (
    <Button variant="ghost" size="icon-sm" title={text.dismiss} aria-label={text.dismiss} onClick={() => {
      close()
      document.getElementById("content")!.focus()
    }}><X /></Button>
  )

  // Without a session no page has anything to show, so there is no menu either.
  const usable = connected && !expired
  let content: ReactNode
  if (page === "help") content = <Help version={version} navigate={usable ? navigate : undefined} />
  else if (!connected) content = <Disconnected expired={false} />
  else if (page === "preferences") {
    // Stays after the session expires, so unsaved edits can still be copied.
    content = snapshot
      ? <PreferencesPage state={preferences} saved={snapshot.values} onQuit={() => setQuit(true)} onExpired={expire} />
      : <div className="page"><h1>{title}</h1></div>
  } else if (page === "create") {
    content = (
      <CreatePage defaults={snapshot?.values} corrected={correcting?.values} guided={guide.creating}
        onExpired={expire} onCancel={() => navigate(correcting?.back ?? (guide.creating ? "guide" : "overview"))}
        other={!guide.creating && !correcting && (
          <>{messages.site.several} <PageLink page="site" navigate={navigate} className="underline underline-offset-2">{messages.pages.site}</PageLink></>
        )}
        onCreated={(ref, report, site) => {
          inventory.select(ref)
          inventory.setReport(report)
          void inventory.refresh()
          // A standalone charger has a site of its own name.
          const made = { site, id: site }
          if (guide.creating || (correcting && guide.charger?.site === correcting.values.id)) setGuide({ charger: made })
          navigate(guide.creating || correcting?.back === "guide" ? "guide" : typeof correcting?.back === "object" ? made : correcting?.back ?? "overview")
        }} />
    )
  } else if (expired) content = <Disconnected expired />
  else if (typeof page === "object") {
    content = <ChargerPage key={title} charger={page} state={inventory} onCorrect={correct} navigate={navigate} />
  } else if (page === "site") {
    content = (
      <CreateSitePage defaults={snapshot?.values} files={<PageLink page="files" navigate={navigate} className="underline underline-offset-2">{messages.pages.files}</PageLink>} onExpired={expire} onCancel={() => navigate("overview")}
        other={<>{messages.site.single} <PageLink page="create" navigate={navigate} className="underline underline-offset-2">{messages.pages.create}</PageLink></>}
        onCreated={(ref, report) => {
          inventory.select(ref)
          inventory.setReport(report)
          void inventory.refresh()
          navigate("overview")
        }} />
    )
  } else if (page === "guide") {
    content = (
      <Guide state={inventory} guide={guide} setGuide={setGuide} failures={activity.activity?.failures ?? []} onCorrect={correct} navigate={navigate}
        onDismiss={() => {
          if (preferences.guide !== "dismissed") void preferences.choose({ guide: "dismissed" })
        }} />
    )
  } else if (page === "models") content = <ModelsPage onExpired={expire} setReport={inventory.setReport} />
  else if (page === "scenarios") {
    content = <ScenariosPage sites={inventory.snapshot?.sites ?? []} onExpired={expire} setReport={inventory.setReport} />
  } else if (page === "files") {
    content = (
      <FilesPage sites={inventory.snapshot?.sites ?? []} onExpired={expire} setReport={inventory.setReport} refresh={inventory.refresh}
        preferences={<PageLink page="preferences" navigate={navigate} className="underline underline-offset-2">{messages.files.change}</PageLink>} />
    )
  } else if (page === "logs") content = <LogsPage state={inventory} />
  else if (page === "chargers") {
    content = (
      <ChargersPage state={inventory} list={list} onCorrect={correct} navigate={navigate} view={preferences.chargerView}
        onView={(chargerView) => void preferences.choose({ chargerView })} />
    )
  } else {
    content = (
      <Inventory state={inventory} activity={activity} navigate={navigate}
        onFaulted={() => list.change({ search: "", site: "", protocol: "", model: "", state: "faulted" })}>
        <Welcome navigate={navigate} />
      </Inventory>
    )
  }

  if (quit) return <Quit />
  return (
    <div className="flex min-h-dvh">
      <a href="#content" className="skip" onClick={(event) => {
        event.preventDefault()
        document.getElementById("content")!.focus()
      }}>{text.skip}</a>
      {usable && (
        <aside className="sticky top-0 hidden h-dvh flex-col overflow-y-auto border-r bg-muted md:flex" data-collapsed={collapsed}>
          <div className="flex h-15 items-center gap-2.5 px-4"><Brand collapsed={collapsed} /></div>
          <Navigation page={page} navigate={navigate} collapsed={collapsed} />
        </aside>
      )}
      {usable && menu && (
        <Sheet label={text.navigation} onClose={() => setMenu(false)}>
          <div className="flex h-15 items-center gap-2.5 px-4">
            <Brand />
            <Button variant="ghost" size="icon-sm" title={text.closeNavigation} aria-label={text.closeNavigation} onClick={() => setMenu(false)}>
              <X />
            </Button>
          </div>
          <Navigation page={page} navigate={(next) => {
            setMenu(false)
            navigate(next)
          }} />
        </Sheet>
      )}
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-15 items-center gap-2 border-b px-4 sm:gap-3 md:px-5">
          {usable ? (
            <>
              <Button variant="ghost" size="icon-sm" className="hidden md:flex" title={toggle} aria-label={toggle} aria-expanded={!collapsed}
                onClick={() => void preferences.choose({ sidebar: collapsed ? "expanded" : "collapsed" })}>
                {collapsed ? <PanelLeftOpen /> : <PanelLeftClose />}
              </Button>
              <Button variant="ghost" size="icon-sm" className="md:hidden" title={text.openNavigation} aria-label={text.openNavigation}
                aria-haspopup="dialog" aria-expanded={menu} onClick={() => setMenu(true)}>
                <Menu />
              </Button>
              <img src={logo} alt={terms.product} className="size-7 shrink-0 rounded-md max-sm:hidden md:hidden" />
              <span className="min-w-0 flex-1 truncate text-sm font-medium md:border-l md:pl-4">{title}</span>
            </>
          ) : <div className="flex flex-1 items-center gap-2.5"><Brand /></div>}
          {usable && (
            <Button variant="outline" size="sm" className="font-normal text-muted-foreground" aria-haspopup="dialog"
              aria-label={messages.palette.open} aria-keyshortcuts="Control+K Meta+K" title={messages.palette.open + " (" + shortcut + ")"}
              onClick={() => palette.setOpen(true)}>
              <Search data-icon="inline-start" /><kbd className="font-sans text-xs max-sm:hidden">{shortcut}</kbd>
            </Button>
          )}
          {usable && page !== "create" && page !== "site" && (
            <Button asChild size="sm">
              <PageLink page="create" navigate={navigate}>
                <Plus data-icon="inline-start" /><span className="max-sm:sr-only">{messages.create.action}</span>
              </PageLink>
            </Button>
          )}
          <ThemeSwitcher theme={preferences.theme} onChange={(theme) => void preferences.choose({ theme })} />
        </header>
        {portNotice && snapshot && snapshot.server.port !== snapshot.server.preferredPort && (
          <Notice role="status" action={dismiss(() => setPortNotice(false))}>
            {format(text.portMoved, { preferred: snapshot.server.preferredPort, port: snapshot.server.port })}
          </Notice>
        )}
        {damageNotice && snapshot?.damaged && (
          <Notice role="status" action={dismiss(() => setDamageNotice(false))}>{text.damaged}</Notice>
        )}
        {usable && page === "overview" && preferences.guide === "offered" && !!inventory.snapshot?.sites.length && (
          <Notice role="status" action={dismiss(() => void preferences.choose({ guide: "dismissed" }))}>
            {format(messages.guide.offer, terms)} <PageLink page="guide" navigate={navigate} className="underline underline-offset-2">{messages.guide.open}</PageLink>
          </Notice>
        )}
        {expired && (page === "preferences" || page === "create") && (
          <Notice role="alert">
            <Rich text={text.expired} values={{ how: <Reconnect /> }} />
          </Notice>
        )}
        {problem && !expired && (
          <Notice role="alert" action={problem === "read" && (
            <Button variant="outline" size="sm" onClick={() => void preferences.retry()}>{text.retry}</Button>
          )}>
            {problem === "save" ? text.saveFailed : text.readFailed}
          </Notice>
        )}
        {palette.open && (
          <Palette page={page} state={inventory} busy={lifecycle.busy} onAct={lifecycle.act} navigate={navigate}
            onClose={() => palette.setOpen(false)} />
        )}
        {lifecycle.dialog}
        <main id="content" tabIndex={-1} className="flex flex-1 flex-col outline-none">
          <Saved.Provider value={{
            tags: snapshot?.values.tags ?? [], evs: snapshot?.values.evs ?? [],
            manage: <PageLink page="preferences" navigate={navigate}>{messages.drive.manage}</PageLink>,
          }}>
            {/* The other pages show the result of an action themselves. */}
            {(page === "logs" || page === "files" || page === "models" || page === "scenarios" || page === "preferences" || page === "help" || page === "create" || page === "site") && inventory.report && (
              <div className="px-4 pt-5 md:px-5"><ReportNotice report={inventory.report} setReport={inventory.setReport} /></div>
            )}
            {content}
          </Saved.Provider>
        </main>
      </div>
    </div>
  )
}

showCachedTheme()
void connect().then(async (connected) => {
  // Read the choices before the first render, so the layout does not jump.
  const initial = connected ? await loadPreferences() : undefined
  createRoot(document.getElementById("root")!).render(<App connected={connected} initial={initial} />)
})
