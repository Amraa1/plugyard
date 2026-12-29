import { isAlias, isMap, isScalar, isSeq, parseDocument, stringify, type Document, type Pair, type YAMLMap } from "yaml"

// The text of a site file is the only copy of the site while it is edited.
// The form reads from the text, and changes only the part of it that a field
// is about, so comments, other settings and environment references stay.

type Value = string | number | boolean | string[]
export type Entry = {
  name: string; model: string; id: string; count: string; start: string; ids?: string[]; ev: string; url: string
  // simple says that the form can show and change the entry.
  simple: boolean
  // others are the settings that only the text shows.
  others: string[]
}
export type Site = {
  name: string; url: string; speed: string; insecure: boolean; simple: boolean; password: boolean
  entries: Entry[]; evs: string[]; others: string[]
}
export type Mistake = { line: number; message: string }

// The order in which a new setting is added to a file.
const siteOrder = ["name", "csms", "speed", "connectRate", "log", "uploads", "evs", "chargers"]
const entryOrder = ["model", "name", "id", "count", "start", "ids", "ev", "csms"]

const parse = (text: string) => parseDocument(text, { merge: true })

export function mistakes(text: string): Mistake[] {
  return parse(text).errors.map((error) => ({
    line: error.linePos?.[0].line ?? 1, message: error.message.split(/ at line \d+/)[0],
  }))
}

const pairOf = (map: YAMLMap, name: string) =>
  map.items.find(({ key }) => (isScalar(key) ? String(key.value) : key) === name) as Pair | undefined

function plain(node: unknown) {
  if (!isScalar(node) || node.value === null) return ""
  return typeof node.value === "string" ? node.value : node.source ?? String(node.value)
}

// An alias or a merged map is written elsewhere in the file, where a change
// would reach other places too.
function own(map: unknown): map is YAMLMap {
  return isMap(map) && !map.items.some(({ key, value }) => isAlias(value) || (isScalar(key) && key.value === "<<"))
}

// readSite returns nothing for a text that is not a site file.
export function readSite(text: string): Site | undefined {
  const doc = parse(text)
  const root = doc.contents
  if (doc.errors.length || !isMap(root)) return
  const chargers = pairOf(root, "chargers")?.value
  if (!isMap(chargers)) return
  const csms = pairOf(root, "csms")?.value
  const evs = pairOf(root, "evs")?.value
  const get = (map: unknown, name: string) => (isMap(map) ? plain(pairOf(map, name)?.value) : "")
  const names = (map: YAMLMap) => map.items.map(({ key }) => plain(key))
  return {
    name: get(root, "name"), url: get(csms, "url"), speed: get(root, "speed"), insecure: get(csms, "insecureSkipVerify") === "true",
    simple: !csms || own(csms), password: !!get(csms, "password"),
    evs: isMap(evs) ? names(evs) : [],
    others: names(root).filter((name) => !["name", "csms", "speed", "evs", "chargers"].includes(name)),
    entries: chargers.items.map(({ key, value }) => {
      const entry = isAlias(value) ? value.resolve(doc) : value
      const entryCSMS = isMap(entry) ? pairOf(entry, "csms")?.value : undefined
      const ids = isMap(entry) ? pairOf(entry, "ids")?.value : undefined
      return {
        name: plain(key), model: get(entry, "model"), id: get(entry, "id"), count: get(entry, "count"), start: get(entry, "start"),
        ids: isSeq(ids) ? ids.items.map(plain) : undefined, ev: get(entry, "ev"), url: get(entryCSMS, "url"),
        simple: own(value) && (!entryCSMS || own(entryCSMS)),
        others: isMap(entry) ? names(entry).filter((name) => !["model", "id", "count", "start", "ids", "ev"].includes(name)
          && !(name === "csms" && isMap(entryCSMS) && names(entryCSMS).join() === "url")) : [],
      }
    }),
  }
}

// number keeps what is no number as it was typed, for the check to explain.
export const number = (typed: string) => (/^\d+(\.\d+)?$/.test(typed) ? Number(typed) : typed)

function scalar(value: Value, flow: boolean): string {
  if (Array.isArray(value)) return "[" + value.map((item) => scalar(item, true)).join(", ") + "]"
  if (typeof value !== "string") return String(value)
  const written = stringify(value, { lineWidth: 0 }).trimEnd()
  return written.includes("\n") || (flow && !/^(?:[\w./-]+|".*")$/.test(written)) ? JSON.stringify(value) : written
}

const indentOf = (text: string, at: number) => /^ *$/.exec(text.slice(text.lastIndexOf("\n", at - 1) + 1, at))?.[0]

function endOf(text: string, { key, value }: Pair) {
  const end = (value as { range?: number[] } | null)?.range?.[1] ?? (key as { range: number[] }).range[1]
  return text.slice(0, end).trimEnd().length
}

function lineAfter(text: string, at: number) {
  const next = text.indexOf("\n", at)
  return next < 0 ? text.length : next + 1
}

function splice(text: string, doc: Document, path: string[], value: Value | undefined): string | undefined {
  let map = doc.contents as unknown as YAMLMap
  let depth = 0
  for (; depth < path.length - 1; depth++) {
    const inner = pairOf(map, path[depth])?.value
    if (!isMap(inner)) break
    map = inner
  }
  const name = path[depth]
  const pair = pairOf(map, name)
  const starts = map.items.map(({ key }) => (key as { range: number[] }).range[0])

  if (pair && value === undefined) {
    const index = map.items.indexOf(pair)
    if (!map.flow) return text.slice(0, text.lastIndexOf("\n", starts[index]) + 1) + text.slice(lineAfter(text, endOf(text, pair)))
    return index + 1 < starts.length ? text.slice(0, starts[index]) + text.slice(starts[index + 1])
      : text.slice(0, endOf(text, map.items[index - 1])) + text.slice(endOf(text, pair))
  }
  if (value === undefined) return text
  if (pair) {
    const node = pair.value
    if (isScalar(node) && !Array.isArray(value)) {
      const [start, end] = node.range!
      return start === end ? undefined : text.slice(0, start) + scalar(value, !!map.flow) + text.slice(end)
    }
    const colon = text.indexOf(":", (pair.key as { range: number[] }).range[1])
    return text.slice(0, colon + 1) + " " + scalar(value, !!map.flow) + text.slice(endOf(text, pair))
  }

  const rest = path.slice(depth)
  if (map.flow) {
    const written = rest.slice(0, -1).map((key) => key + ": { ").join("") + rest.at(-1) + ": " + scalar(value, true) + " }".repeat(rest.length - 1)
    const at = map.items.length ? endOf(text, map.items.at(-1)!) : map.range![0] + 1
    return text.slice(0, at) + (map.items.length ? ", " : " ") + written + (map.items.length ? "" : " ") + text.slice(at)
  }
  const indent = indentOf(text, starts[0])
  if (indent === undefined) return
  const written = rest.map((key, i) => indent + "  ".repeat(i) + scalar(key, false) + ":" + (i === rest.length - 1 ? " " + scalar(value, false) : "") + "\n").join("")
  const order = path.length - rest.length ? entryOrder : siteOrder
  const before = map.items.filter(({ key }) => order.includes(plain(key)) ? order.indexOf(plain(key)) < order.indexOf(name) : !order.includes(name)).at(-1)
  const at = before ? lineAfter(text, endOf(text, before)) : starts[0] - indent.length
  return text.slice(0, at) + (at && text[at - 1] !== "\n" ? "\n" : "") + written + text.slice(at)
}

// The order of settings has no meaning, so it does not count as a difference.
const meaning = (value: unknown) => JSON.stringify(value, (_, inner) =>
  inner && typeof inner === "object" && !Array.isArray(inner) ? Object.fromEntries(Object.entries(inner).sort(([a], [b]) => (a < b ? -1 : 1))) : inner)

// change sets one setting, or removes it without a value. A result that would
// mean anything else is written by the YAML library instead, which keeps the
// comments but may lay the text out in its own way.
export function change(text: string, path: string[], value: Value | undefined): string {
  const doc = parse(text)
  if (value === undefined) {
    if (!doc.hasIn(path)) return text
    const parent = doc.getIn(path.slice(0, -1))
    if (path.length > 1 && isMap(parent) && parent.items.length === 1) return change(text, path.slice(0, -1), undefined)
  }
  const want = parse(text)
  if (value === undefined) want.deleteIn(path)
  else want.setIn(path, Array.isArray(value) ? want.createNode(value, { flow: true }) : value)
  const edited = splice(text, doc, path, value)
  if (edited !== undefined) {
    const check = parse(edited)
    if (!check.errors.length && meaning(check.toJS()) === meaning(want.toJS())) return edited
  }
  return want.toString({ lineWidth: 0 })
}

// addEntry adds chargers after the last ones, under a name that is free.
export function addEntry(text: string, model: string) {
  const taken = readSite(text)?.entries.map(({ name }) => name) ?? []
  let number = taken.length + 1
  while (taken.includes("group-" + number)) number++
  const name = "group-" + number
  const added = change(text, ["chargers", name, "model"], model)
  return { name, text: change(added, ["chargers", name, "id"], "") }
}
