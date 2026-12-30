import { execFile, spawn } from "node:child_process"
import { once } from "node:events"
import { mkdtemp, readdir, rm, writeFile } from "node:fs/promises"
import { createServer, type Server } from "node:net"
import { tmpdir } from "node:os"
import { join, resolve } from "node:path"
import { promisify } from "node:util"
import { expect, test as base, type Page } from "@playwright/test"

const exe = resolve(process.platform === "win32" ? "../plugyard.exe" : "../plugyard")

class Environment {
  readonly env: NodeJS.ProcessEnv
  private stop?: () => Promise<void>
  constructor(readonly dir: string) {
    this.env = { ...process.env, PLUGYARD_DATA_DIR: dir }
  }
  cli(...args: string[]) {
    return promisify(execFile)(exe, args, { env: this.env, timeout: 10000 })
  }
  // Starts the UI and returns the address of a file that opens an authorized tab.
  async start(...args: string[]) {
    const server = spawn(exe, ["ui", "--no-open", ...args], { env: this.env })
    const exited = once(server, "exit")
    let output = ""
    for (const stream of [server.stdout, server.stderr]) stream.on("data", (data) => (output += data))
    this.stop = async () => {
      if (server.exitCode === null) server.kill()
      await exited
      this.stop = undefined
    }
    await expect.poll(() => output).toMatch(/file:\/\/\S+\.html/)
    return output.match(/file:\/\/\S+\.html/)![0]
  }
  async quit() {
    await this.stop?.()
  }
  async home() {
    return join(this.dir, (await readdir(this.dir)).find((name) => name.startsWith("ui-"))!)
  }
}

const test = base.extend<{ plugyard: Environment }>({
  plugyard: async ({}, use) => {
    const dir = await mkdtemp(join(tmpdir(), "py-"))
    const environment = new Environment(dir)
    await use(environment)
    await environment.quit()
    await rm(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 })
  },
})

async function hold(port: number) {
  const server = createServer()
  await new Promise<void>((done, fail) => server.once("error", fail).listen(port, "127.0.0.1", done))
  return server
}
const release = (server: Server) => new Promise((done) => server.close(done))

async function openPreferences(page: Page) {
  await page.getByRole("navigation").getByRole("link", { name: "Preferences" }).click()
  await expect(page.getByRole("heading", { level: 1, name: "Preferences" })).toBeFocused()
}

test("preferences survive a restart on another port without changing CLI defaults", async ({ page, plugyard }) => {
  const probe = await hold(0)
  const port = (probe.address() as { port: number }).port
  await release(probe)

  await page.goto(await plugyard.start())
  await openPreferences(page)
  await page.getByRole("radio", { name: "Dark" }).check()
  await page.getByRole("radio", { name: "Collapsed" }).check()
  await expect(page.getByRole("button", { name: "Expand sidebar" })).toBeVisible()
  await page.getByLabel("CSMS URL").fill("ws://localhost:9000/ocpp")
  await page.getByRole("radio", { name: "OCPP 2.0.1" }).check()
  await page.getByLabel("Port").fill(String(port))
  await page.getByRole("button", { name: "Save" }).click()
  await expect(page.getByText("Preferences saved.")).toBeVisible()
  await plugyard.quit()

  const busy = await hold(port)
  try {
    await page.goto(await plugyard.start())
    await expect(page.getByText(`Port ${port} was unavailable. Using`)).toBeVisible()
    expect(Number(new URL(page.url()).port)).toBeGreaterThan(port)
    await expect(page.locator("html")).toHaveCSS("color-scheme", "dark")
    await expect(page.getByRole("button", { name: "Expand sidebar" })).toBeVisible()
    await openPreferences(page)
    await expect(page.getByLabel("CSMS URL")).toHaveValue("ws://localhost:9000/ocpp")
    await expect(page.getByRole("radio", { name: "OCPP 2.0.1" })).toBeChecked()
    await expect(page.getByLabel("Port")).toHaveValue(String(port))
    await expect(plugyard.cli("run", resolve("../examples/Chargerfile"), "--id", "CP-1")).rejects.toThrow(/csms/)
  } finally {
    await release(busy)
  }

  await page.getByRole("button", { name: "Reset connection defaults" }).click()
  await expect(page.getByLabel("CSMS URL")).toHaveValue("")
  await expect(page.getByRole("radio", { name: "OCPP 1.6J" })).toBeChecked()
  await expect(page.getByLabel("Port")).toHaveValue(String(port))
})

test("a rejected value is explained and stays in the form", async ({ page, plugyard }) => {
  await page.goto(await plugyard.start())
  await openPreferences(page)
  const url = page.getByLabel("CSMS URL")
  await url.fill("ws://user:secret@localhost:9000/ocpp")
  await page.getByLabel("Port").fill("99999")
  await page.getByRole("button", { name: "Save" }).click()
  await expect(url).toHaveAccessibleDescription(/user name or password/)
  await expect(url).toHaveValue("ws://user:secret@localhost:9000/ocpp")
  await expect(url).toBeFocused()
  await expect(page.getByLabel("Port")).toHaveAccessibleDescription(/between 1 and 65535/)
  await page.reload()
  await expect(url).toHaveValue("")
})

test("two tabs share saved preferences and keep unsaved edits", async ({ page, context, plugyard }) => {
  await page.goto(await plugyard.start())
  const second = await context.newPage()
  await second.goto((await plugyard.cli("ui", "--no-open")).stdout.match(/file:\/\/\S+\.html/)![0])
  await openPreferences(page)
  await openPreferences(second)

  await page.getByLabel("CSMS URL").fill("ws://unsaved")
  await second.getByRole("radio", { name: "Dark" }).check()
  await expect(page.locator("html")).toHaveCSS("color-scheme", "dark")
  await second.getByLabel("CSMS URL").fill("ws://saved")
  await second.getByRole("button", { name: "Save" }).click()
  await expect(page.getByText("The saved value changed to ws://saved")).toBeVisible()
  await expect(page.getByLabel("CSMS URL")).toHaveValue("ws://unsaved")
  await page.getByRole("button", { name: "Use saved value" }).click()
  await expect(page.getByLabel("CSMS URL")).toHaveValue("ws://saved")
  await expect(page.getByLabel("CSMS URL")).toBeFocused()
})

test("a damaged file is reported and does not prevent startup", async ({ page, plugyard }) => {
  await plugyard.start()
  await plugyard.quit()
  const home = await plugyard.home()
  await writeFile(join(home, "preferences.json"), "{ not json")
  await page.goto(await plugyard.start())
  await expect(page.getByText(/preferences file is damaged/)).toBeVisible()
  await page.getByRole("button", { name: "Use dark theme" }).click()
  await expect(page.getByText(/preferences file is damaged/)).toHaveCount(0)
  expect(await readdir(home)).toContain("preferences.damaged-1.json")
})

test("pages work by address, keyboard and at 360 px", async ({ page, plugyard }) => {
  const problems: string[] = []
  page.on("console", (message) => message.type() === "error" && problems.push(message.text()))
  page.on("pageerror", (error) => problems.push(error.message))
  await page.goto(await plugyard.start())
  await expect(page.getByText(/^Simulate EV chargers and test them against your CSMS/)).toBeVisible()

  await page.keyboard.press("Tab")
  await expect(page.getByRole("link", { name: "Skip to content" })).toBeFocused()
  await page.keyboard.press("Enter")
  await expect(page.getByRole("main")).toBeFocused()

  await openPreferences(page)
  await expect(page).toHaveTitle("Preferences · Plugyard")
  await page.reload()
  await expect(page.getByRole("heading", { level: 1, name: "Preferences" })).toBeVisible()
  await page.getByRole("link", { name: "Help" }).focus()
  await page.keyboard.press("Enter")
  await expect(page.getByRole("heading", { level: 1, name: "Help" })).toBeFocused()
  await expect(page.getByRole("link", { name: "Help" })).toHaveAttribute("aria-current", "page")
  await page.goBack()
  await expect(page.getByRole("heading", { level: 1, name: "Preferences" })).toBeFocused()

  await page.setViewportSize({ width: 360, height: 720 })
  const menu = page.getByRole("button", { name: "Open navigation" })
  await menu.focus()
  await page.keyboard.press("Enter")
  await expect(page.getByRole("dialog").getByRole("link", { name: "Overview" })).toBeVisible()
  await page.screenshot({ path: "test-results/menu.png" })
  await page.keyboard.press("Escape")
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await expect(menu).toBeFocused()
  await expect(page.getByLabel("CSMS URL")).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)
  await page.screenshot({ path: "test-results/preferences-mobile.png", fullPage: true })
  await menu.click()
  await page.getByRole("dialog").getByRole("link", { name: "Help" }).click()
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await expect(page.getByRole("heading", { level: 1, name: "Help" })).toBeFocused()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)

  await menu.click()
  await page.setViewportSize({ width: 1280, height: 800 })
  await expect(page.getByRole("dialog")).toHaveCount(0)
  await openPreferences(page)
  await page.screenshot({ path: "test-results/preferences.png", fullPage: true })
  expect(problems).toEqual([])
})

test("an edit that was undone does not overwrite another tab", async ({ page, context, plugyard }) => {
  await page.goto(await plugyard.start())
  const second = await context.newPage()
  await second.goto((await plugyard.cli("ui", "--no-open")).stdout.match(/file:\/\/\S+\.html/)![0])
  await openPreferences(page)
  await openPreferences(second)
  await page.getByRole("radio", { name: "OCPP 2.0.1" }).check()
  await page.getByRole("radio", { name: "OCPP 1.6J" }).check()
  await second.getByRole("radio", { name: "OCPP 2.0.1" }).check()
  await second.getByRole("button", { name: "Save" }).click()
  await expect(page.getByRole("radio", { name: "OCPP 2.0.1" })).toBeChecked()
  await page.getByLabel("CSMS URL").fill("ws://localhost:9000")
  await page.getByRole("button", { name: "Save" }).click()
  await expect(page.getByText("Preferences saved.")).toBeVisible()
  await second.reload()
  await expect(second.getByRole("radio", { name: "OCPP 2.0.1" })).toBeChecked()
})

test("the last of several quick choices is saved", async ({ page, plugyard }) => {
  await page.goto(await plugyard.start())
  await openPreferences(page)
  let first = true
  await page.route("**/_ui/preferences", async (route) => {
    if (first) {
      first = false
      await new Promise((done) => setTimeout(done, 400))
    }
    await route.continue()
  })
  await page.getByRole("radio", { name: "Light" }).check()
  await page.getByRole("radio", { name: "Dark" }).check()
  await page.waitForTimeout(900)
  await page.unroute("**/_ui/preferences")
  await page.reload()
  await expect(page.getByRole("radio", { name: "Dark" })).toBeChecked()
})

test("a failed read or an expired session keeps the page usable", async ({ page, plugyard }) => {
  await page.goto(await plugyard.start())
  await openPreferences(page)
  const url = page.getByLabel("CSMS URL")
  await url.fill("ws://unsaved")
  await page.route("**/_ui/preferences", (route) => route.fulfill({ status: 401 }))
  await page.getByRole("button", { name: "Save" }).click()
  await expect(page.getByText(/Your browser session has expired\. Open Plugyard from your Start menu/)).toBeVisible()
  await expect(page.getByRole("navigation")).toHaveCount(0)
  await expect(url).toHaveValue("ws://unsaved")

  await page.unroute("**/_ui/preferences")
  for (const path of ["preferences", "events"])
    await page.route("**/_ui/" + path, (route) => route.fulfill({ status: 500 }))
  await page.reload()
  await expect(page.getByRole("heading", { level: 1, name: "Preferences" })).toBeVisible()
  await page.unroute("**/_ui/preferences")
  await page.getByRole("button", { name: "Try again" }).click()
  await expect(url).toBeVisible()
})

test("every page follows the content security policy", async ({ page, plugyard }) => {
  const violations: string[] = []
  page.on("console", (message) => {
    if (/Content Security Policy/i.test(message.text())) violations.push(message.text())
  })
  await page.setViewportSize({ width: 360, height: 700 })
  await page.goto(await plugyard.start())
  await openPreferencesFromMenu(page)
  await page.getByRole("radio", { name: "Dark" }).check()
  await page.goto(new URL("/help", page.url()).href)
  await expect(page.getByRole("heading", { level: 1, name: "Help" })).toBeVisible()
  expect(violations).toEqual([])
})

async function openPreferencesFromMenu(page: Page) {
  await page.getByRole("button", { name: "Open navigation" }).click()
  await page.getByRole("dialog").getByRole("link", { name: "Preferences" }).click()
}
