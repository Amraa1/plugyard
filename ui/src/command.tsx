import { useState } from "react"
import { ChevronRight, Copy } from "lucide-react"
import { Button } from "@/components/ui/button"
import type { ActionRequest } from "./drive"
import type { Op } from "./lifecycle"
import { format, messages } from "./messages"
import type { ChargerRef } from "./router"

const text = messages.command

// The browser runs on the computer whose terminal the user would open.
const windows = /Windows/.test(navigator.userAgent)

// quote makes one argument mean itself. Double quotes work in every shell for
// a text without special characters. Others need the rules of PowerShell or
// of a Unix shell.
export function quote(argument: string) {
  if (/^[\w+=:./%-]+$/.test(argument)) return argument
  if (/^[^"$\`\\!\u201c-\u201e]+$/.test(argument)) return '"' + argument + '"'
  return "'" + argument.replaceAll("'", windows ? "''" : "'\\''") + "'"
}

const line = (...argv: (string | false | undefined)[]) =>
  ["plugyard", ...argv.filter((argument) => typeof argument === "string")].map(quote).join(" ")

// The CLI takes patterns, so an ID with their characters must escape them.
const literal = (id: string) => id.replace(/[*?[\]\\]/g, "\\$&")

// execCommands reproduces an action. The CLI takes one charger or pattern at
// a time, so each charger gets a line of its own.
export function execCommands(chargers: ChargerRef[], request: ActionRequest) {
  const { action, evse, connector, tag, preset, ev, fault, seconds, fail } = request
  const flags: (string | undefined)[] = []
  if (evse) flags.push("--evse", String(evse))
  if (connector) flags.push("-n", String(connector))
  if (preset) flags.push("--ev", preset)
  if (ev) {
    flags.push("--battery", ev.batteryKwh + "kWh", "--soc", ev.soc + "%", "--target-soc", ev.targetSoc + "%", "--curve", ev.curve)
    if (ev.maxPowerKw) flags.push("--max-power", ev.maxPowerKw + "kW")
  }
  if (fault?.info) flags.push("--info", fault.info)
  if (fault?.vendorCode) flags.push("--vendor-code", fault.vendorCode)
  if (fault?.stopsCharging !== undefined) flags.push(fault.stopsCharging ? "--stops-charging" : "--keeps-charging")
  if (seconds) flags.push("--for", seconds + "s")
  // Everything after "--" is an argument, also a tag that starts with a dash.
  return chargers.map(({ site, id }) => {
    const argument = tag ?? fault?.kind ?? fail
    return argument?.startsWith("-") || id.startsWith("-")
      ? line("exec", "-s", site, ...flags, "--", literal(id), action, argument)
      : line("exec", literal(id), action, argument, "-s", site, ...flags)
  })
}

const verbs: Record<Op, string> = { start: "start", stop: "stop", restart: "restart", kill: "kill", remove: "rm" }

// powerCommands reproduces a lifecycle operation, with one line per site.
export function powerCommands(op: Op, chargers: ChargerRef[], force: boolean) {
  const sites = new Map<string, string[]>()
  for (const { site, id } of chargers) sites.set(site, [...(sites.get(site) ?? []), literal(id)])
  return [...sites].map(([site, ids]) =>
    line(verbs[op], "-s", site, force && "-f", ids.some((id) => id.startsWith("-")) && "--", ...ids))
}

export function siteCommand(op: "start" | "stop" | "remove", site: string, reset: boolean) {
  return op === "remove" ? line("site", "down", "-s", site, reset && "--reset") : line("site", op, "-s", site)
}

// applyCommands reproduces applying a site file to a site that may be running.
export function applyCommands(site: string, path: string, running: boolean, loses: boolean) {
  return [...(running ? [siteCommand("stop", site, false)] : []), line("site", "up", "-d", "-f", path, loses && "-y")]
}

// scenarioCommand reproduces a run of a scenario file.
export function scenarioCommand(path: string, site: string, { speed, from, to, failFast }: { speed: string; from: string; to: string; failFast: boolean }) {
  const flag = (name: string, value: string) => (value.trim() ? [name, value.trim()] : [])
  return line("scenario", "run", path, "-s", site, ...flag("--speed", speed), ...flag("--from", from), ...flag("--to", to), failFast && "--fail-fast", "-d")
}

// runCommands follows a run and, while it is active, ends it.
export function runCommands(id: string, active: boolean) {
  return [line("scenario", "attach", id), ...(active ? [line("scenario", "cancel", id)] : [])]
}

export type NewCharger = { id: string; csmsUrl: string; name: string; speed: string; insecureSkipVerify: boolean }

// runCommand reproduces the creation of a charger. It returns nothing for an
// address that could show a password.
export function runCommand({ id, csmsUrl, name, speed, insecureSkipVerify }: NewCharger, start: boolean, chargerfile = "Chargerfile") {
  if (!id.trim() || !csmsUrl.trim() || /[@?#]/.test(csmsUrl)) return ""
  return line("run", chargerfile, "--csms", csmsUrl.trim(), "--id", id.trim(), ...(name.trim() ? ["--name", name.trim()] : []),
    ...(speed.trim() && speed.trim() !== "1" ? ["--speed", speed.trim()] : []), insecureSkipVerify && "--insecure-skip-verify",
    start ? "-d" : "--no-start")
}

// Commands shows how to do the same from a terminal. It is text to read and
// copy, and nothing runs it.
export function Commands({ lines, note }: { lines: string[]; note?: string }) {
  const [copied, setCopied] = useState("")
  const all = lines.join("\n")
  return (
    <details className="disrupt commands">
      <summary><ChevronRight size={14} />{text.show}</summary>
      {lines.length > 0 && (
        <div className="relative rounded-md border bg-muted">
          <pre tabIndex={0} aria-label={text.label} className="max-h-40 overflow-auto p-3 pr-12 font-mono text-xs whitespace-pre-wrap break-all">{all}</pre>
          <Button type="button" variant="ghost" size="icon-sm" className="absolute top-1 right-1" title={text.copy} aria-label={text.copy}
            onClick={() => void navigator.clipboard.writeText(all).then(() => setCopied(all), () => {})}><Copy /></Button>
        </div>
      )}
      <p aria-live="polite">
        {copied === all && all ? text.copied + " " : ""}{note}{note && lines.length > 0 ? " " : ""}
        {lines.length > 0 && format(text.shell, { shell: windows ? "PowerShell" : "sh" })}
      </p>
    </details>
  )
}
