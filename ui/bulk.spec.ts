import { expect, type Page } from "@playwright/test"
import { badTag } from "./csms"
import { test } from "./environment"

const dialog = (page: Page) => page.getByRole("dialog", { name: /^Simulate on / })
const field = (page: Page, name: string) => dialog(page).getByRole("combobox", { name, exact: true })
const report = (page: Page) => page.locator(".browse").getByRole("status").or(page.locator(".browse").getByRole("alert"))

async function simulate(page: Page, action: string, prepare?: () => Promise<unknown>) {
  await page.getByRole("button", { name: "Simulate…" }).click()
  await field(page, "Action").selectOption(action)
  await prepare?.()
  await dialog(page).getByRole("button", { name: /^Run on / }).click()
  await expect(dialog(page)).toHaveCount(0)
}

test("an action on several chargers reports each target, including one that is unavailable", async ({ page, plugyard, bay }) => {
  test.setTimeout(90000)
  // North/CP-1 is offline but running, and CP-2 is stopped.
  await plugyard.cli("start", "CP-1", "-s", "North")
  await page.getByRole("navigation").getByRole("link", { name: "Chargers" }).click()
  await expect(page.getByRole("row", { name: /V201/ })).toContainText("Online")
  // Nothing announces the start of an offline charger, so the page learns of it
  // from the inventory reading every 5 seconds.
  await expect(page.getByRole("row", { name: /CP-1.*North/ })).not.toContainText("Stopped", { timeout: 15000 })
  await page.getByRole("combobox", { name: "Model" }).selectOption("Duo")
  await expect(page.getByRole("status").filter({ hasText: "2 of 6 chargers" })).toBeVisible()
  await page.getByRole("checkbox", { name: "Select all matching chargers" }).check()
  await page.getByRole("combobox", { name: "Model" }).selectOption("All models")
  for (const id of ["CP-1", "CP-2"]) await page.getByRole("checkbox", { name: `Select ${id} on North` }).check()

  // The preview knows which cannot take part.
  await page.getByRole("button", { name: "Simulate…" }).click()
  await field(page, "Where").selectOption("EVSE 2, connector 2")
  await expect(dialog(page).getByRole("group", { name: "North" }).getByRole("listitem")).toHaveText([/CP-1.*No such connector/, /CP-2.*Stopped/])
  await expect(dialog(page)).toContainText("2 of 4 chargers can take this now.")
  await page.screenshot({ path: "test-results/bulk.png" })
  await field(page, "Where").selectOption("EVSE 1, connector 1")
  await expect(dialog(page)).toContainText("3 of 4 chargers can take this now.")
  await page.keyboard.press("Escape")
  await expect(page.getByRole("button", { name: "Simulate…" })).toBeFocused()

  await simulate(page, "Plug in EV")
  await expect(page.getByText("Plug in EV: done on 3 of 4 chargers.")).toBeVisible()
  await expect(report(page).filter({ hasText: "North · CP-2 did not change" })).toContainText("is stopped")
  await expect(page.getByText("4 selected")).toBeVisible()

  // Only the chargers that worked go on.
  await page.getByRole("checkbox", { name: "Select CP-1 on North" }).uncheck()
  await page.getByRole("checkbox", { name: "Select CP-2 on North" }).uncheck()
  await simulate(page, "Present tag", () => dialog(page).getByRole("textbox", { name: "Tag" }).fill(badTag))
  await expect(page.getByText("Present tag: done on 0 of 2 chargers.")).toBeVisible()
  await expect(report(page).getByRole("listitem")).toHaveText([/V16: the CSMS refused the tag/, /V201: the CSMS refused the tag/])
  await simulate(page, "Present tag", () => dialog(page).getByRole("textbox", { name: "Tag" }).fill("GOODTAG"))
  await expect(page.getByText("Present tag: done on 2 chargers.")).toBeVisible()
  await expect.poll(() => bay.of("V16", "StartTransaction").length).toBe(1)
  await expect.poll(() => bay.of("V201", "TransactionEvent").filter((m) => m.body.eventType === "Started").length).toBe(1)

  // Interruptions, each seen by the CSMS.
  await page.getByRole("button", { name: "Simulate…" }).click()
  await field(page, "Action").selectOption("Report fault")
  await expect(field(page, "Where")).toHaveValue("")
  await expect(dialog(page)).toContainText("Chargers with an active transaction here: 2.")
  await field(page, "Where").selectOption("EVSE 2, connector 1")
  await expect(dialog(page)).not.toContainText("Chargers with an active transaction")
  await dialog(page).getByRole("button", { name: "Run on 2 chargers" }).click()
  await expect(page.getByText("Report fault: done on 2 chargers.")).toBeVisible()
  await expect(page.getByRole("row", { name: /V16/ })).toContainText("Faulted")
  await simulate(page, "Clear fault", () => field(page, "Where").selectOption("EVSE 2, connector 1"))
  await expect(page.getByText("Clear fault: done on 2 chargers.")).toBeVisible()
  await simulate(page, "Go offline")
  await expect.poll(plugyard.ps).toMatchObject({ "Bay/V16": "offline", "Bay/V201": "offline" })
  await simulate(page, "Go online")
  await expect.poll(plugyard.ps).toMatchObject({ "Bay/V16": "online", "Bay/V201": "online" })

  // A power cut goes through the same confirmation as on one charger.
  await page.getByRole("group", { name: "Selected chargers" }).getByRole("button", { name: "Cut power" }).click()
  const cut = page.getByRole("dialog", { name: "Cut the power of 2 chargers?" })
  await expect(cut).toContainText("2 active transactions will end.")
  await cut.getByRole("button", { name: "Cut power" }).click()
  await expect(page.getByText("Cut the power of 2 chargers on Bay.")).toBeVisible()
  await expect.poll(plugyard.ps).toMatchObject({ "Bay/V16": "stopped", "Bay/V201": "stopped", "North/CP-1": "offline" })
})
