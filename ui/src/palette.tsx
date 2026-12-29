import { useEffect, useId, useRef, useState, type KeyboardEvent, type ReactNode } from "react"
import { ArrowLeft, Boxes, CircleHelp, EvCharger, FolderOpen, LayoutGrid, MapPin, PanelTopOpen, Plus, Route, ScrollText, CopyPlus, SlidersHorizontal, Timer } from "lucide-react"
import { chargerRows, findRow, type Row } from "./charger-rows"
import { logView } from "./exchanges"
import { compare, displayName, verified, type Charger, type InventoryState, type Observation } from "./inventory"
import { icons, targets, type Action, type Op } from "./lifecycle"
import { format, messages } from "./messages"
import { Modal } from "./modal"
import type { Address, ChargerRef, Page } from "./router"
import { protocolName } from "./terms"
import "./palette.css"

const text = messages.palette
const limit = 50

type Item = {
  key: string
  name: string
  hint?: string
  icon: typeof Plus
  // Says why an action is not available now.
  blocked?: string
  run: () => void
}
type Group = { label: string; items: Item[]; more?: number }
type Subject = { site: string } | ChargerRef

const pages: [Page, typeof Plus][] = [
  ["overview", LayoutGrid], ["chargers", EvCharger], ["create", Plus], ["site", CopyPlus], ["guide", Route], ["logs", ScrollText], ["models", Boxes], ["scenarios", Timer], ["files", FolderOpen], ["preferences", SlidersHorizontal], ["help", CircleHelp],
]

const words = (query: string) => query.toLowerCase().trim().split(/\s+/).filter(Boolean)
const matches = (query: string, ...parts: (string | undefined)[]) => {
  const all = parts.filter(Boolean).join(" ").toLowerCase()
  return words(query).every((word) => all.includes(word))
}

// blocked says why an operation would change none of the chargers.
function blocked(op: Op, chargers: Charger[], live: boolean) {
  if (!live) return text.unread
  if (chargers.length === 0) return text.empty
  if (targets(op, chargers).length > 0) return undefined
  return op === "start" ? text.running : text.stopped
}

// usePalette opens the palette with Ctrl+K or Cmd+K. While another dialog is
// open, that one keeps the keyboard.
export function usePalette(enabled: boolean) {
  const [open, setOpen] = useState(false)
  useEffect(() => {
    if (!enabled) return setOpen(false)
    function press(event: globalThis.KeyboardEvent) {
      if (event.key.toLowerCase() !== "k" || !(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey) return
      event.preventDefault()
      if (event.repeat) return
      if (document.querySelector("dialog[open]:not(.palette)")) return
      setOpen((was) => !was)
    }
    window.addEventListener("keydown", press)
    return () => window.removeEventListener("keydown", press)
  }, [enabled])
  return { open, setOpen }
}

export const shortcut = /Mac|iPhone|iPad/.test(navigator.userAgent) ? "⌘K" : "Ctrl K"

export function Palette({ page, state, busy, onAct, navigate, onClose }: {
  page: Address; state: InventoryState; busy: boolean; onAct: (action: Action) => void
  navigate: (to: Address) => void; onClose: () => void
}) {
  const [query, setQuery] = useState("")
  const [subject, setSubject] = useState<Subject>()
  const [chosen, setChosen] = useState("")
  const list = useRef<HTMLDivElement>(null)
  const id = useId()
  const sites = (state.snapshot?.sites ?? []).filter((site) => site.status !== "down")
  const rows = chargerRows(state.snapshot?.sites, state.failed)

  // Leaving comes first, so that a dialog or page that follows takes the
  // focus after the palette has given it back.
  const leave = (then: () => void) => () => {
    onClose()
    then()
  }
  function look(next?: Subject) {
    setSubject(next)
    setQuery("")
    setChosen("")
  }

  function operations(names: Record<Op, string>, ops: Op[], chargers: Charger[], live: boolean, act: (op: Op) => Action): Item[] {
    return ops.map((op) => ({
      key: op, name: names[op], icon: icons[op], blocked: busy ? text.busy : blocked(op, chargers, live), run: leave(() => onAct(act(op))),
    }))
  }
  function chargerActions(ref: ChargerRef, row?: Row): Item[] {
    return [
      { key: "open", name: text.openCharger, icon: PanelTopOpen, run: leave(() => navigate(ref)) },
      { key: "logs", name: text.openLogs, icon: ScrollText, run: leave(() => {
        logView.only(ref)
        navigate("logs")
      }) },
      ...operations(messages.lifecycle.actions, ["start", "stop", "restart", "kill", "remove"], row ? [row.charger] : [], !!row?.live,
        (op) => ({ op, chargers: [ref] })),
    ]
  }
  function siteActions(site: Observation): Item[] {
    const live = !state.failed && verified(site)
    const running = site.status === "running"
    return [
      { key: "open", name: text.openSite, icon: PanelTopOpen, run: leave(() => {
        state.select(site.ref)
        navigate("overview")
      }) },
      ...operations(messages.lifecycle.siteActions, ["start", "stop", "restart", "remove"], site.chargers, live, (op) => ({ op, site: site.name }))
        // A running site is not started again, even when some of its chargers are off.
        .map((item) => (live && running && item.key === "start" ? { ...item, blocked: text.running } : item)),
    ]
  }

  let title = ""
  let groups: Group[]
  if (subject) {
    const ref = "id" in subject ? subject : undefined
    title = ref ? format(messages.details.title, ref) : subject.site
    const site = sites.find((site) => site.name === subject.site)
    const items = ref ? chargerActions(ref, findRow(rows, ref)) : site ? siteActions(site) : []
    groups = [{ label: format(text.actions, { subject: title }), items: items.filter((item) => matches(query, item.name)) }]
  } else {
    const found = rows.filter(({ charger: c, site }) => matches(query, c.id, c.name, site.name, c.model))
    const first = words(query)[0] ?? ""
    const rank = ({ charger: c }: Row) => (c.id.toLowerCase().startsWith(first) ? 0 : 1)
    if (first) found.sort((a, b) => rank(a) - rank(b))
    const here = typeof page === "object" && !query.trim() ? page : undefined
    const all: (Group | undefined)[] = [
      here && { label: format(text.actions, { subject: format(messages.details.title, here) }), items: chargerActions(here, findRow(rows, here)) },
      { label: text.pages, items: pages.filter(([name]) => matches(query, messages.pages[name])).map(([name, icon]) => (
        { key: "page-" + name, name: messages.pages[name], icon, run: leave(() => navigate(name)) })) },
      { label: text.sites, items: [...sites].filter((site) => site.name && matches(query, site.name))
        .sort((a, b) => compare(a.name, b.name)).slice(0, limit).map((site) => ({
          key: "site-" + site.ref, name: displayName(site), icon: MapPin,
          hint: messages.inventory.statuses[site.status] + " · "
            + format(site.chargers.length === 1 ? messages.inventory.charger : messages.inventory.chargers, { count: site.chargers.length }),
          run: () => look({ site: site.name }),
        })) },
      { label: text.chargers, more: Math.max(0, found.length - limit), items: found.filter(({ site }) => site.name).slice(0, limit)
        .map(({ key, charger: c, site, states }) => ({
          key: "charger-" + key, name: c.id, icon: EvCharger,
          hint: [site.name, c.name, c.model, c.protocol && protocolName(c.protocol), states[0] && messages.chargers.states[states[0]]]
            .filter(Boolean).join(" · "),
          run: () => look({ site: site.name, id: c.id }),
        })) },
    ]
    groups = all.filter((group): group is Group => !!group && group.items.length > 0)
  }
  // An item of the page's own charger can have the same key as another one.
  const items = groups.flatMap((group, index) => group.items.map((item) => ({ ...item, key: index + "-" + item.key })))
  const active = items.find((item) => item.key === chosen) ?? items[0]

  useEffect(() => {
    list.current?.querySelector("[aria-selected=true]")?.scrollIntoView({ block: "nearest" })
  }, [active?.key])

  function choose(item?: Item) {
    if (item && !item.blocked) item.run()
  }
  function press(event: KeyboardEvent) {
    // Enter and Escape can belong to an input method.
    if (event.nativeEvent.isComposing) return
    const at = items.findIndex((item) => item.key === active?.key)
    const steps: Record<string, number> = {
      ArrowDown: (at + 1) % items.length, ArrowUp: (at - 1 + items.length) % items.length,
      PageDown: Math.min(at + 8, items.length - 1), PageUp: Math.max(at - 8, 0),
    }
    if (event.key in steps && items.length) setChosen(items[steps[event.key]].key)
    else if (event.key === "Enter") choose(active)
    else if (event.key === "Escape") subject ? look() : onClose()
    else if (event.key === "Backspace" && subject && !query) look()
    else return
    event.preventDefault()
  }

  let index = 0
  const option = (item: Item): ReactNode => {
    const { key } = items[index++]
    const { icon: Icon, name, hint, blocked: why } = item
    return (
      <div key={key} id={id + key} role="option" aria-selected={active?.key === key} aria-disabled={!!why} className="palette-item"
        onPointerMove={() => chosen !== key && setChosen(key)} onClick={() => choose(item)}>
        <Icon size={16} />
        <span className="palette-name">{name}</span>{" "}
        {(why || hint) && <small>{why || hint}</small>}
      </div>
    )
  }
  return (
    <Modal label={text.title} className="palette" onClose={onClose}>
      <div className="palette-search">
        {subject && (
          <button type="button" aria-label={text.back} title={text.back} onClick={(event) => {
            look()
            event.currentTarget.parentElement!.querySelector("input")!.focus()
          }}><ArrowLeft size={16} />{title}</button>
        )}
        <input autoFocus role="combobox" aria-label={subject ? format(text.actions, { subject: title }) : text.search}
          aria-expanded="true" aria-controls={id} aria-autocomplete="list" aria-activedescendant={active && id + active.key}
          placeholder={subject ? text.chooseAction : text.search} autoComplete="off" spellCheck={false} value={query} onKeyDown={press}
          onChange={(event) => {
            setQuery(event.target.value)
            setChosen("")
          }} />
      </div>
      <div ref={list} id={id} role="listbox" aria-label={text.results} className="palette-list" tabIndex={-1}
        onPointerDown={(event) => event.preventDefault()}>
        {groups.map((group) => (
          <div key={group.label} role="group" aria-label={group.label}>
            <h2 aria-hidden="true">{group.label}</h2>
            {group.items.map(option)}
            {!!group.more && <p>{format(text.more, { count: group.more })}</p>}
          </div>
        ))}
      </div>
      <p role="status" className={items.length ? "sr-only" : "palette-none"}>
        {items.length ? format(text.count, { count: items.length }) : text.none}
      </p>
      <p className="palette-keys">{subject ? text.keysBack : text.keys}</p>
    </Modal>
  )
}
