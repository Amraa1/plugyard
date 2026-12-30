import { useEffect, useLayoutEffect, useMemo, useRef, useState, type RefObject } from "react"
import { ArrowDown, ArrowUp, FlaskConical, LayoutGrid, Table2 } from "lucide-react"
import {
  columnFilteringFeature, createColumnHelper, createFilteredRowModel, createSortedRowModel, globalFilteringFeature,
  rowSortingFeature, tableFeatures, useTable,
} from "@tanstack/react-table"
import { useVirtualizer, type VirtualItem } from "@tanstack/react-virtual"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { NativeSelect, NativeSelectOption } from "@/components/ui/native-select"
import { Bulk } from "./bulk"
import { chargerRows, type ChargerState, type Row } from "./charger-rows"
import type { Values } from "./create"
import { Inspector, inspectorWidth, ResizeHandle } from "./details"
import { compare, displayName, unreadable, type InventoryState } from "./inventory"
import { Actions, chargerKey, ReportNotice, useLifecycle } from "./lifecycle"
import { format, messages } from "./messages"
import { Notice } from "./notice"
import { bootStatus, EvseReadings, Reading } from "./readings"
import { PageLink, type Address, type ChargerRef } from "./router"
import { protocolName, terms } from "./terms"
import type { Preferences } from "./use-preferences"
import "./chargers.css"

const text = messages.chargers
type View = Preferences["chargerView"]

const columnNames = ["charger", "site", "model", "connection"] as const
type Column = (typeof columnNames)[number]
type Sort = { column: Column; desc: boolean }

const features = tableFeatures({
  columnFilteringFeature, globalFilteringFeature, rowSortingFeature,
  filteredRowModel: createFilteredRowModel(), sortedRowModel: createSortedRowModel(),
})
const helper = createColumnHelper<typeof features, Row>()
const order = ["online", "connecting", "offline", "stopped"]
// Rows arrive by site and ID, and sorting keeps that order among equals.
const columns = helper.columns([
  helper.accessor((row) => row.charger.id, {
    id: "charger", sortFn: (a, b) => compare(a.original.charger.id, b.original.charger.id),
  }),
  helper.accessor((row) => displayName(row.site), {
    id: "site", sortFn: (a, b) => compare(displayName(a.original.site), displayName(b.original.site)),
    filterFn: (row, _, ref) => row.original.site.ref === ref,
  }),
  helper.accessor((row) => (row.charger.model ?? "") + " " + (row.charger.protocol ?? ""), {
    id: "model", sortFn: (a, b, id) => compare(a.getValue(id), b.getValue(id)),
    filterFn: (row, _, protocol) => row.original.charger.protocol === protocol,
  }),
  helper.accessor((row) => row.charger.model ?? "", {
    id: "product", filterFn: (row, _, model) => row.original.charger.model === model,
  }),
  helper.accessor((row) => row.states[0] ?? "", {
    id: "connection",
    sortFn: (a, b) => rank(a.original) - rank(b.original),
    filterFn: (row, _, state) => row.original.states.includes(state as ChargerState),
  }),
])

// Chargers without a current reading come after those with one.
function rank(row: Row) {
  const position = order.indexOf(row.states[0])
  return position < 0 ? order.length : position
}

function matches(row: Row, search: string) {
  const { charger, site } = row
  const words = [charger.id, charger.name, displayName(site), charger.model ?? ""].join("\n").toLowerCase()
  return search.toLowerCase().split(/\s+/).every((word) => words.includes(word))
}

type Place = { view: View; order: string; columns: number; offset: number; sizes: VirtualItem[] }

// useChargerList holds what the user chose on this page for the whole tab, so
// that looking at a charger and coming back changes nothing.
export function useChargerList() {
  const [choices, setChoices] = useState({
    search: "", site: "", state: "", protocol: "", model: "", sort: { column: "site", desc: false } as Sort,
    picked: new Set<string>() as ReadonlySet<string>, open: undefined as ChargerRef | undefined,
    width: inspectorWidth.initial,
  })
  const place = useRef<Place>(undefined)
  return {
    ...choices, place,
    change: (next: Partial<typeof choices>) => setChoices((previous) => ({ ...previous, ...next })),
  }
}
export type ChargerListState = ReturnType<typeof useChargerList>

const wide = matchMedia("(min-width: 1024px)")
function useWide() {
  const [matches, setMatches] = useState(wide.matches)
  useEffect(() => {
    const update = () => setMatches(wide.matches)
    wide.addEventListener("change", update)
    return () => wide.removeEventListener("change", update)
  }, [])
  return matches
}

function Filter({ label, value, all, options, onChange }: {
  label: string; value: string; all: string; options: [string, string][]; onChange: (value: string) => void
}) {
  return (
    <NativeSelect aria-label={label} value={value} onChange={(event) => onChange(event.target.value)}>
      <NativeSelectOption value="">{all}</NativeSelectOption>
      {options.map(([option, name]) => <NativeSelectOption key={option} value={option}>{name}</NativeSelectOption>)}
    </NativeSelect>
  )
}

export function ChargersPage({ state, list, view, onView, onCorrect, navigate }: {
  state: InventoryState; list: ChargerListState; view: View; onView: (view: View) => void
  onCorrect: (values: Values) => void; navigate: (to: Address) => void
}) {
  const { snapshot, failed, refresh, report, setReport } = state
  const { search, site, state: chargerState, protocol, model, sort, picked, open, width, change } = list
  const isWide = useWide()
  const [bulk, setBulk] = useState(false)
  const rows = useMemo(() => chargerRows(snapshot?.sites, failed), [snapshot, failed])
  const lifecycle = useLifecycle({ sites: snapshot?.sites ?? [], refresh, expire: state.expire, setReport })

  const table = useTable({
    features, columns, data: rows,
    getRowId: (row) => row.key,
    // The search looks at the whole row, whichever column asks.
    globalFilterFn: (row, _, value) => matches(row.original, value),
    state: {
      globalFilter: search.trim(),
      columnFilters: [["site", site], ["connection", chargerState], ["model", protocol], ["product", model]]
        .filter(([, value]) => value).map(([id, value]) => ({ id, value })),
      sorting: [{ id: sort.column, desc: sort.desc }],
    },
  })
  const shown = table.getRowModel().rows.map((row) => row.original)
  const filtered = !!(search.trim() || site || chargerState || protocol || model)

  const selectable = shown.filter((row) => row.live)
  const visible = new Set(selectable.map((row) => row.key))
  const chosen = rows.filter((row) => row.live && picked.has(row.key))
  const hidden = chosen.filter((row) => !visible.has(row.key)).length
  const shownChosen = chosen.length - hidden

  // Unreadable sites could hold chargers that this list does not know.
  const unread = snapshot?.sites.filter(unreadable) ?? []
  const siteOptions = [...new Map(rows.map((row) => [row.site.ref, displayName(row.site)]))]
  if (site && !siteOptions.some(([ref]) => ref === site)) siteOptions.push([site, "—"])
  const models = new Set(rows.map((row) => row.charger.model ?? "").filter(Boolean))
  if (model) models.add(model)
  const modelOptions = [...models].sort(compare)
  const count = rows.length === 1 ? text.one : text.count

  function pickShown(on: boolean) {
    const next = new Set(picked)
    for (const key of visible) on ? next.add(key) : next.delete(key)
    change({ picked: next })
  }
  function toggle(key: string, on: boolean) {
    const next = new Set(picked)
    on ? next.add(key) : next.delete(key)
    change({ picked: next })
  }
  function close() {
    const link = open && document.getElementById("open-" + chargerKey(open))
    change({ open: undefined })
    ;(link || document.getElementById("content"))?.focus()
  }

  return (
    <div className="chargers">
      <div className="browse">
        <div className="flex flex-wrap items-center gap-3">
          <h1>{messages.pages.chargers}</h1>
          <small role="status" className="mr-auto tabular-nums">
            {!snapshot ? (failed ? "" : text.reading)
              : filtered ? format(text.matching, { shown: shown.length, count: rows.length })
                : format(count, { count: rows.length })}
          </small>
          <div role="group" aria-label={text.view} className="flex gap-0.5 rounded-lg border bg-muted p-0.5">
            {([["table", Table2, text.table], ["cards", LayoutGrid, text.cards]] as const).map(([name, Icon, label]) => (
              <Button key={name} variant="ghost" size="icon-sm" title={label} aria-label={label} aria-pressed={view === name}
                className="size-7 text-muted-foreground aria-pressed:bg-background aria-pressed:text-foreground aria-pressed:shadow-sm"
                onClick={() => onView(name)}><Icon /></Button>
            ))}
          </div>
        </div>
        <div className="filters">
          <Input type="search" aria-label={text.search} placeholder={text.searchHint} value={search} autoComplete="off"
            spellCheck={false} onChange={(event) => change({ search: event.target.value })} />
          <Filter label={text.site} value={site} all={text.allSites} options={siteOptions}
            onChange={(site) => change({ site })} />
          <Filter label={text.state} value={chargerState} all={text.allStates} options={Object.entries(text.states)}
            onChange={(state) => change({ state })} />
          <Filter label={text.model} value={model} all={text.allModels} options={modelOptions.map((name) => [name, name])}
            onChange={(model) => change({ model })} />
          <Filter label={text.protocol} value={protocol} all={text.allProtocols}
            options={["1.6", "2.0.1"].map((version) => [version, protocolName(version)])}
            onChange={(protocol) => change({ protocol })} />
          {/* The table's column headings do this where they fit. */}
          <div className={view === "table" ? "sort narrow-only" : "sort"}>
            <NativeSelect aria-label={text.sort} value={sort.column + (sort.desc ? ":desc" : "")}
              onChange={(event) => {
                const [column, desc] = event.target.value.split(":")
                change({ sort: { column: column as Column, desc: !!desc } })
              }}>
              {columnNames.flatMap((name) => [
                <NativeSelectOption key={name} value={name}>{format(text.ascending, { column: text.columns[name] })}</NativeSelectOption>,
                <NativeSelectOption key={name + ":desc"} value={name + ":desc"}>
                  {format(text.descending, { column: text.columns[name] })}
                </NativeSelectOption>,
              ])}
            </NativeSelect>
          </div>
        </div>
        {failed && <Notice role="alert">{snapshot ? messages.inventory.failedStale : messages.inventory.failed}</Notice>}
        {!failed && unread.length > 0 && (
          <Notice>
            {text.unread}{" "}
            {unread.map((s, i) => (
              <span key={s.ref}>
                {i > 0 && ", "}
                <PageLink page="overview" navigate={navigate} className="underline" onClick={() => state.select(s.ref)}>
                  {displayName(s)}
                </PageLink>
              </span>
            ))}
          </Notice>
        )}
        <ReportNotice report={report} setReport={setReport} />
        {lifecycle.dialog}
        {bulk && (
          <Bulk rows={chosen} onClose={() => setBulk(false)} onExpired={state.expire} onReport={(report) => {
            setReport(report)
            void refresh()
          }} />
        )}
        {rows.length > 0 && (
          <div className="selection">
            <Checkbox aria-label={text.selectMatching} disabled={selectable.length === 0}
              checked={shownChosen === 0 ? false : shownChosen === selectable.length || "indeterminate"}
              onCheckedChange={(on) => pickShown(on === true)} />
            <small role="status">
              {chosen.length === 0 ? text.selectMatching
                : hidden > 0 ? format(text.selectedHidden, { count: chosen.length, hidden })
                  : format(text.selected, { count: chosen.length })}
            </small>
            {chosen.length > 0 && (
              <>
                <Actions label={messages.inventory.selection} names={messages.lifecycle.actions} busy={lifecycle.busy}
                  chargers={chosen.map((row) => row.charger)} only={["start", "stop", "restart", "kill", "remove"]}
                  onAct={(op) => lifecycle.act({
                    op, chargers: chosen.map((row) => ({ site: row.site.name, id: row.charger.id })),
                  }, () => change({ picked: new Set() }))} />
                <Button variant="outline" size="sm" disabled={lifecycle.busy} onClick={() => setBulk(true)}>
                  <FlaskConical data-icon="inline-start" />{messages.bulk.open}
                </Button>
                <Button variant="ghost" size="sm" onClick={() => change({ picked: new Set() })}>{text.clearSelection}</Button>
              </>
            )}
          </div>
        )}
        {shown.length > 0 ? (
          <VirtualRows key={view} view={view} rows={shown} sort={sort} place={list.place} picked={picked} open={isWide ? open : undefined}
            order={[search, site, chargerState, protocol, model, sort.column, sort.desc].join("\n")}
            onSort={(column) => change({ sort: { column, desc: sort.column === column && !sort.desc } })}
            onPick={toggle} navigate={(to) => {
              // Narrow windows have no room for a panel beside the list.
              if (!isWide || typeof to !== "object") return navigate(to)
              change({ open: to })
              // The panel comes after the whole list, which can be long.
              requestAnimationFrame(() => document.getElementById("inspector")?.focus())
            }} />
        ) : snapshot && (
          <div className="grid justify-items-center gap-3 py-16 text-sm text-muted-foreground">
            <p>{rows.length > 0 ? text.noMatch : text.none}</p>
            {filtered && (
              <Button variant="outline" size="sm" onClick={() => change({ search: "", site: "", state: "", protocol: "", model: "" })}>
                {text.clear}
              </Button>
            )}
          </div>
        )}
      </div>
      {isWide && open && (
        <>
          <ResizeHandle width={width} onResize={(width) => change({ width })} />
          <Inspector charger={open} state={state} width={width} busy={lifecycle.busy} navigate={navigate}
            onAct={lifecycle.act} onCorrect={onCorrect} onClose={close} />
        </>
      )}
    </div>
  )
}

// A charger and how far below the top of the list it shows.
type Anchor = { key: string; below: number }

const cardWidth = 270
const gap = 12

// Only the rows near the visible part exist in the page, so that thousands of
// chargers stay quick.
function VirtualRows({ view, rows, sort, place, picked, open, order, onSort, onPick, navigate }: {
  view: View; rows: Row[]; sort: Sort; place: RefObject<Place | undefined>; picked: ReadonlySet<string>; open?: ChargerRef
  order: string; onSort: (column: Column) => void; onPick: (key: string, on: boolean) => void
  navigate: (to: Address) => void
}) {
  const scroller = useRef<HTMLDivElement>(null)
  const [saved] = useState(() => (place.current?.view === view && place.current.order === order ? place.current : undefined))
  // Rows change their height with the width, so what the user looked at must
  // be brought back into view after the width changes.
  const [layout, setLayout] = useState({ across: saved?.columns ?? 1, width: 0, anchor: undefined as Anchor | undefined })
  const { across } = layout
  const anchor = useRef<Anchor>(undefined)
  useLayoutEffect(() => {
    const measure = () => setLayout((previous) => {
      const width = scroller.current!.clientWidth
      if (width === previous.width) return previous
      const fitting = Math.max(1, Math.floor((width + gap) / (cardWidth + gap)))
      return { width, across: view === "table" ? 1 : fitting, anchor: previous.width ? anchor.current : undefined }
    })
    measure()
    const observer = new ResizeObserver(measure)
    observer.observe(scroller.current!)
    return () => observer.disconnect()
  }, [view])

  const virtualizer = useVirtualizer({
    count: Math.ceil(rows.length / across),
    getScrollElement: () => scroller.current,
    estimateSize: () => (view === "table" ? 62 : 190),
    getItemKey: (index) => across + rows[index * across].key,
    overscan: 6,
    useFlushSync: false,
    initialOffset: saved?.offset,
    initialMeasurementsCache: saved?.sizes,
  })
  const openKey = open && chargerKey(open)
  const lastOpen = useRef(openKey)
  useEffect(() => {
    const top = virtualizer.scrollOffset ?? 0
    const height = scroller.current!.clientHeight
    const inView = virtualizer.getVirtualItems().filter((item) => item.end > top && item.start < top + height)
    const keys = inView.flatMap((item) => rows.slice(item.index * across, (item.index + 1) * across).map((row) => row.key))
    // The charger that the panel shows, or showed until now, matters most.
    const key = [openKey, lastOpen.current].find((key) => key && keys.includes(key)) ?? keys[0]
    lastOpen.current = openKey
    if (settling.current) return
    const item = inView.find((item) => rows.slice(item.index * across, (item.index + 1) * across).some((row) => row.key === key))
    anchor.current = item && { key, below: item.start - top }
  })
  // The new heights arrive over a few renders, as rows are measured. Until
  // then every render puts the anchor back where the user saw it.
  const settling = useRef<Anchor>(undefined)
  useLayoutEffect(() => {
    if (!layout.anchor) return
    settling.current = layout.anchor
    const timer = setTimeout(() => (settling.current = undefined), 300)
    return () => clearTimeout(timer)
  }, [layout])
  useLayoutEffect(() => {
    const target = settling.current
    const index = target ? rows.findIndex((row) => row.key === target.key) : -1
    const start = virtualizer.measurementsCache[Math.floor(index / across)]?.start
    if (!target || start === undefined) return
    const offset = Math.max(0, start - target.below)
    if (Math.abs(scroller.current!.scrollTop - offset) > 1) scroller.current!.scrollTop = offset
  })

  const latest = useRef({ virtualizer, across, order })
  latest.current = { virtualizer, across, order }
  useLayoutEffect(() => () => {
    const { virtualizer, across, order } = latest.current
    place.current = { view, order, columns: across, offset: virtualizer.scrollOffset ?? 0, sizes: virtualizer.takeSnapshot() }
  }, [place, view])

  // Another search or order starts from its first result.
  const shownOrder = useRef(order)
  useEffect(() => {
    if (shownOrder.current === order) return
    shownOrder.current = order
    scroller.current?.scrollTo(0, 0)
  }, [order])

  const table = view === "table"
  return (
    <div ref={scroller} onWheel={() => (settling.current = undefined)} className="scroller" data-view={view} role={table ? "table" : "list"}
      aria-label={messages.pages.chargers} aria-rowcount={table ? rows.length + 1 : undefined}>
      {table && (
        <div role="row" aria-rowindex={1} className="listing headings">
          <span role="columnheader" />
          {columnNames.map((column) => (
            <span key={column} role="columnheader"
              aria-sort={sort.column !== column ? "none" : sort.desc ? "descending" : "ascending"}>
              <button onClick={() => onSort(column)}>
                {text.columns[column]}
                {sort.column === column && (sort.desc ? <ArrowDown size={12} /> : <ArrowUp size={12} />)}
              </button>
            </span>
          ))}
          <span role="columnheader">{format(text.columns.evse, { evse: terms.evse })}</span>
        </div>
      )}
      <div role={table ? "rowgroup" : "presentation"} className="relative" style={{ height: virtualizer.getTotalSize() }}>
        {virtualizer.getVirtualItems().map((item) => {
          const position = { transform: "translateY(" + item.start + "px)" }
          const cell = (row: Row) => (
            <Cells key={row.key} row={row} picked={picked.has(row.key)} open={row.key === openKey} table={table}
              onPick={onPick} navigate={navigate} />
          )
          return table ? (
            <div key={item.key} data-index={item.index} ref={virtualizer.measureElement} role="row" aria-rowindex={item.index + 2}
              className="listing charger-row" data-open={rows[item.index].key === openKey} style={position}>
              {cell(rows[item.index])}
            </div>
          ) : (
            <div key={item.key} data-index={item.index} ref={virtualizer.measureElement} role="presentation" className="card-row"
              style={{ ...position, gridTemplateColumns: "repeat(" + across + ", minmax(0, 1fr))" }}>
              {rows.slice(item.index * across, (item.index + 1) * across).map((row) => (
                <div key={row.key} role="listitem" aria-setsize={rows.length} aria-posinset={rows.indexOf(row) + 1}
                  className="charger-card" data-open={row.key === openKey}>{cell(row)}</div>
              ))}
            </div>
          )
        })}
      </div>
    </div>
  )
}

function Cells({ row, picked, open, table, onPick, navigate }: {
  row: Row; picked: boolean; open: boolean; table: boolean
  onPick: (key: string, on: boolean) => void; navigate: (to: Address) => void
}) {
  const { charger: c, site } = row
  const role = table ? "cell" : undefined
  const name = displayName(site)
  return (
    <>
      <div role={role} className="pick">
        {row.live && (
          <Checkbox aria-label={format(text.select, { id: c.id, site: name })} checked={picked && row.live}
            onCheckedChange={(on) => onPick(row.key, on === true)} />
        )}
      </div>
      <div role={role}>
        <strong className="font-mono">
          {site.name ? (
            <PageLink id={"open-" + row.key} page={{ site: site.name, id: c.id }} navigate={navigate} className="stretched"
              aria-label={format(messages.details.panel, { id: c.id, site: name })} aria-current={open || undefined}>
              {c.id}
            </PageLink>
          ) : c.id}
        </strong>
        <small>{c.name}</small>
      </div>
      <div role={role}>
        {name}
        {row.stale ? <small className="fault">{format(text.stale, { time: site.observed.toLocaleTimeString() })}</small>
          : !row.live && <small className="fault">{messages.inventory.statuses[site.status]}</small>}
      </div>
      <div role={role}>
        {c.model || "—"}
        <small>{c.protocol ? protocolName(c.protocol) : "—"}</small>
      </div>
      <div role={role}>
        <Reading value={c.power === null ? undefined : c.power ? c.connection : "stopped"} />
        {c.boot && <small data-state={c.boot}>{format(text.lastBoot, { status: bootStatus(c) })}</small>}
        {c.fault && <small className="fault">{messages.inventory.chargerFault}</small>}
      </div>
      <div role={role} className="evses"><EvseReadings rows={c.connectors} /></div>
    </>
  )
}
