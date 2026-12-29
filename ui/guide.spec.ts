import { expect, type Page } from "@playwright/test"
import { badTag } from "./csms"
import { test } from "./environment"

const button = (page: Page, name: string) => page.locator("main").getByRole("button", { name, exact: true })
const step = (page: Page) => page.locator(".guide [aria-current=step] h2")

for (const [version, started, stopped] of [["1.6", "StartTransaction", "StopTransaction"], ["2.0.1", "TransactionEvent", "TransactionEvent"]]) {
  test(`the guide leads to a complete transaction over OCPP ${version}`, async ({ page, plugyard, csms }) => {
    test.setTimeout(90000)
    const id = "FIRST-1"
    csms.boots[id] = "Rejected"
    await page.getByRole("link", { name: "Start a first charge" }).click()
    await expect(page.getByRole("heading", { level: 1, name: "First charge" })).toBeFocused()
    await expect(step(page)).toHaveText("Set up a charger")
    await button(page, "Create a charger").click()
    await page.getByLabel("Charge point ID").fill(id)
    // Nothing listens there, so the address needs a correction.
    await page.getByLabel("CSMS URL").fill("ws://127.0.0.1:9/ocpp")
    const model = page.getByLabel("Model", { exact: true })
    // Someone who does not know models can keep the suggested one.
    await expect(model).toHaveValue("dc-50-1.6")
    await expect(page.locator("#model-hint")).toContainText("The kind of charger to simulate.")
    await expect(page.locator("#model-hint")).toContainText("you can keep this one")
    await expect(page.locator("#model-hint")).toContainText("generic, not real brands")
    if (version !== "1.6") await model.selectOption("dc-50-" + version)
    await button(page, "Create").click()

    await expect(step(page)).toHaveText("Boot and register")
    await expect(page.locator("main")).toContainText(id + " is stopped.")
    await button(page, "Start charger").click()
    await expect(page.locator("main")).toContainText(id + " cannot reach ws://127.0.0.1:9.", { timeout: 10000 })
    // Trying again restarts it, after the usual confirmation.
    await button(page, "Try again now").click()
    await page.getByRole("dialog", { name: "Restart 1 charger?" }).getByRole("button", { name: "Cancel" }).click()
    await page.getByText(/^What went wrong/).click()
    await expect(page.locator(".guide-now details li").first()).toContainText("could not connect")
    await expect(page.locator(".guide-now details").last()).not.toContainText("/ocpp")

    await button(page, "Edit settings").click()
    await expect(page.locator("main")).toContainText("Correct the settings of " + id)
    await expect(page.getByLabel("Charge point ID")).toHaveValue(id)
    await page.getByLabel("CSMS URL").fill(csms.url)
    await button(page, "Create & start").click()

    // The CSMS does not know the charger yet.
    await expect(page.locator("main")).toContainText("Your CSMS, the server that manages chargers, refused " + id, { timeout: 15000 })
    await expect(page.locator("main")).toContainText("accept it if it is listed there already")
    // Allowing the charger and trying again come first, not its settings.
    await expect(page.locator(".guide-now ol li").last()).toHaveText("Then choose Try again now here.")
    await expect(button(page, "Edit settings")).toHaveCount(0)
    await expect(button(page, "Wrong ID or address?")).toBeVisible()
    await expect(page.locator("main")).toContainText(/asks again by itself at .*\d/)
    await expect(step(page)).toHaveText("Boot and register")
    if (version === "1.6") await page.screenshot({ path: "test-results/guide-rejected.png" })
    csms.boots[id] = "Accepted"
    await button(page, "Try again now").click()
    await page.getByRole("dialog").getByRole("button", { name: "Restart" }).click()
    await expect(step(page)).toHaveText("Plug in an EV", { timeout: 20000 })
    await button(page, "Plug in EV").click()
    await expect(step(page)).toHaveText("Present a tag")
    const tag = page.getByRole("textbox", { name: "Tag" })
    await tag.fill(badTag)
    await button(page, "Present tag").click()
    await expect(page.locator(".outcome").last()).toContainText(/reject|invalid|refuse/i)
    await expect(step(page)).toHaveText("Present a tag")
    // Looking at another page loses nothing.
    await page.getByRole("link", { name: "Help" }).click()
    await page.getByRole("link", { name: "Start a first charge" }).click()
    await tag.fill("GOODTAG")
    await button(page, "Present tag").click()
    await expect(step(page)).toHaveText("Charge")
    await expect(page.locator(".guide-facts")).toContainText("kW")
    expect(csms.of(id, started).length).toBeGreaterThan(0)
    if (version === "1.6") await page.screenshot({ path: "test-results/guide-charge.png" })
    // What the CLI does moves the guide on too.
    await plugyard.cli("exec", id, "stop", "-n", "1")
    await expect(step(page)).toHaveText("Unplug")
    await button(page, "Unplug EV").click()
    await expect(page.locator("main")).toContainText("Your first charge is complete.")
    await expect(step(page)).toHaveCount(0)
    const last = csms.of(id, stopped).at(-1)!
    if (version === "2.0.1") expect(last.body.eventType).toBe("Ended")

    // Overview offers it no more, and Help still does.
    await page.getByRole("link", { name: "Overview" }).click()
    await expect(page.getByRole("group", { name: "Chargers" })).toBeVisible()
    await expect(page.getByText("New to Plugyard?")).toHaveCount(0)
  })
}

test("a refused charger gets another ID on its own page, until it is accepted", async ({ page, plugyard, csms }) => {
  void plugyard
  csms.boots["WRONG-1"] = "Rejected"
  await page.getByRole("link", { name: "Create", exact: true }).click()
  await page.getByLabel("Charge point ID").fill("WRONG-1")
  await page.getByLabel("CSMS URL").fill(csms.url)
  await page.getByLabel("Model", { exact: true }).selectOption("dc-50-1.6")
  await button(page, "Create & start").click()
  await expect(page.getByText("WRONG-1 is created and running.")).toBeVisible()
  await page.getByRole("link", { name: "Chargers" }).click()
  await page.getByRole("link", { name: "WRONG-1 on WRONG-1" }).click()
  await page.getByRole("link", { name: "Open full page" }).click()
  await expect(page.locator("main")).toContainText("refused WRONG-1", { timeout: 15000 })
  await page.screenshot({ path: "test-results/charger-refused.png" })
  await button(page, "Edit settings").click()
  await expect(page.getByLabel("Model", { exact: true })).toHaveValue("dc-50-1.6")
  await page.getByLabel("Charge point ID").fill("RIGHT-1")
  await button(page, "Create & start").click()
  await expect(page.getByRole("heading", { level: 1, name: "RIGHT-1" })).toBeVisible()
  await expect(page.locator("main")).toContainText("your CSMS knows the charger as RIGHT-1", { timeout: 15000 })
  await expect(button(page, "Edit settings")).toHaveCount(0)
})

test("the guide can be dismissed for good, reopened, and used with an existing charger", async ({ page, bay }) => {
  void bay
  await page.getByText("New to Plugyard?").waitFor()
  await page.getByRole("link", { name: "Start a first charge" }).click()
  await button(page, "Not now").click()
  await expect(page.getByRole("heading", { level: 1, name: "Sites" })).toBeFocused()
  await expect(page.getByText("New to Plugyard?")).toHaveCount(0)
  await page.reload()
  await expect(page.getByRole("button", { name: /^Bay/ })).toBeVisible()
  await expect(page.getByText("New to Plugyard?")).toHaveCount(0)
  await page.getByRole("link", { name: "Help" }).click()
  await page.getByRole("link", { name: "Start a first charge" }).click()
  await page.getByRole("combobox", { name: "Existing charger" }).selectOption("V201 · Bay")
  await button(page, "Use this charger").click()
  await expect(step(page)).toHaveText("Plug in an EV")
  // Only a charger that the guide made can be corrected there.
  await expect(button(page, "Edit settings")).toHaveCount(0)
  await page.setViewportSize({ width: 360, height: 720 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)
})
