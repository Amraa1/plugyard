import { execFile, spawn } from "node:child_process"
import { once } from "node:events"
import { mkdtemp, rm } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join, resolve } from "node:path"
import { promisify } from "node:util"
import { expect, test as base, type Page } from "@playwright/test"

const exe = resolve(process.platform === "win32" ? "../plugyard.exe" : "../plugyard")

// An environment without sites, and a CLI for it.
const test = base.extend<{ cli: (...args: string[]) => Promise<string> }>({
  cli: async ({ page }, use) => {
    const dir = await mkdtemp(join(tmpdir(), "py-"))
    const env = { ...process.env, PLUGYARD_DATA_DIR: dir }
    const cli = async (...args: string[]) =>
      (await promisify(execFile)(exe, args, { env, timeout: 30000 })).stdout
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
      await use(cli)
      expect(violations).toEqual([])
    } finally {
      await page.close()
      await cli("site", "stop", "-s", "CP-1").catch(() => {})
      if (server.exitCode === null) server.kill()
      await exited
      await rm(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 })
    }
  },
})

async function open(page: Page) {
  await page.getByRole("link", { name: "Create", exact: true }).click()
  await expect(page.getByRole("heading", { level: 1, name: "Create charger" })).toBeFocused()
}
const button = (page: Page, name: string) => page.getByRole("button", { name, exact: true })

test("a charger is created stopped, then started, and the CLI sees it", async ({ page, cli }) => {
  test.setTimeout(60000)
  await open(page)
  await expect(page.getByText("Enter an ID and a URL to see the full address.")).toBeVisible()
  await page.getByLabel("Charge point ID").fill("CP-1")
  await page.getByLabel("CSMS URL").fill("ws://localhost:9001/ocpp")
  await expect(page.getByRole("status", { name: "Connects to" })).toHaveText("ws://localhost:9001/ocpp/CP-1")
  await page.getByLabel("Model", { exact: true }).selectOption({ label: "DC 50 kW · CCS2" })
  await expect(page.getByText("This model speaks OCPP 1.6J.")).toBeVisible()
  await button(page, "Create").click()

  await expect(page.getByText("CP-1 is created and stopped.")).toBeVisible()
  await expect(page.getByRole("button", { name: /CP-1 Stopped/ })).toHaveAttribute("aria-pressed", "true")
  const [charger] = (await cli("ps", "-a", "--format", "json")).trim().split("\n").map((line) => JSON.parse(line))
  expect(charger).toMatchObject({ site: "CP-1", chargePointId: "CP-1", state: "stopped", ocpp: { version: "1.6" } })

  await button(page, "Start site").click()
  await expect(page.getByText("CP-1 is running.")).toBeVisible({ timeout: 20000 })
  expect(await cli("ps")).toContain("CP-1")
})

test("invalid input is explained and kept, and a second click creates nothing more", async ({ page, cli }) => {
  test.setTimeout(60000)
  await open(page)
  await button(page, "Create & start").click()
  await expect(page.getByText("Fill in this field.")).toHaveCount(3)
  await expect(page.getByLabel("Charge point ID")).toBeFocused()

  await page.getByLabel("Charge point ID").fill("CP-1")
  await page.getByLabel("CSMS URL").fill("http://localhost:9001")
  await page.getByLabel("Model", { exact: true }).selectOption({ label: "AC 22 kW · Type2" })
  await page.getByText("Advanced settings").click()
  await page.getByLabel("Simulation speed").fill("fast")
  await page.getByText("Advanced settings").click()
  await button(page, "Create & start").click()
  await expect(page.getByText("Start the URL with ws:// or wss://.")).toBeVisible()
  // The section opens again for the mistake inside it.
  await expect(page.getByText("Enter a number above 0.")).toBeVisible()
  await expect(page.getByLabel("CSMS URL")).toHaveValue("http://localhost:9001")
  expect((await cli("sites", "-a"))).not.toContain("CP-1")

  await page.getByLabel("CSMS URL").fill("ws://localhost:9001")
  await page.getByLabel("Simulation speed").fill("10")

  // A lost answer keeps the form, and trying again is safe.
  await page.route("**/_ui/chargers", async (route) => {
    await route.fetch()
    await route.abort()
  }, { times: 1 })
  await button(page, "Create").click()
  await expect(page.getByRole("alert")).toContainText("Could not confirm")
  await expect(page.getByLabel("Charge point ID")).toHaveValue("CP-1")

  let requests = 0
  page.on("request", (request) => {
    if (request.method() === "POST" && request.url().endsWith("/_ui/chargers")) requests++
  })
  await button(page, "Create & start").dblclick()
  await expect(page.getByText("CP-1 is created and running.")).toBeVisible({ timeout: 20000 })
  expect(requests).toBe(1)
  expect((await cli("ps", "--format", "json")).trim().split("\n")).toHaveLength(1)

  // The same ID with other settings is refused and the form stays.
  await open(page)
  await page.getByLabel("Charge point ID").fill("CP-1")
  await page.getByLabel("CSMS URL").fill("ws://elsewhere")
  await page.getByLabel("Model", { exact: true }).selectOption({ label: "AC 7.4 kW · Type2" })
  await button(page, "Create").click()
  await expect(page.getByRole("alert")).toContainText("CP-1 already exists.")
  await expect(page.getByLabel("CSMS URL")).toHaveValue("ws://elsewhere")

  await page.setViewportSize({ width: 360, height: 720 })
  expect(await page.evaluate(() => document.body.scrollWidth)).toBe(360)
})

test("saved connection defaults fill the form", async ({ page, cli }) => {
  await page.getByRole("navigation").getByRole("link", { name: "Preferences" }).click()
  await page.getByLabel("CSMS URL").fill("ws://localhost:9000/ocpp")
  await page.getByRole("radio", { name: "OCPP 2.0.1" }).check()
  await button(page, "Save").click()
  await expect(page.getByText("Preferences saved.")).toBeVisible()
  await open(page)
  await expect(page.getByLabel("CSMS URL")).toHaveValue("ws://localhost:9000/ocpp")
  await expect(page.getByLabel("Model", { exact: true }).locator("optgroup").first()).toHaveAttribute("label", "OCPP 2.0.1")
  await page.reload()
  await expect(page.getByLabel("CSMS URL")).toHaveValue("ws://localhost:9000/ocpp")
  expect(await cli("sites", "-a")).not.toContain("CP-")
})
