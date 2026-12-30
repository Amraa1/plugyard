import { expect, type Page } from "@playwright/test"
import { test } from "./environment"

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

test("a site takes its place when its name becomes known", async ({ page, plugyard }) => {
  const sites = page.locator(".site-index button")
  await expect(sites).toHaveText([/^North/, /^South/])
  // A site has no name while its database cannot be read, and comes last.
  const event = (name: string, data: unknown) => "event: " + name + "\ndata: " + JSON.stringify(data) + "\n\n"
  const site = (name: string) => ({ ref: "s-" + name, name, status: "stopped", chargers: [] })
  await page.route("**/_ui/inventory", (route) => route.abort())
  await page.route("**/_ui/events", (route) => route.fulfill({
    contentType: "text/event-stream",
    body: event("snapshot", { revision: 1, sites: [site("South"), { ...site("North"), name: "", status: "unknown" }] })
      + event("inventory", { revision: 2, upserted: [site("North")] }),
  }))
  await page.reload()
  await expect(sites).toHaveText([/^North/, /^South/])
  await expect(page.getByRole("region", { name: "North" })).toBeVisible()
})

test("a late first reading does not hide a newer change", async ({ page, plugyard }) => {
  // The page asks for a reading and follows the changes at the same time, and
  // the answers can arrive in any order.
  let release = () => {}
  const held = new Promise<void>((resolve) => (release = resolve))
  let first = true
  await page.route("**/_ui/inventory", async (route) => {
    if (!first) return route.continue()
    first = false
    const response = await route.fetch()
    await held
    await route.fulfill({ response })
  })
  await page.getByRole("link", { name: "Overview" }).click()
  await page.getByRole("button", { name: "Refresh", exact: true }).click()
  await expect.poll(() => first).toBe(false)
  await plugyard.cli("site", "start", "-s", "South")
  await expect(page.getByRole("button", { name: /South Running/ })).toBeVisible({ timeout: 20000 })
  const answered = page.waitForResponse("**/_ui/inventory")
  release()
  await answered
  await expect(page.getByRole("button", { name: "Refresh", exact: true })).toBeEnabled()
  await expect(page.getByRole("button", { name: /South Running/ })).toBeVisible()
})
