import { expect, type Page } from "@playwright/test"
import { readFile, writeFile } from "node:fs/promises"
import { join } from "node:path"
import { test } from "./environment"

const main = (page: Page) => page.locator("main")
const code = (page: Page) => main(page).getByRole("textbox", { name: "Scenario" })
const button = (page: Page, name: string) => main(page).getByRole("button", { name, exact: true })
const plan = (page: Page) => main(page).getByRole("region", { name: "Plan" })
const row = (page: Page, step: number) => plan(page).getByRole("row").nth(step)

// Chrome styles text that replaces a selection, which the page refuses.
async function write(page: Page, text: string) {
  await code(page).click()
  await page.keyboard.press("ControlOrMeta+a")
  await page.keyboard.press("Backspace")
  await page.keyboard.insertText(text)
}

test("a scenario is written, checked and planned for one site without acting on it", async ({ page, plugyard, bay }) => {
  await page.getByRole("link", { name: "Scenarios", exact: true }).click()
  await page.getByLabel("Name", { exact: true }).fill("Evening rush")
  await button(page, "Create").click()
  await expect(page.getByRole("heading", { level: 1, name: "Edit Evening rush" })).toBeVisible()

  // The only running site is chosen, and its speed is used.
  await expect(page.getByLabel("Site", { exact: true })).toHaveValue("Bay")
  await expect(row(page, 1)).toContainText(/plug --evse 1.*V16, V201/)
  await expect(main(page)).toContainText("3 of 3 steps over 30m, which takes 3m at speed 10.")

  // A mistake is shown with its line and cannot be saved.
  await write(page, "name: Evening rush\nsteps:\n  - { at: 0s, charger: V16, do: jump }\n")
  await expect(main(page)).toContainText(/Line 3\s*step 1: do "jump" is unknown/)
  await expect(button(page, "Review changes")).toHaveAttribute("aria-disabled", "true")
  await expect(main(page)).toContainText("Correct the text to see its plan.")

  const text = [
    "name: Evening rush", "steps:",
    "  - { at: 0s, charger: \"V*\", do: plug, evse: 1 }",
    "  - { at: 10m, charger: \"CP-*\", do: fault, kind: ground-failure }",
    "  - { at: 40m, charger: V16, do: unplug, evse: 1 }", "",
  ].join("\n")
  await write(page, text)
  await expect(main(page)).toContainText("1 step matches no charger and would fail.")
  await expect(row(page, 2)).toContainText("None")

  // A part starts at once, and a speed of its own replaces the site's.
  await page.getByLabel("From step").fill("2")
  await page.getByLabel("Speed").fill("60")
  await expect(row(page, 1)).toContainText("Skipped")
  await expect(row(page, 2)).toContainText(/10m\s*0s/)
  await expect(row(page, 3)).toContainText(/40m\s*30s/)
  await expect(main(page)).toContainText("2 of 3 steps over 30m, which takes 30s at speed 60.")
  await page.getByLabel("To step").fill("9")
  await expect(main(page)).toContainText("Choose steps from 1 to 3, in order.")
  await page.getByLabel("To step").fill("")

  // The other sites have the same charge point IDs as each other.
  await page.getByLabel("Site", { exact: true }).selectOption("North")
  await expect(row(page, 2)).toContainText("CP-1, CP-2")
  await expect(row(page, 3)).toContainText("None")
  await page.screenshot({ path: "test-results/scenario.png", fullPage: true })

  await button(page, "Review changes").click()
  await page.getByRole("button", { name: "Save file" }).click()
  await expect(main(page)).toContainText("Evening rush is saved.")
  await expect(main(page)).toContainText("No changes")
  const file = join(plugyard.dir, "home", "Plugyard", "scenarios", "Evening rush.yaml")
  expect(await readFile(file, "utf8")).toBe(text)
  expect(await plugyard.cli("scenario", "validate", file, "-s", "North")).toContain("3 steps over 40m0s")
  await page.setViewportSize({ width: 360, height: 720 })
  await page.screenshot({ path: "test-results/scenario-360.png", fullPage: true })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)

  // Nothing of this reached a charger.
  expect(bay.messages.filter((m) => m.action === "StatusNotification" && JSON.stringify(m).includes("Preparing"))).toEqual([])
  expect(await plugyard.ps()).toMatchObject({ "Bay/V16": "online", "North/CP-1": "stopped" })
})

test("a scenario elsewhere is edited in place or copied", async ({ page, plugyard }) => {
  const file = join(plugyard.dir, "home", "rush.yaml")
  await writeFile(file, "# Mine\nname: Rush\nsteps:\n  - { at: 1m, charger: CP-1, do: reboot }\n")
  await page.getByRole("link", { name: "Scenarios", exact: true }).click()
  await page.getByLabel("Path", { exact: true }).fill(join(plugyard.dir, "North.yaml"))
  await button(page, "Open").click()
  await expect(main(page)).toContainText("is not a scenario file")
  await button(page, "Browse").click()
  await page.getByRole("dialog", { name: "Choose a scenario file" }).getByRole("button", { name: "rush.yaml" }).click()
  await expect(code(page)).toContainText("# Mine")

  // Unsaved text stays while the user looks elsewhere.
  await write(page, "# Mine\nname: Rush\nsteps:\n  - { at: 2m, charger: CP-1, do: reboot }\n")
  await page.getByRole("link", { name: "Files", exact: true }).click()
  await page.getByRole("link", { name: "Scenarios", exact: true }).click()
  const item = main(page).getByRole("listitem", { name: "Rush" })
  await expect(item).toContainText(/Outside the workspace.*Unsaved changes/)
  await item.getByRole("button", { name: "Import a copy" }).click()
  await expect(main(page).getByRole("listitem", { name: "Rush" })).toHaveCount(2)
  expect(await readFile(join(plugyard.dir, "home", "Plugyard", "scenarios", "rush.yaml"), "utf8")).toContain("at: 1m")
})

// Before the editor kept up with React, about every third round lost its text.
test("text typed while a slow page redraws is kept", async ({ page, plugyard: _ }) => {
  await page.getByRole("link", { name: "Scenarios", exact: true }).click()
  await page.getByLabel("Name", { exact: true }).fill("Fast")
  await button(page, "Create").click()
  await code(page).click()
  const session = await page.context().newCDPSession(page)
  await session.send("Emulation.setCPUThrottlingRate", { rate: 4 })
  for (let round = 0; round < 25; round++) {
    await write(page, `name: r${round}\nsteps:\n  - { at: 0s, charger: V16, do: jump }\n`)
    await page.waitForTimeout(round % 4 * 60 + 150)
    expect(await code(page).textContent()).toContain("name: r" + round)
  }
})
