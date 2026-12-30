import { writeFile } from "node:fs/promises"
import { join } from "node:path"
import { expect, type Page } from "@playwright/test"
import { test } from "./environment"

const open = async (page: Page) => {
  await page.getByRole("navigation").getByRole("link", { name: "Chargers" }).click()
  await expect(page.getByRole("heading", { level: 1, name: "Chargers" })).toBeFocused()
}
const row = (page: Page, id: string, site: string) =>
  page.getByRole("row").filter({ has: page.getByRole("link", { name: `${id} on ${site}`, exact: true }) })
const link = (page: Page, id: string, site: string) => page.getByRole("link", { name: `${id} on ${site}`, exact: true })
const panel = (page: Page, id: string, site: string) => page.getByRole("region", { name: `${id} on ${site}`, exact: true })
const fact = (page: Page, id: string, site: string, label: string) =>
  panel(page, id, site).locator("dl > div").filter({ has: page.getByText(label, { exact: true }) }).locator("dd")
const listed = (page: Page) => page.getByRole("link", { name: / on (North|South)$/ })
const dialog = (page: Page) => page.getByRole("dialog")

test("inspecting a charger keeps the search, selection and list", async ({ page, plugyard }) => {
  await open(page)
  await expect(listed(page)).toHaveCount(4)
  await page.getByRole("searchbox", { name: "Search chargers" }).fill("cp-1")
  await expect(listed(page)).toHaveCount(2)
  await expect(page.getByText("2 of 4 chargers")).toBeVisible()
  await page.getByRole("checkbox", { name: "Select CP-1 on North" }).check()

  // The same ID on two sites stays apart.
  await link(page, "CP-1", "South").click()
  await expect(fact(page, "CP-1", "South", "Site")).toHaveText("South")
  await expect(panel(page, "CP-1", "South").getByText("ws://localhost:9001", { exact: true })).toBeVisible()
  await link(page, "CP-1", "North").click()
  await expect(fact(page, "CP-1", "North", "Site")).toHaveText("North")
  await expect(panel(page, "CP-1", "South")).toHaveCount(0)

  // The list scrolls, not the page, whatever notices are above it.
  await page.setViewportSize({ width: 1280, height: 900 })
  expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBe(900)

  // The panel resizes with the keyboard and by dragging, within limits.
  const handle = page.getByRole("separator", { name: "Resize details" })
  await handle.focus()
  // A narrower window limits the width, and leaves no dead steps.
  await page.setViewportSize({ width: 1024, height: 720 })
  await page.keyboard.press("End")
  await expect(handle).toHaveAttribute("aria-valuenow", "460")
  await page.keyboard.press("ArrowRight")
  await expect(handle).toHaveAttribute("aria-valuenow", "436")
  await page.setViewportSize({ width: 1280, height: 720 })
  await page.keyboard.press("ArrowRight")
  await page.keyboard.press("ArrowRight")
  await page.keyboard.press("ArrowLeft")
  await expect(handle).toHaveAttribute("aria-valuenow", "412")
  await page.keyboard.press("ArrowLeft")
  await expect(handle).toHaveAttribute("aria-valuenow", "436")
  await page.keyboard.press("ArrowRight")
  await expect(handle).toHaveAttribute("aria-valuenow", "412")
  await page.keyboard.press("Home")
  await expect(handle).toHaveAttribute("aria-valuenow", "300")
  const box = (await handle.boundingBox())!
  await page.mouse.move(box.x + 4, box.y + 200)
  await page.mouse.down()
  await page.mouse.move(box.x - 96, box.y + 200)
  await page.mouse.up()
  await expect(handle).toHaveAttribute("aria-valuenow", "400")
  expect((await panel(page, "CP-1", "North").boundingBox())!.width).toBe(400)

  await page.getByRole("link", { name: "Open full page" }).click()
  await expect(page).toHaveURL(/\/chargers\/North\/CP-1$/)
  await expect(page.getByRole("heading", { level: 1, name: "CP-1" })).toBeFocused()
  await expect(page).toHaveTitle("CP-1 · North · Plugyard")
  await page.reload()
  await expect(page.getByText("ws://localhost:9001", { exact: true })).toBeVisible()
  await page.goBack()

  // A reload starts afresh. Without one, everything is as it was left.
  await page.getByRole("searchbox").fill("cp-1")
  await page.getByRole("checkbox", { name: "Select CP-1 on North" }).check()
  await link(page, "CP-1", "North").click()
  await page.getByRole("link", { name: "Open full page" }).click()
  await page.getByRole("link", { name: "All chargers" }).click()
  await expect(page.getByRole("searchbox")).toHaveValue("cp-1")
  await expect(page.getByRole("checkbox", { name: "Select CP-1 on North" })).toBeChecked()
  await expect(panel(page, "CP-1", "North")).toBeVisible()
  await page.getByRole("button", { name: "Close details" }).click()
  await expect(link(page, "CP-1", "North")).toBeFocused()
  await expect(page.getByRole("separator")).toHaveCount(0)
  // Looking around starts nothing.
  expect(new Set(Object.values(await plugyard.ps()))).toEqual(new Set(["stopped"]))
})

test("filters, order and actions work across sites", async ({ page, plugyard }) => {
  test.setTimeout(90000)
  await plugyard.cli("site", "start", "-s", "North")
  await open(page)
  await expect(row(page, "CP-1", "North")).toContainText("Offline")
  await expect(row(page, "CP-1", "South")).toContainText("Stopped")

  await page.getByRole("combobox", { name: "State" }).selectOption("Stopped")
  await expect(listed(page)).toHaveCount(2)
  await page.getByRole("combobox", { name: "State" }).selectOption("All states")
  await page.getByRole("combobox", { name: "Site" }).selectOption("North")
  await expect(listed(page)).toHaveCount(2)
  await page.getByRole("combobox", { name: "Version" }).or(page.getByRole("combobox", { name: "Protocol" })).selectOption("OCPP 2.0.1")
  await expect(page.getByText("No charger matches.")).toBeVisible()
  await page.getByRole("button", { name: "Clear filters" }).click()
  await page.getByRole("button", { name: "Charger", exact: true }).click()
  await page.getByRole("button", { name: "Charger", exact: true }).click()
  await expect(page.getByRole("columnheader", { name: "Charger" })).toHaveAttribute("aria-sort", "descending")
  await expect(listed(page).first()).toHaveAccessibleName("CP-2 on North")

  await page.getByRole("checkbox", { name: "Select CP-1 on North" }).check()
  await page.getByRole("checkbox", { name: "Select CP-1 on South" }).check()
  await page.getByRole("searchbox").fill("south")
  await expect(page.getByText("2 selected, 1 hidden")).toBeVisible()
  const actions = page.getByRole("group", { name: "Selected chargers" })
  await actions.getByRole("button", { name: "Remove" }).click()
  await expect(dialog(page).getByText("On 2 sites")).toBeVisible()
  for (const site of ["North", "South"]) {
    await expect(dialog(page).getByRole("group", { name: site }).getByRole("listitem")).toHaveText([/CP-1/])
  }
  await dialog(page).getByRole("button", { name: "Remove" }).click()
  await expect(page.getByText("Removed 2 chargers from 2 sites.")).toBeVisible({ timeout: 20000 })
  expect(await plugyard.ps()).toEqual({ "North/CP-2": "offline", "South/CP-2": "stopped" })
})

test("details follow a charge, and say when the charger is unreadable or gone", async ({ page, plugyard }) => {
  test.setTimeout(90000)
  await plugyard.cli("site", "start", "-s", "North")
  await open(page)
  await link(page, "CP-1", "North").click()
  const details = panel(page, "CP-1", "North")
  await expect(details.getByText("Idle").first()).toBeVisible()
  await plugyard.cli("exec", "-s", "North", "CP-1", "plug", "-n", "1")
  const tap = plugyard.cli("exec", "-s", "North", "CP-1", "tap", "04A1B2C3", "-n", "1").catch(() => {})
  await expect(details.getByText("Charging", { exact: true }).first()).toBeVisible({ timeout: 10000 })
  // No state changes any more, but the meter goes on.
  const meter = fact(page, "CP-1", "North", "Energy meter").first()
  await expect(meter).not.toHaveText("0 kWh", { timeout: 10000 })
  const before = await meter.textContent()
  await expect(meter).not.toHaveText(before!, { timeout: 10000 })
  await expect(details.getByText(/ of \d+% target/)).toBeVisible()
  // The CSMS, which this charger cannot reach, would assign the ID.
  await expect(fact(page, "CP-1", "North", "Transaction").first()).toHaveText(/^No ID yet · since /)

  await page.route("**/_ui/charger?*", (route) => route.abort())
  await expect(details.getByText(/^Stale/)).toBeVisible({ timeout: 6000 })
  await expect(meter).toContainText("kWh")
  await expect(details.getByRole("button", { name: "Stop" })).toHaveCount(0)
  // The page of the charger still has the last readings.
  await page.getByRole("link", { name: "Open full page" }).click()
  await expect(page.getByRole("heading", { level: 1, name: "CP-1" })).toBeVisible()
  await expect(page.getByText(/^Stale/)).toBeVisible({ timeout: 6000 })
  await expect(page.getByText("Energy meter").first()).toBeVisible()
  await page.goBack()
  await page.unroute("**/_ui/charger?*")
  await expect(details.getByText(/^Stale/)).toHaveCount(0, { timeout: 6000 })

  // An action here leaves the selection in the list alone.
  await page.getByRole("checkbox", { name: "Select CP-2 on South" }).check()
  await details.getByRole("button", { name: "Stop", exact: true }).click()
  await dialog(page).getByRole("button", { name: "Stop" }).click()
  await expect(details.getByText("Live readings appear when the charger is running.")).toBeVisible({ timeout: 20000 })
  await expect(page.getByRole("checkbox", { name: "Select CP-2 on South" })).toBeChecked()
  await tap
  await details.getByRole("button", { name: "Remove" }).click()
  await dialog(page).getByRole("button", { name: "Remove" }).click()
  await expect(details.getByText("CP-1 is no longer on North.")).toBeVisible({ timeout: 10000 })
})

test("cards are remembered, and a phone opens the full page", async ({ page, plugyard }) => {
  expect(Object.keys(await plugyard.ps())).toHaveLength(4)
  await open(page)
  await page.getByRole("button", { name: "Show as cards" }).click()
  await expect(page.getByRole("listitem").filter({ hasText: "CP-2" })).toHaveCount(2)
  await page.reload()
  await expect(page.getByRole("button", { name: "Show as cards" })).toHaveAttribute("aria-pressed", "true")
  await page.getByRole("combobox", { name: "Sort by" }).selectOption("Charger, descending")
  await expect(listed(page).first()).toHaveAccessibleName("CP-2 on North")

  await page.setViewportSize({ width: 360, height: 720 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)
  await page.getByRole("button", { name: "Show as table" }).click()
  await expect(link(page, "CP-2", "South")).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)
  await link(page, "CP-1", "South").click()
  await expect(page.getByRole("heading", { level: 1, name: "CP-1" })).toBeVisible()
  await expect(page).toHaveURL(/\/chargers\/South\/CP-1$/)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)
})

test("a list of 1,000 chargers stays light and keeps its place", async ({ page, plugyard }) => {
  test.setTimeout(90000)
  const file = join(plugyard.dir, "Large.yaml")
  await writeFile(file, ["name: Large", "csms: {url: ws://localhost:9001}", "chargers:",
    ...Array.from({ length: 1000 }, (_, i) => `  large-${i + 1}: { model: ./Chargerfile, id: L-${i + 1} }`)].join("\n"))
  await plugyard.cli("site", "up", "-f", file, "--no-start")
  // The sidebar stays in place beside a long Overview.
  await page.getByRole("button", { name: /^Large/ }).click()
  await expect(page.getByRole("link", { name: "L-1000", exact: true })).toBeAttached({ timeout: 15000 })
  await expect(page.getByRole("link", { name: /^L-/ }).nth(1)).toHaveText("L-2")
  const sidebar = page.getByRole("complementary")
  await expect(sidebar.locator("code")).toBeInViewport()
  await page.getByRole("link", { name: "L-1000", exact: true }).scrollIntoViewIfNeeded()
  await expect(sidebar.locator("code")).toBeInViewport()
  await expect(sidebar.getByRole("link", { name: "Chargers" })).toBeInViewport()
  await open(page)
  await expect(page.getByText("1004 chargers")).toBeVisible({ timeout: 15000 })
  for (const view of ["table", "cards"]) {
    await page.getByRole("button", { name: "Show as " + view }).click()
    await page.getByRole("combobox", { name: "Site" }).selectOption("Large")
    const list = page.getByRole(view === "table" ? "table" : "list", { name: "Chargers" })
    // IDs are in natural order, and only the visible part is in the page.
    await expect(page.getByRole("link", { name: / on Large$/ }).nth(1)).toHaveAccessibleName("L-2 on Large")
    await list.evaluate((element) => element.scrollTo(0, element.scrollHeight / 2))
    await expect(link(page, "L-2", "Large")).toHaveCount(0)
    expect(await page.getByRole("link", { name: / on Large$/ }).count()).toBeLessThan(120)
    await page.waitForTimeout(300)
    const offset = await list.evaluate((element) => element.scrollTop)
    const target = await list.evaluate((element) => {
      const box = element.getBoundingClientRect()
      return [...element.querySelectorAll("a")].find((a) => a.getBoundingClientRect().top > box.top + 150)!.textContent!
    })
    // The charger stays where it was clicked, although the rows change height.
    const place = async () => (await link(page, target, "Large").boundingBox())?.y ?? -1
    const y = await place()
    await link(page, target, "Large").click()
    await expect(panel(page, target, "Large")).toBeFocused()
    await page.waitForTimeout(500)
    const moved = (await place()) - y
    await page.getByRole("button", { name: "Close details" }).click()
    await page.waitForTimeout(500)
    expect(Math.abs((await place()) - y)).toBeLessThan(15)
    expect(Math.abs((await list.evaluate((element) => element.scrollTop)) - offset)).toBeLessThan(15)
    expect(Math.abs(moved)).toBeLessThan(120)
    await link(page, target, "Large").click()
    await page.getByRole("link", { name: "Open full page" }).click()
    await page.goBack()
    await expect(link(page, target, "Large")).toBeInViewport()
    expect(offset).toBeGreaterThan(1000)
    await page.getByRole("button", { name: "Close details" }).click()
    // Another search starts at its top, also after one without results.
    await page.getByRole("searchbox").fill("nothing")
    await expect(page.getByText("No charger matches.")).toBeVisible()
    await page.getByRole("searchbox").fill("L-")
    await expect(link(page, "L-1", "Large")).toBeInViewport()
    await page.getByRole("searchbox").fill("")
  }
  await page.getByRole("checkbox", { name: "Select all matching chargers" }).check()
  await expect(page.getByText("1000 selected")).toBeVisible()
})
