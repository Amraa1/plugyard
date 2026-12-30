import { execFile } from "node:child_process"
import { delimiter, resolve } from "node:path"
import { promisify } from "node:util"

import { expect, type Page } from "@playwright/test"
import { connector, fact, open, press } from "./drive"
import { test } from "./environment"

const windows = process.platform === "win32"

// Runs copied text as a user would, in the shell that it is quoted for.
const paste = async (command: string, dir: string) => {
  const env = { ...process.env, PLUGYARD_DATA_DIR: dir, PATH: resolve("..") + delimiter + process.env.PATH }
  const [shell, ...args] = windows ? ["powershell", "-NoProfile", "-Command"] : ["sh", "-c"]
  return (await promisify(execFile)(shell, [...args, command], { env, timeout: 30000 })).stdout
}

const copyFrom = async (page: Page, place: ReturnType<Page["locator"]>) => {
  await place.getByText("Same from a terminal").click()
  await place.getByRole("button", { name: "Copy command" }).click()
  await expect(place.getByText("Copied.")).toBeVisible()
  await place.getByText("Same from a terminal").click()
  return page.evaluate(() => navigator.clipboard.readText())
}

test("copied commands do what the browser did", async ({ page, context, plugyard, bay }) => {
  test.setTimeout(90000)
  await context.grantPermissions(["clipboard-read", "clipboard-write"])
  await open(page, "V16")
  await connector(page, 1).getByRole("combobox", { name: "EV to plug in" }).selectOption("Custom EV…")
  await connector(page, 1).getByLabel("Battery (kWh)").fill("82.5")
  await connector(page, 1).getByLabel("Charge at arrival (%)").fill("33")
  await press(page, 1, "Plug in EV")
  await expect(fact(page, 1, "State")).toHaveText("Plugged")
  const plug = await copyFrom(page, connector(page, 1))
  expect(plug).toContain("exec V16 plug -s Bay --evse 1 -n 1 --battery 82.5kWh --soc 33%")
  await press(page, 1, "Unplug EV")
  await expect(fact(page, 1, "State")).toHaveText("Idle")
  await paste(plug, plugyard.dir)
  await expect(fact(page, 1, "State")).toHaveText("Plugged")
  await expect(connector(page, 1)).toContainText("33% of")

  // Text with every character that a shell could take for its own.
  const odd = "a $HOME `x` 100% 'q' \\ & ;"
  await connector(page, 1).getByText("Simulate a fault").click()
  await connector(page, 1).getByRole("textbox", { name: "Details" }).fill(odd)
  await press(page, 1, "Report fault")
  await expect(fact(page, 1, "Fault")).toContainText(odd)
  const fault = await copyFrom(page, connector(page, 1))
  await press(page, 1, "Clear fault")
  await expect(fact(page, 1, "State")).not.toHaveText("Faulted")
  await paste(fault, plugyard.dir)
  await expect(fact(page, 1, "Fault")).toContainText(odd)

  // Several chargers, and a lifecycle action with its confirmation.
  await page.getByRole("navigation").getByRole("link", { name: "Chargers" }).click()
  for (const id of ["V16", "V201"]) await page.getByRole("checkbox", { name: `Select ${id} on Bay` }).check()
  await page.getByRole("button", { name: "Simulate…" }).click()
  const bulk = page.getByRole("dialog")
  await bulk.getByRole("combobox", { name: "Action" }).selectOption("Present tag")
  await bulk.getByRole("textbox", { name: "Tag" }).fill("")
  await bulk.getByText("Same from a terminal").click()
  await expect(bulk).toContainText("Enter a tag to see the command.")
  await bulk.getByRole("combobox", { name: "Action" }).selectOption("Go offline")
  await bulk.getByRole("combobox", { name: "Time offline" }).selectOption("5 minutes")
  await expect(bulk.locator("pre")).toHaveText(
    "plugyard exec V16 offline -s Bay --for 300s\nplugyard exec V201 offline -s Bay --for 300s")
  await bulk.getByRole("button", { name: "Copy command" }).click()
  await expect(bulk.getByText("Copied.")).toBeVisible()
  await paste(await page.evaluate(() => navigator.clipboard.readText()), plugyard.dir)
  await expect.poll(plugyard.ps).toMatchObject({ "Bay/V16": "offline", "Bay/V201": "offline" })
  await page.keyboard.press("Escape")
  await page.getByRole("group", { name: "Selected chargers" }).getByRole("button", { name: "Stop", exact: true }).click()
  const stop = await copyFrom(page, page.getByRole("dialog"))
  expect(stop).toBe("plugyard stop -s Bay V16 V201")
  await page.getByRole("dialog").getByRole("button", { name: "Cancel" }).click()
  await paste(stop, plugyard.dir)
  await expect.poll(plugyard.ps).toMatchObject({ "Bay/V16": "stopped", "Bay/V201": "stopped" })
})

test("the command for a new charger works and never shows credentials", async ({ page, context, plugyard }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"])
  await page.getByRole("link", { name: "Create", exact: true }).click()
  const form = page.locator("form")
  await page.getByLabel("Charge point ID").fill("CP 9")
  await page.getByLabel("CSMS URL").fill("ws://user:s3cret@localhost:9001/ocpp")
  await form.getByText("Same from a terminal").click()
  await expect(form).toContainText("without a user, password or query to see the command")
  await expect(form.locator("pre")).toHaveCount(0)
  await page.getByLabel("CSMS URL").fill("ws://localhost:9001/ocpp")
  await expect(form.locator("pre")).toHaveText('plugyard run Chargerfile --csms ws://localhost:9001/ocpp --id "CP 9" -d')
  await form.getByRole("button", { name: "Copy command" }).click()
  const copied = await page.evaluate(() => navigator.clipboard.readText())
  await paste(`cd "${plugyard.dir}"; ` + copied.replace(" -d", " --no-start"), plugyard.dir)
  expect(await plugyard.ps()).toMatchObject({ "CP 9/CP 9": "stopped" })
})
