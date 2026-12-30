import type { LogLine } from "./exchanges"

const tagFields = new Set(["idTag", "parentIdTag", "idToken", "additionalIdToken"])
// How the simulator's events name a tag.
const inEvent = /\btag (?!forgotten$)(.+?)(?= (?:is|rejected|accepted|could|at|while)\b|,|:|$)/g

// The server already hides passwords, keys and credentials in addresses.
// redacted also replaces tags, which belong to people, in lines that leave
// the page. The same tag gets the same name throughout, so that the exchanges
// of one session can still be told apart from another's.
export function redacted(lines: LogLine[]): LogLine[] {
  const names = new Map<string, string>()
  const name = (tag: string) => {
    if (!names.has(tag)) names.set(tag, "tag-" + (names.size + 1))
    return names.get(tag)!
  }

  function hide(value: unknown, field = ""): unknown {
    if (typeof value === "string") {
      if (tagFields.has(field)) return value && name(value)
      // A vendor's message can carry JSON as text.
      return /^\s*[[{]/.test(value) ? hideText(value) : value
    }
    if (Array.isArray(value)) return value.map((item) => hide(item))
    if (value && typeof value === "object") {
      return Object.fromEntries(Object.entries(value).map(([field, inner]) => [field, hide(inner, field)]))
    }
    return value
  }
  // A text without a tag stays as it was sent, to the letter.
  function hideText(text: string) {
    try {
      const value = JSON.parse(text)
      const safe = JSON.stringify(hide(value))
      return safe === JSON.stringify(value) ? text : safe
    } catch {
      return text
    }
  }
  return lines.map((line) => ({
    ...line, text: line.kind === "event" ? line.text.replace(inEvent, (_, tag) => "tag " + name(tag)) : hideText(line.text),
  }))
}

const marks = { event: "|", sent: ">", received: "<" }

// plain writes lines as "plugyard logs" prints them, and jsonLines as it does
// with --format json, with the site added.
export function plain(lines: LogLine[]) {
  return lines.map((line) => [line.time, line.site + "/" + line.id, marks[line.kind], line.text].join(" ") + "\n").join("")
}
export function jsonLines(lines: LogLine[]) {
  return lines.map(({ site, id, time, kind, text }) => {
    let message: unknown
    try {
      if (kind !== "event") message = JSON.parse(text)
    } catch { /* The text says what was sent. */ }
    return JSON.stringify({ time, site, chargePointId: id, kind, text, message }) + "\n"
  }).join("")
}
