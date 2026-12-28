import { expect, type Page } from "@playwright/test"
import { badTag } from "./csms"
import { test } from "./environment"

const open = async (page: Page, id: string) => {
  await page.getByRole("navigation").getByRole("link", { name: "Chargers" }).click()
  await page.getByRole("link", { name: id + " on Bay", exact: true }).click()
  await expect(page.getByRole("region", { name: id + " on Bay" }).getByText("Online")).toBeVisible()
}
const connector = (page: Page, evse: number, number = 1) =>
  page.locator(".connector").filter({ has: page.getByRole("group", { name: `Simulate EVSE ${evse}, connector ${number}` }) })
const press = (page: Page, evse: number, name: string, number = 1) =>
  connector(page, evse, number).getByRole("button", { name, exact: true }).click()
const fact = (page: Page, evse: number, label: string) =>
  connector(page, evse).locator("dl > div").filter({ has: page.getByText(label, { exact: true }) }).locator("dd")

for (const id of ["V16", "V201"]) {
  test(`${id}: a whole charge in the browser, seen by the CSMS and the CLI`, async ({ page, plugyard, bay }) => {
    test.setTimeout(90000)
    await open(page, id)
    const legacy = id === "V16"
    await expect(connector(page, 2).getByRole("button", { name: "Stop charging" })).toBeDisabled()
    await press(page, 2, "Plug in EV")
    await expect(fact(page, 2, "State")).toHaveText("Plugged")
    // One EVSE serves one EV at a time, and the other EVSE stays free.
    await expect(connector(page, 2, 2).getByRole("button", { name: "Plug in EV" })).toBeDisabled()
    await expect(connector(page, 2, 2)).toContainText("Another connector of this EVSE has an EV.")
    await expect(fact(page, 1, "State")).toHaveText("Idle")

    const tag = connector(page, 2).getByRole("textbox", { name: "Tag" })
    await press(page, 2, "Present tag")
    await expect(connector(page, 2).getByRole("alert")).toHaveText("Enter a tag to present.")
    await expect(tag).toBeFocused()
    await tag.fill(badTag)
    await tag.press("Enter")
    await expect(connector(page, 2).getByRole("alert")).toContainText("The CSMS refused the tag")
    await expect(fact(page, 2, "State")).toHaveText("Plugged")

    await tag.fill("GOODTAG")
    await press(page, 2, "Present tag")
    await expect(fact(page, 2, "State")).toHaveText("Charging")
    await expect(connector(page, 2).getByRole("status")).toContainText("Done")
    await expect(fact(page, 2, "Energy meter")).not.toHaveText("0 kWh", { timeout: 10000 })
    await expect(fact(page, 2, "Transaction")).toHaveText(/^\S+ · since /)
    const shown = (await fact(page, 2, "Transaction").textContent())!.split(" ")[0]
    expect(await plugyard.cli("ps", "-s", "Bay")).toContain("charging")
    expect(await plugyard.cli("logs", id, "-s", "Bay")).toContain("GOODTAG")

    const samples = () => legacy ? bay.of(id, "MeterValues").map((m) => m.body)
      : bay.of(id, "TransactionEvent").map((m) => m.body).filter((e) => e.eventType === "Updated" && e.meterValue)
    await expect.poll(() => samples().length, { timeout: 15000 }).toBeGreaterThan(0)

    // Only OCPP 1.6 chargers let go of the cable during a transaction.
    const unlock = connector(page, 2).getByRole("button", { name: "Unlock cable" })
    if (legacy) await expect(unlock).toBeEnabled()
    else await expect(unlock).toBeDisabled()
    await press(page, 2, "Stop charging")
    await expect(fact(page, 2, "Transaction")).toHaveText("—")
    await press(page, 2, "Unplug EV")
    await expect(fact(page, 2, "State")).toHaveText("Idle")

    if (legacy) {
      const [start] = bay.of(id, "StartTransaction")
      await expect.poll(() => bay.of(id, "StopTransaction").length).toBe(1)
      const [stop] = bay.of(id, "StopTransaction")
      expect(start.body.connectorId).toBe(2)
      expect([String(start.answer.transactionId), String(stop.body.transactionId)]).toEqual([shown, shown])
      expect(samples()[0].transactionId).toBe(start.answer.transactionId)
    } else {
      const events = () => bay.of(id, "TransactionEvent").map((m) => m.body).filter((e) => e.transactionInfo.transactionId === shown)
      await expect.poll(() => events().at(-1)?.eventType).toBe("Ended")
      expect(events()[0].eventType).toBe("Started")
      expect(samples()[0].transactionInfo.transactionId).toBe(shown)
      expect(events().every((e, i) => e.seqNo === i)).toBe(true)
    }
    // The other EVSE and the other charger took no part.
    expect(bay.messages.filter((m) => m.id !== id && /Transaction|Authorize/.test(m.action))).toEqual([])
  })
}

test("an action that cannot be confirmed says so, and offline differs from refused", async ({ page, plugyard, bay }) => {
  await open(page, "V201")
  await page.route("**/_ui/chargers/action", (route) => route.abort(), { times: 1 })
  await press(page, 1, "Plug in EV")
  await expect(connector(page, 1).getByRole("alert")).toContainText("Could not confirm the result.")
  await plugyard.cli("exec", "-s", "Bay", "V201", "offline")
  await press(page, 1, "Plug in EV")
  await connector(page, 1).getByRole("textbox", { name: "Tag" }).fill("GOODTAG")
  await press(page, 1, "Present tag")
  await expect(connector(page, 1).getByRole("alert")).toContainText("Not done: the CSMS is offline.")
  expect(bay.of("V201", "Authorize")).toEqual([])
})

test("the controls fit a phone", async ({ page, plugyard, bay }) => {
  expect(bay.messages.length).toBeGreaterThan(0)
  expect(await plugyard.ps()).toMatchObject({ "Bay/V16": "online" })
  await page.setViewportSize({ width: 360, height: 720 })
  await page.getByRole("button", { name: /navigation/i }).first().click()
  await page.getByRole("navigation").getByRole("link", { name: "Chargers" }).click()
  await page.getByRole("link", { name: "V16 on Bay", exact: true }).click()
  await press(page, 1, "Plug in EV")
  await expect(fact(page, 1, "State")).toHaveText("Plugged")
  await expect(connector(page, 1).getByRole("status")).toContainText("Done")
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)
  await page.screenshot({ path: "test-results/drive-phone.png", fullPage: true })
})
