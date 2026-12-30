import { expect, type Page } from "@playwright/test"
import { badTag } from "./csms"
import { test } from "./environment"

const tile = (page: Page, name: string) => page.getByRole("group", { name, exact: true })

test("overview agrees with plugyard stats and recovers after the server restarts a site", async ({ page, plugyard, bay }) => {
  test.setTimeout(90000)
  await expect(tile(page, "Chargers")).toContainText("2 running")
  await expect(tile(page, "Online")).toContainText("of 2 running", { timeout: 15000 })
  for (const id of ["V16", "V201"]) {
    await plugyard.cli("exec", id, "plug", "--evse", "1", "-n", "1")
    await plugyard.cli("exec", id, "tap", "GOODTAG", "--evse", "1", "-n", "1")
  }
  await expect(tile(page, "Charging")).toContainText("2 transactions")
  const stats = async () => (await plugyard.cli("stats", "--format", "json")).trim().split("\n").map((line) => JSON.parse(line))
    .reduce((sum, row) => ({ power: sum.power + row.powerW, sent: sum.sent + row.messagesSent }), { power: 0, sent: 0 })
  const shown = async () => ({
    power: Number((await tile(page, "Power").locator("strong").textContent())!.replace(/[^\d.]/g, "")),
    sent: Number((await tile(page, "OCPP messages").textContent())!.match(/([\d,]+) sent/)![1].replaceAll(",", "")),
  })
  await expect.poll(async () => (await shown()).power).toBeGreaterThan(0)
  await expect.poll(async () => Math.abs((await shown()).power - (await stats()).power / 1000)).toBeLessThan(0.2)
  // Counts still rise between the two readings.
  const before = (await stats()).sent
  await expect.poll(async () => (await shown()).sent, { timeout: 10000 }).toBeGreaterThanOrEqual(before)
  expect((await shown()).sent).toBeLessThanOrEqual((await stats()).sent)
  await expect(page.locator(".site-index").getByRole("button", { name: /^Bay/ })).toContainText(/2\/2 online · [\d.]+ kW/)
  await expect(tile(page, "Power").getByRole("img", { name: /^Power over the last 5 minutes/ })).toBeVisible()
  await expect(tile(page, "OCPP messages").getByRole("img")).toBeVisible()

  // A fault and a refused tag show up, and lead to the log of the charger.
  await plugyard.cli("exec", "V16", "fault", "ground-failure", "--evse", "2", "-n", "1")
  await plugyard.cli("exec", "V16", "tap", badTag, "--evse", "2", "-n", "2").catch(() => {})
  await expect(tile(page, "Faulted").locator("strong")).toHaveText("1")
  await expect(page.locator(".site-index").getByRole("button", { name: /^Bay/ })).toContainText("1 faulted")
  // The number leads to the charger, whatever the list was narrowed to before.
  await page.getByRole("navigation").getByRole("link", { name: "Chargers" }).click()
  await page.getByPlaceholder("ID, name, site or model").fill("V201")
  await page.getByRole("navigation").getByRole("link", { name: "Overview" }).click()
  await tile(page, "Faulted").click()
  await expect(page.getByRole("heading", { level: 1, name: "Chargers" })).toBeFocused()
  await expect(page.getByRole("combobox", { name: "State" })).toHaveValue("faulted")
  await expect(page.getByRole("link", { name: "V16 on Bay" })).toBeVisible()
  await expect(page.getByRole("link", { name: "V201 on Bay" })).toHaveCount(0)
  await page.getByRole("navigation").getByRole("link", { name: "Overview" }).click()
  await page.getByText(/^Recent failures \(\d+\)$/).click()
  await expect(page.locator(".failures li").filter({ hasText: "rejected by the CSMS" })).toHaveCount(1)
  await page.screenshot({ path: "test-results/overview.png", fullPage: true })

  // Counts that start over do not make the rate negative.
  await plugyard.cli("site", "stop", "-s", "Bay")
  await expect(tile(page, "Online").locator("strong")).toHaveText("0")
  await expect(tile(page, "Power").locator("strong")).toHaveText("0 kW")
  await plugyard.cli("site", "start", "-s", "Bay")
  await expect(tile(page, "Online").locator("strong")).toHaveText("2", { timeout: 15000 })
  await expect.poll(async () => (await shown()).sent, { timeout: 10000 }).toBeLessThan(before)
  await expect(tile(page, "OCPP messages").locator("strong")).toHaveText(/^[\d.]+\/s$/)
  await page.setViewportSize({ width: 360, height: 720 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)
  await page.setViewportSize({ width: 1280, height: 720 })
  await page.getByRole("link", { name: "V16 · Bay" }).first().click()
  await expect(page.getByRole("combobox", { name: "Charger" })).toHaveValue(JSON.stringify(["Bay", "V16"]))
})
