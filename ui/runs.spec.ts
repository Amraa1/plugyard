import { expect, type Page } from "@playwright/test"
import { mkdir, writeFile } from "node:fs/promises"
import { join } from "node:path"
import { test, type Environment } from "./environment"

const main = (page: Page) => page.locator("main")
const button = (page: Page, name: string) => main(page).getByRole("button", { name, exact: true })
const steps = (page: Page) => main(page).getByRole("list", { name: "Step results" })

// North and South both have CP-1 and CP-2.
async function openScenario(page: Page, plugyard: Environment, ...lines: string[]) {
  await Promise.all(["North", "South"].map((site) => plugyard.cli("site", "start", "-s", site)))
  const folder = join(plugyard.dir, "home", "Plugyard", "scenarios")
  await mkdir(folder, { recursive: true })
  await writeFile(join(folder, "night.yaml"), ["name: Night", "steps:", ...lines.map((line) => `  - { ${line} }`), ""].join("\n"))
  await openEditor(page)
  await page.getByLabel("Site", { exact: true }).selectOption("North")
}
async function openEditor(page: Page) {
  await page.getByRole("link", { name: "Scenarios", exact: true }).click()
  await button(page, "Edit Night").click()
}
// faults says which chargers have a fault, by site and ID.
async function faults(plugyard: Environment) {
  const chargers = (await plugyard.cli("ps", "--format", "json")).trim().split("\n").map((line) => JSON.parse(line))
  return Object.fromEntries(chargers.map((c) => [c.site + "/" + c.chargePointId, !!c.fault]))
}
async function listed(plugyard: Environment) {
  return (await plugyard.cli("scenario", "ps", "-a", "--format", "json")).trim().split("\n").filter(Boolean).map((line) => JSON.parse(line))
}

test("a run outlives the Web UI and is cancelled from the terminal", async ({ page, plugyard }) => {
  await openScenario(page, plugyard,
    'at: 0s, charger: "CP-*", do: fault, kind: ground-failure', "at: 1s, charger: NOPE, do: unplug", "at: 1h, charger: CP-1, do: clear")
  await button(page, "Run on North").click()
  await expect(page.getByRole("heading", { level: 1, name: "Night on North" })).toBeVisible()
  await expect(steps(page).getByRole("listitem").filter({ hasText: "Step 1 at 0s" })).toContainText(/CP-1.*CP-2/s)
  await expect(main(page)).toContainText("2 of 3 steps done. 1 action failed.")
  await expect(main(page)).toContainText("1h of scenario time takes 1h at speed 1.")

  await plugyard.restartUI(async () => {
    expect(await listed(plugyard)).toMatchObject([{ site: "North", scenario: "Night", status: "running", done: 2 }])
  })
  await page.getByRole("link", { name: "Scenarios", exact: true }).click()
  await expect(main(page).getByRole("listitem", { name: "Night on North" })).toContainText("Running · 2 of 3 steps done.")
  await page.screenshot({ path: "test-results/runs.png", fullPage: true })
  await main(page).getByRole("button", { name: /^Open run/ }).click()
  await expect(steps(page)).toContainText("Step 2 at 1s")
  await page.screenshot({ path: "test-results/run.png", fullPage: true })

  const [{ id }] = await listed(plugyard)
  await plugyard.cli("scenario", "cancel", id)
  await expect(main(page)).toContainText("Cancelled. The site keeps running.")
  await expect(button(page, "Cancel run")).toHaveCount(0)
  await page.setViewportSize({ width: 360, height: 720 })
  await page.screenshot({ path: "test-results/run-360.png", fullPage: true })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)
  expect(await faults(plugyard)).toEqual({ "North/CP-1": true, "North/CP-2": true, "South/CP-1": false, "South/CP-2": false })
})

test("cancelling in the browser ends the run that a terminal follows", async ({ page, plugyard }) => {
  await openScenario(page, plugyard, "at: 0s, charger: CP-1, do: fault, kind: ground-failure", "at: 6s, charger: CP-1, do: clear", "at: 6s, charger: CP-2, do: fault, kind: ground-failure")
  const started = Date.now()
  await button(page, "Run on North").click()
  await expect(main(page)).toContainText("1 of 3 steps done.")
  const [{ id }] = await listed(plugyard)
  // Following a cancelled run is a failure for a script.
  const attached = plugyard.cli("scenario", "attach", id).then(() => "", (error: Error) => error.message)
  await button(page, "Cancel run").click()
  await expect(main(page)).toContainText("Cancelled. The site keeps running.")
  expect(Date.now() - started).toBeLessThan(6000)
  expect(await attached).toContain("Scenario Night was cancelled after 1 step")
  await new Promise((resolve) => setTimeout(resolve, started + 7000 - Date.now()))
  expect(await faults(plugyard)).toMatchObject({ "North/CP-1": true, "North/CP-2": false })
  expect(await listed(plugyard)).toMatchObject([{ status: "cancelled", done: 1 }])
})

test("a part of a scenario runs at its own speed and stops at the first failure", async ({ page, plugyard }) => {
  await openScenario(page, plugyard, "at: 1m, charger: CP-1, do: fault, kind: ground-failure", "at: 1h, charger: CP-2, do: fault, kind: ground-failure",
    "at: 1h1m, charger: NOPE, do: unplug", "at: 1h2m, charger: CP-2, do: clear")
  await page.getByLabel("Speed").fill("60")
  await page.getByLabel("From step").fill("2")
  await page.getByLabel("Stop at the first step that fails").click()
  await main(page).getByText("Same from a terminal").click()
  await expect(main(page)).toContainText(/scenario run .*night\.yaml['"]? -s North --speed 60 --from 2 --fail-fast -d/)
  await button(page, "Run on North").click()
  await expect(main(page)).toContainText("Stopped at the first failure")
  await expect(steps(page).getByRole("listitem").filter({ hasText: /^Step/ })).toHaveCount(2)
  expect(await listed(plugyard)).toMatchObject([{ status: "stopped", done: 2, steps: 3, speed: 60, failFast: true }])
  expect(await faults(plugyard)).toMatchObject({ "North/CP-1": false, "North/CP-2": true, "South/CP-2": false })

  // The choices are still there for another try.
  await button(page, "Close").click()
  await expect(page.getByLabel("From step")).toHaveValue("2")
  await expect(page.getByLabel("Speed")).toHaveValue("60")
  await page.screenshot({ path: "test-results/plan-run.png", fullPage: true })
})

test("a run waits for the plan of the site that was chosen last", async ({ page, plugyard }) => {
  await openScenario(page, plugyard, "at: 0s, charger: CP-1, do: fault, kind: ground-failure")
  const run = (site: string) => button(page, "Run on " + site)
  await expect(run("North")).toHaveAttribute("aria-disabled", "false")
  let answer = () => {}
  const held = new Promise<void>((resolve) => (answer = resolve))
  await page.route("**/_ui/scenarios/preview", async (route) => {
    await held
    await route.continue()
  })
  await page.getByLabel("Site", { exact: true }).selectOption("South")
  await expect(run("South")).toHaveAttribute("aria-disabled", "true")
  await expect(main(page).getByRole("columnheader", { name: /South/ })).toHaveCount(0)
  answer()
  await expect(run("South")).toHaveAttribute("aria-disabled", "false")
  await expect(main(page).getByRole("columnheader", { name: /South/ })).toHaveCount(1)
})

// A browser allows a server few connections, which hidden tabs would use up.
test("a hidden tab does not follow a run", async ({ page, plugyard }) => {
  await openScenario(page, plugyard, "at: 0s, charger: CP-1, do: fault, kind: ground-failure", "at: 1h, charger: CP-1, do: clear")
  const hide = (hidden: boolean) => page.evaluate((hidden) => {
    Object.defineProperty(document, "hidden", { value: hidden, configurable: true })
    document.dispatchEvent(new Event("visibilitychange"))
  }, hidden)
  const follows = (request: { url: () => string }) => /_ui\/runs\/North\/[^/]+$/.test(request.url())
  await button(page, "Run on North").click()
  await expect(main(page)).toContainText("1 of 2 steps done.")
  const closed = page.waitForEvent("requestfailed", { predicate: follows, timeout: 5000 })
  await hide(true)
  await closed
  await expect(main(page).getByRole("alert")).toHaveCount(0)
  const [{ id }] = await listed(plugyard)
  await plugyard.cli("scenario", "cancel", id)
  await expect(main(page)).toContainText("1 of 2 steps done.")
  await hide(false)
  await expect(main(page)).toContainText("Cancelled. The site keeps running.")
})
