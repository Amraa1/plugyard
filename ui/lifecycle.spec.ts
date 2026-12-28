import { execFile, spawn } from "node:child_process"
import { once } from "node:events"
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join, resolve } from "node:path"
import { promisify } from "node:util"
import { expect, test as base, type Page } from "@playwright/test"

const exe = resolve(process.platform === "win32" ? "../plugyard.exe" : "../plugyard")

type Environment = {
  cli: (...args: string[]) => Promise<string>
  ps: () => Promise<Record<string, string>>
}

// Two sites that both have CP-1 and CP-2, offline so that they need no CSMS.
const test = base.extend<{ plugyard: Environment }>({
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
        cli,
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

const siteAction = (page: Page, name: string) =>
  page.getByRole("group", { name: "Site actions" }).getByRole("button", { name })
const chargerAction = (page: Page, name: string) =>
  page.getByRole("group", { name: "Selected chargers" }).getByRole("button", { name })
const dialog = (page: Page) => page.getByRole("dialog")

test("a site starts, and stopping it names the transaction that ends", async ({ page, plugyard }) => {
  test.setTimeout(60000)
  await siteAction(page, "Start site").click()
  await expect(page.getByText("North is running.")).toBeVisible({ timeout: 20000 })
  await expect(page.getByRole("button", { name: /North Running/ })).toBeVisible()
  await expect(page.getByRole("button", { name: /South Stopped/ })).toBeVisible()

  await plugyard.cli("exec", "-s", "North", "CP-1", "plug", "-n", "1")
  // Offline, this command waits for a CSMS until the charger stops.
  const tap = plugyard.cli("exec", "-s", "North", "CP-1", "tap", "04A1B2C3", "-n", "1").catch(() => {})
  await expect.poll(() => plugyard.cli("ps", "-s", "North", "--format", "json")).toContain('"transactionRunning":true')
  const before = await plugyard.ps()
  await siteAction(page, "Stop site").click()
  await expect(dialog(page).getByRole("heading", { name: "Stop North?" })).toBeVisible()
  await expect(dialog(page).getByText("1 active transaction will end.")).toBeVisible()
  await expect(dialog(page).getByRole("listitem").filter({ hasText: "CP-1" })).toContainText("Transaction on EVSE 1")
  await expect(dialog(page).getByText(/Saved state is kept/)).toBeVisible()

  // Cancelling in either way changes nothing and returns to the button.
  await page.keyboard.press("Escape")
  await expect(dialog(page)).toHaveCount(0)
  await expect(siteAction(page, "Stop site")).toBeFocused()
  await siteAction(page, "Stop site").click()
  await dialog(page).getByRole("button", { name: "Cancel" }).click()
  expect(await plugyard.ps()).toEqual(before)
  expect(await plugyard.cli("ps", "-s", "North", "--format", "json")).toContain('"transactionRunning":true')

  await siteAction(page, "Stop site").click()
  await dialog(page).getByRole("button", { name: "Stop" }).click()
  await expect(page.getByText("North is stopped.")).toBeVisible({ timeout: 20000 })
  await expect(page.getByRole("button", { name: /North Stopped/ })).toBeVisible()
  expect((await plugyard.ps())["North/CP-1"]).toBe("stopped")
  await tap
})

test("actions on chosen chargers leave the same ID on another site alone", async ({ page, plugyard }) => {
  test.setTimeout(90000)
  await plugyard.cli("site", "start", "-s", "North")
  await plugyard.cli("site", "start", "-s", "South")
  await expect(page.getByRole("button", { name: /South Running/ })).toBeVisible({ timeout: 20000 })
  await page.getByRole("button", { name: /South Running/ }).click()

  await page.getByRole("checkbox", { name: "Select CP-1" }).check()
  await chargerAction(page, "Restart").click()
  await expect(dialog(page).getByText("On site South")).toBeVisible()
  await expect(dialog(page).getByRole("listitem")).toHaveCount(1)
  await dialog(page).getByRole("button", { name: "Restart" }).click()
  await expect(page.getByText("Restarted 1 charger on South.")).toBeVisible()

  await page.getByRole("checkbox", { name: "Select CP-1" }).check()
  await chargerAction(page, "Stop").click()
  await dialog(page).getByRole("button", { name: "Stop" }).click()
  await expect(page.getByText("Stopped 1 charger on South.")).toBeVisible()
  expect(await plugyard.ps()).toEqual({
    "North/CP-1": "offline", "North/CP-2": "offline", "South/CP-1": "stopped", "South/CP-2": "offline",
  })

  // A stopped charger can start or be removed, a running one cannot start.
  await page.getByRole("checkbox", { name: "Select CP-1" }).check()
  await expect(chargerAction(page, "Stop")).toHaveCount(0)
  await chargerAction(page, "Start").click()
  await expect(page.getByText("Started 1 charger on South.")).toBeVisible()

  await page.getByRole("checkbox", { name: "Select CP-1" }).check()
  await chargerAction(page, "Remove").click()
  await expect(dialog(page).getByText(/cannot be undone/)).toBeVisible()
  await dialog(page).getByRole("button", { name: "Remove" }).click()
  await expect(page.getByText("Removed 1 charger from South.")).toBeVisible()
  await expect(page.getByRole("checkbox", { name: "Select CP-1" })).toHaveCount(0)
  expect(await plugyard.ps()).toEqual({
    "North/CP-1": "offline", "North/CP-2": "offline", "South/CP-2": "offline",
  })
})

test("a running site can be removed with its saved state", async ({ page, plugyard }) => {
  test.setTimeout(60000)
  await plugyard.cli("site", "start", "-s", "North")
  await expect(page.getByRole("button", { name: /North Running/ })).toBeVisible({ timeout: 20000 })
  await siteAction(page, "Remove site").click()
  await dialog(page).getByRole("radio", { name: /Delete saved state/ }).check()
  await dialog(page).getByRole("button", { name: "Remove" }).click()
  await expect(page.getByText("North is removed.")).toBeVisible({ timeout: 20000 })
  expect(await plugyard.ps()).toEqual({ "South/CP-1": "stopped", "South/CP-2": "stopped" })
})

test("removing a site keeps its saved state unless the user chooses to delete it", async ({ page, plugyard }) => {
  test.setTimeout(60000)
  await siteAction(page, "Remove site").click()
  await expect(dialog(page).getByRole("radio", { name: /Keep saved state/ })).toBeChecked()
  await dialog(page).getByRole("button", { name: "Remove" }).click()
  await expect(page.getByText("North is removed.")).toBeVisible()
  expect(await plugyard.cli("sites", "-a")).toMatch(/North\s+down/i)

  await siteAction(page, "Remove site").click()
  await dialog(page).getByRole("radio", { name: /Delete saved state/ }).check()
  await dialog(page).getByRole("button", { name: "Remove" }).click()
  await expect(page.getByText("South is removed.")).toBeVisible()
  expect(await plugyard.cli("sites", "-a")).not.toContain("South")
})

test("a failure is explained and never retried", async ({ page, plugyard }) => {
  test.setTimeout(60000)
  await plugyard.cli("site", "start", "-s", "North")
  await expect(page.getByRole("button", { name: /North Running/ })).toBeVisible({ timeout: 20000 })
  let requests = 0
  const answer = async (reply: { status: number; json: unknown } | undefined) => {
    await page.unroute("**/_ui/**/power")
    await page.route("**/_ui/**/power", (route) => {
      requests++
      return reply ? route.fulfill(reply) : route.abort()
    })
  }
  const stop = async () => {
    await siteAction(page, "Stop site").click()
    await dialog(page).getByRole("button", { name: "Stop" }).click()
  }

  await answer({ status: 409, json: { kind: "version_conflict", message: 'site "North" is run by a different version' } })
  await stop()
  await expect(page.getByRole("alert")).toContainText("Another version of Plugyard")
  await expect(page.getByRole("alert")).toContainText('site "North" is run by a different version')

  await answer(undefined)
  await stop()
  await expect(page.getByRole("alert")).toContainText("Could not confirm the result")

  await answer({ status: 200, json: { results: [
    { site: "North", id: "CP-1", outcome: "succeeded", message: "restarted" },
    { site: "North", id: "CP-2", outcome: "unknown", message: "no answer" },
  ] } })
  await siteAction(page, "Restart site").click()
  await dialog(page).getByRole("button", { name: "Restart" }).click()
  await expect(page.getByRole("alert")).toContainText("1 of 2 chargers on North succeeded.")
  await expect(page.getByRole("alert")).toContainText("CP-2 may have changed.")
  expect(requests).toBe(3)
  expect((await plugyard.ps())["North/CP-1"]).toBe("offline")

  await page.setViewportSize({ width: 360, height: 720 })
  await page.getByRole("checkbox", { name: "Select all chargers" }).check()
  expect(await page.evaluate(() => document.body.scrollWidth)).toBe(360)
  await chargerAction(page, "Stop").click()
  await expect(dialog(page).getByRole("button", { name: "Cancel" })).toBeInViewport()
})
