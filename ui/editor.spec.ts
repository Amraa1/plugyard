import { expect, type Page } from "@playwright/test"
import { mkdir, readFile, writeFile } from "node:fs/promises"
import { join } from "node:path"
import { test } from "./environment"

const main = (page: Page) => page.locator("main")
const code = (page: Page) => main(page).getByRole("textbox", { name: "Site file" })
const button = (page: Page, name: string) => main(page).getByRole("button", { name, exact: true })

const source = `# The yard
name: Yard
csms:
  url: ws://localhost:9001
  password: "\${YARD_PASSWORD:-hunter2-hunter2}"

chargers:
  fast:   # by the entrance
    model: ./Chargerfile
    id: "FAST-{n:03}"
    count: 2
    settings: { heartbeatInterval: 5m }
    state: { connection: offline }
  slow: { model: ./Chargerfile, ids: [S-1, S-2] }
`

async function openYard(page: Page, dir: string) {
  const folder = join(dir, "home", "yard")
  await mkdir(folder)
  await writeFile(join(folder, "Chargerfile"), await readFile(join(dir, "Chargerfile")))
  await writeFile(join(folder, "site.yaml"), source)
  await page.getByRole("link", { name: "Files", exact: true }).click()
  await page.getByLabel("Path", { exact: true }).fill(folder)
  await main(page).locator("form").getByRole("button", { name: "Open" }).click()
  await button(page, "Edit Yard").click()
  await expect(page.getByRole("heading", { level: 1, name: "Edit Yard" })).toBeVisible()
  return join(folder, "site.yaml")
}

test("a mixed site goes through the form and the YAML without losing anything", async ({ page, plugyard }) => {
  const file = await openYard(page, plugyard.dir)
  const fast = page.getByRole("group", { name: "fast", exact: true })
  await expect(fast.getByLabel("ID template")).toHaveValue("FAST-{n:03}")
  await expect(fast).toContainText("Also set in the YAML: settings, state")
  await fast.getByLabel("Count").fill("3")
  await fast.getByLabel("Model", { exact: true }).selectOption("dc-50-1.6")
  await expect(fast.getByLabel("Model", { exact: true })).toHaveValue("dc-50-1.6")
  await expect(fast).toContainText("models/dc-50-1.6.yaml")
  await expect(fast).not.toContainText("cannot be used")
  await page.getByRole("group", { name: "slow", exact: true }).getByLabel("IDs", { exact: true }).fill("S-1, S-2, S-3")
  await button(page, "Add chargers").click()
  await page.getByRole("group", { name: "group-3" }).getByLabel("ID template").fill("NEW")
  await expect(main(page).getByText("cannot be used")).toHaveCount(0)
  await page.screenshot({ path: "test-results/editor-form.png", fullPage: true })

  await button(page, "YAML").click()
  await expect(code(page)).toContainText("heartbeatInterval: 5m")
  await expect(code(page)).not.toContainText("hunter2")
  await expect(code(page)).toContainText("•••")
  await page.screenshot({ path: "test-results/editor-yaml.png", fullPage: true })
  await button(page, "Review changes").click()
  const review = page.getByRole("dialog", { name: "Save these changes?" })
  await expect(review).toContainText("count: 3")
  await page.screenshot({ path: "test-results/editor-review.png" })
  expect(await readFile(file, "utf8")).toBe(source)
  await review.getByRole("button", { name: "Save file" }).click()
  await expect(page.getByText("The file of Yard is saved.")).toBeVisible()
  const saved = await readFile(file, "utf8")
  expect(saved.replace(/model: \S+dc-50-1\.6\.yaml\n/, "model: ./Chargerfile\n")).toBe(source
    .replace("count: 2", "count: 3").replace("[S-1, S-2]", "[S-1, S-2, S-3]") + "  group-3:\n    model: ./Chargerfile\n    id: NEW\n")
  await plugyard.cli("site", "up", "-f", file, "--no-start")
  expect(await plugyard.ps()).toMatchObject({ "Yard/FAST-003": "stopped", "Yard/S-3": "stopped", "Yard/NEW": "stopped" })
})

test("mistakes and changes by other programs lose no text", async ({ page, plugyard }) => {
  const file = await openYard(page, plugyard.dir)
  await button(page, "YAML").click()
  // Chrome keeps the look of highlighted text that is typed over in a style
  // attribute, which the policy refuses. The editor removes text itself.
  await code(page).click()
  await page.keyboard.press("ControlOrMeta+a")
  await page.keyboard.press("Backspace")
  await page.keyboard.insertText("name: Yard\nchargers: [")
  await expect(main(page).getByText("Correct this before you save")).toBeVisible()
  await expect(button(page, "Review changes")).toHaveAttribute("aria-disabled", "true")
  await button(page, "Form").click()
  await expect(main(page).getByText("The form needs YAML without mistakes")).toBeVisible()

  // The text stays while the user looks at another page.
  await page.getByRole("link", { name: "Models", exact: true }).click()
  await page.getByRole("link", { name: "Files", exact: true }).click()
  await expect(main(page).getByRole("listitem", { name: "Yard", exact: true })).toContainText("Unsaved changes")
  await button(page, "Edit Yard").click()
  await button(page, "YAML").click()
  await expect(code(page)).toContainText("chargers: [")
  await button(page, "Discard changes").click()
  await expect(code(page)).toContainText("by the entrance")

  await button(page, "Form").click()
  const fast = page.getByRole("group", { name: "fast", exact: true })
  await fast.getByLabel("Count").fill("many")
  await expect(main(page).getByText(/"many" has the wrong form/)).toBeVisible()
  await button(page, "Line 11").click()
  await expect(code(page)).toBeFocused()
  await button(page, "Form").click()
  await fast.getByLabel("Count").fill("4")
  await writeFile(file, source.replace("# The yard", "# Changed outside"))
  await page.evaluate(() => window.dispatchEvent(new Event("focus")))
  await expect(page.getByRole("alert")).toContainText("Another program changed this file")
  await button(page, "Keep my text").click()
  await button(page, "Review changes").click()
  const review = page.getByRole("dialog", { name: "Save these changes?" })
  await expect(review).toContainText("# Changed outside")
  // A change that comes while the user reviews is noticed as well.
  await writeFile(file, source.replace("# The yard", "# Changed again"))
  await review.getByRole("button", { name: "Save file" }).click()
  await expect(page.getByRole("alert")).toContainText("Another program changed this file")
  expect(await readFile(file, "utf8")).toContain("# Changed again")
  await button(page, "Use the file").click()
  await expect(fast.getByLabel("Count")).toHaveValue("2")
  await expect(main(page).getByText("No changes")).toBeVisible()
})
