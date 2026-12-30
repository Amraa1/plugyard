import { execFile, spawn } from "node:child_process"
import { once } from "node:events"
import { mkdir, mkdtemp, readFile, realpath, rm, writeFile } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join, resolve } from "node:path"
import { promisify } from "node:util"
import { expect, test as base } from "@playwright/test"
import { startCsms, type Csms } from "./csms"

const exe = resolve(process.platform === "win32" ? "../plugyard.exe" : "../plugyard")

export type Environment = {
  dir: string
  cli: (...args: string[]) => Promise<string>
  ps: () => Promise<Record<string, string>>
  // restartUI quits the Web UI, and opens a new one after meanwhile.
  restartUI: (meanwhile?: () => Promise<void>) => Promise<void>
}

// Two sites that both have CP-1 and CP-2, offline so that they need no CSMS.
export const test = base.extend<{ plugyard: Environment; csms: Csms; bay: Csms }>({
  csms: async ({}, use) => {
    const csms = await startCsms()
    await use(csms)
    await csms.close()
  },
  // A running site Bay of two chargers with two EVSEs each, one per OCPP
  // version. EVSE 2 has two connectors.
  bay: async ({ page, plugyard, csms }, use) => {
    const file = join(plugyard.dir, "Bay.yaml")
    const model = (version: string) => [
      "vendor: Acme", "model: Duo", "firmware: 1.0.0", "ocpp: " + JSON.stringify(version),
      "evses:",
      "  - { id: 1, maxPower: 50kW, connectors: [{ id: 1, type: CCS2 }] }",
      "  - { id: 2, maxPower: 50kW, connectors: [{ id: 1, type: CCS2 }, { id: 2, type: CHAdeMO }] }",
      "settings: { meterValueSampleInterval: 1s }",
    ].join("\n")
    await writeFile(join(plugyard.dir, "v16.Chargerfile"), model("1.6"))
    await writeFile(join(plugyard.dir, "v201.Chargerfile"), model("2.0.1"))
    await writeFile(file, [
      "name: Bay", "csms: { url: " + csms.url + " }", "speed: 10",
      "evs: { van: { battery: 100kWh, soc: 50% } }",
      "chargers:",
      "  bay-16: { model: ./v16.Chargerfile, id: V16 }",
      "  bay-201: { model: ./v201.Chargerfile, id: V201 }",
    ].join("\n"))
    await plugyard.cli("site", "up", "-f", file, "-d")
    await expect.poll(() => csms.messages.filter((m) => m.action === "BootNotification").length).toBe(2)
    // The Web UI looks for sites that a terminal started every 5 seconds.
    await expect(page.getByRole("button", { name: /Bay Running/ })).toBeVisible({ timeout: 15000 })
    await use(csms)
  },
  plugyard: async ({ page }, use) => {
    // The Web UI shows the full name of a folder that Windows gave a short one.
    const dir = await realpath(await mkdtemp(join(tmpdir(), "py-")))
    // The default workspace is in the home folder.
    const home = join(dir, "home")
    await mkdir(home)
    const env = { ...process.env, PLUGYARD_DATA_DIR: dir, HOME: home, USERPROFILE: home }
    const cli = async (...args: string[]) =>
      (await promisify(execFile)(exe, args, { env, timeout: 30000 }).catch((error) => {
        throw new Error(args.join(" ") + ": " + error.stdout + error.stderr)
      })).stdout
    const model = await readFile("../examples/Chargerfile", "utf8")
    await writeFile(join(dir, "Chargerfile"), model.replace("settings:", "settings:\n  allowOfflineUnknownTag: true"))
    for (const site of ["North", "South"]) {
      const file = join(dir, site + ".yaml")
      await writeFile(file, [
        "name: " + site,
        "csms: {url: ws://localhost:9001/private}",
        "chargers:",
        ...[1, 2].flatMap((n) => [
          `  ${site.toLowerCase()}-${n}:`,
          "    model: ./Chargerfile",
          "    id: CP-" + n,
          "    state: { connection: offline }",
        ]),
      ].join("\n"))
      await cli("site", "up", "-f", file, "--no-start")
    }
    // launch starts the Web UI and opens it, and answers with how to quit it.
    const launch = async () => {
      const server = spawn(exe, ["ui", "--no-open"], { env })
      const exited = once(server, "exit")
      let output = ""
      for (const stream of [server.stdout, server.stderr]) stream.on("data", (data) => (output += data))
      await expect.poll(() => output).toMatch(/file:\/\/\S+\.html/)
      await page.goto(output.match(/file:\/\/\S+\.html/)![0])
      // The file forwards to the Web UI. Playwright can miss the requests of a
      // page when a test sets a route while the browser still changes pages.
      await page.waitForURL(/^http:/)
      return async () => {
        if (server.exitCode === null) server.kill()
        await exited
      }
    }
    const violations: string[] = []
    page.on("console", (message) => {
      if (/content security policy/i.test(message.text())) violations.push(message.text())
    })
    let quit = await launch()
    try {
      await use({
        dir, cli,
        restartUI: async (meanwhile) => {
          await quit()
          await meanwhile?.()
          quit = await launch()
        },
        // The state of every charger, by site and charge point ID.
        ps: async () => Object.fromEntries((await cli("ps", "-a", "--format", "json")).trim().split("\n")
          .filter(Boolean).map((line) => JSON.parse(line)).map((c) => [c.site + "/" + c.chargePointId, c.state])),
      })
      expect(violations).toEqual([])
    } finally {
      await page.close()
      const left = (await cli("ps", "--format", "json")).trim().split("\n").filter(Boolean).map((line) => JSON.parse(line).site)
      await Promise.all([...new Set(left)].map((site) => cli("site", "stop", "-s", site).catch(() => {})))
      await quit()
      await rm(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 })
    }
  },
})
