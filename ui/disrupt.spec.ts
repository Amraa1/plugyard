import { expect } from "@playwright/test"
import { connector, fact, open, press } from "./drive"
import { test } from "./environment"

for (const id of ["V16", "V201"]) {
  test(`${id}: faults and interruptions, with the CSMS and the CLI as witnesses`, async ({ page, plugyard, bay }) => {
    test.setTimeout(90000)
    const legacy = id === "V16"
    await open(page, id)
    const details = page.getByRole("region", { name: id + " on Bay" })
    const whole = details.locator("details.drive")
    const state = details.locator("dl").first()
    const charge = async () => {
      await press(page, 1, "Plug in EV")
      await expect(fact(page, 1, "State")).toHaveText("Plugged")
      await connector(page, 1).getByRole("textbox", { name: "Tag" }).fill("GOODTAG")
      await press(page, 1, "Present tag")
      await expect(fact(page, 1, "State")).toHaveText("Charging")
    }
    // How transactions ended, in the words of either protocol.
    const ends = () => legacy ? bay.of(id, "StopTransaction").map((m) => m.body.reason)
      : bay.of(id, "TransactionEvent").filter((m) => m.body.eventType === "Ended").map((m) => m.body.transactionInfo.stoppedReason)

    // A fault that stops charging, on one connector.
    await charge()
    await connector(page, 1).getByText("Simulate a fault").click()
    await connector(page, 1).getByRole("combobox", { name: "Fault" }).selectOption("Over-current")
    await connector(page, 1).getByRole("textbox", { name: "Vendor code" }).fill("E42")
    await press(page, 1, "Report fault")
    await expect(fact(page, 1, "State")).toHaveText("Faulted")
    await expect(fact(page, 1, "Fault")).toContainText("E42")
    await expect(fact(page, 2, "State").first()).toHaveText("Idle")
    if (legacy) await expect.poll(ends).toEqual(["Other"])
    await expect.poll(() => bay.of(id, "StatusNotification").some((m) => (m.body.status ?? m.body.connectorStatus) === "Faulted")).toBe(true)
    await press(page, 1, "Clear fault")
    await expect(connector(page, 1).getByRole("status")).toContainText("cleared")
    // OCPP 2.0.1 only suspends the transaction, which then goes on.
    if (!legacy) await expect(fact(page, 1, "State")).toHaveText("Charging")
    await press(page, 1, "Unplug EV")
    await expect(fact(page, 1, "State")).toHaveText("Idle")
    if (!legacy) await expect.poll(ends).toEqual(["OvercurrentFault"])

    // Offline during a charge, which goes on and is reported afterwards.
    await charge()
    await whole.getByText("Faults and interruptions").click()
    const connections = () => bay.of(id, "connect").length
    const before = connections()
    await whole.getByRole("button", { name: "Go offline" }).click()
    await expect(state).toContainText("Offline")
    await expect(fact(page, 1, "State")).toHaveText("Charging")
    expect(await plugyard.cli("ps", "-s", "Bay")).toContain("offline")
    await press(page, 1, "Stop charging")
    await expect(fact(page, 1, "Transaction")).toHaveText("—")
    expect(ends()).toHaveLength(1)
    await whole.getByRole("button", { name: "Go online" }).click()
    await expect(state).toContainText("Online")
    await expect.poll(connections).toBe(before + 1)
    await expect.poll(() => ends().slice(1)).toEqual(["Local"])
    await press(page, 1, "Unplug EV")
    await expect(fact(page, 1, "State")).toHaveText("Idle")

    // An orderly reboot.
    await charge()
    const boots = () => bay.of(id, "BootNotification").length
    const booted = boots()
    await whole.getByRole("button", { name: "Reboot" }).click()
    await expect.poll(boots).toBe(booted + 1)
    await expect.poll(() => ends().at(-1)).toBe(legacy ? "Reboot" : "ImmediateReset")
    await expect(state).toContainText("Online")
    await press(page, 1, "Unplug EV")
    await expect(fact(page, 1, "State")).toHaveText("Idle")

    // A power cut asks first, says nothing to the CSMS and is reported later.
    await charge()
    const ended = ends().length
    await whole.getByRole("button", { name: "Cut power" }).click()
    const confirm = page.getByRole("dialog", { name: "Cut the power of 1 charger?" })
    await expect(confirm).toContainText("1 active transaction will end.")
    await confirm.getByRole("button", { name: "Cut power" }).click()
    await expect(details.getByText("Stopped")).toBeVisible()
    await expect(whole).toHaveCount(0)
    expect(ends()).toHaveLength(ended)
    await details.getByRole("button", { name: "Start" }).click()
    await expect(state).toContainText("Online")
    await expect.poll(() => ends().at(-1)).toBe("PowerLoss")

    // The next upload of diagnostics fails when the CSMS asks for it.
    await whole.getByText("Faults and interruptions").click()
    const step = whole.getByRole("combobox", { name: "Step that fails" })
    await expect(step.getByRole("option", { name: "Firmware signature check" })).toHaveCount(legacy ? 0 : 1)
    if (legacy) await expect(whole).toContainText("The signature check needs OCPP 2.0.1.")
    await step.selectOption("Diagnostics upload")
    await whole.getByRole("button", { name: "Fail the next one" }).click()
    await expect(whole.getByRole("status")).toContainText("the next diagnostics upload will fail")
    const location = bay.url.replace("ws:", "http:") + "/"
    bay.call(id, legacy ? "GetDiagnostics" : "GetLog", legacy ? { location }
      : { logType: "DiagnosticsLog", requestId: 1, log: { remoteLocation: location } })
    await expect.poll(() => bay.of(id, legacy ? "DiagnosticsStatusNotification" : "LogStatusNotification").at(-1)?.body.status,
      { timeout: 20000 }).toMatch(/^Upload(Failed|Failure)$/)
  })
}
