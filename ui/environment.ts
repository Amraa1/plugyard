import { execFile, spawn } from "node:child_process"
import { once } from "node:events"
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join, resolve } from "node:path"
import { promisify } from "node:util"
import { expect, test as base } from "@playwright/test"

const exe = resolve(process.platform === "win32" ? "../plugyard.exe" : "../plugyard")

export type Environment = {
  dir: string
  cli: (...args: string[]) => Promise<string>
  ps: () => Promise<Record<string, string>>
}

// Two sites that both have CP-1 and CP-2, offline so that they need no CSMS.
export const test = base.extend<{ plugyard: Environment }>({
  plugyard: async ({ page }, use) => {
    const dir = await mkdtemp(join(tmpdir(), "py-"))
    const env = { ...process.env, PLUGYARD_DATA_DIR: dir }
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
    const server = spawn(exe, ["ui", "--no-open"], { env })
    const exited = once(server, "exit")
    let output = ""
    for (const stream of [server.stdout, server.stderr]) stream.on("data", (data) => (output += data))
    await expect.poll(() => output).toMatch(/file:\/\/\S+\.html/)
    const violations: string[] = []
    page.on("console", (message) => {
      if (/content security policy/i.test(message.text())) violations.push(message.text())
    })
    await page.goto(output.match(/file:\/\/\S+\.html/)![0])
    try {
      await use({
        dir, cli,
        // The state of every charger, by site and charge point ID.
        ps: async () => Object.fromEntries((await cli("ps", "-a", "--format", "json")).trim().split("\n")
          .filter(Boolean).map((line) => JSON.parse(line)).map((c) => [c.site + "/" + c.chargePointId, c.state])),
      })
      expect(violations).toEqual([])
    } finally {
      await page.close()
      for (const site of ["North", "South"]) await cli("site", "stop", "-s", site).catch(() => {})
      if (server.exitCode === null) server.kill()
      await exited
      await rm(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 })
    }
  },
})
