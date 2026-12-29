import { expect, type Page } from "@playwright/test"
import { readFile } from "node:fs/promises"
import { join } from "node:path"
import { test } from "./environment"

const main = (page: Page) => page.locator("main")
const model = (page: Page, name: string) => main(page).getByRole("listitem", { name, exact: true })

async function openModels(page: Page) {
  await page.getByRole("link", { name: "Models", exact: true }).click()
  await expect(page.getByRole("heading", { level: 1, name: "Models" })).toBeFocused()
}

test("a model made in the browser is shared by two sites and works from the command line", async ({ page, plugyard }) => {
  await openModels(page)
  await expect(model(page, "DC 350 kW")).toHaveCount(2)
  await main(page).getByRole("button", { name: "New model" }).click()
  await expect(page.getByLabel("Vendor")).toBeFocused()
  await main(page).getByRole("button", { name: "Save model" }).click()
  await expect(page.getByLabel("Vendor")).toHaveAccessibleDescription("Fill in this field.")
  await page.getByLabel("Vendor").fill("Acme")
  await page.getByLabel("Model name").fill("Duo 60")
  await page.getByLabel("Protocol").selectOption("2.0.1")
  await main(page).getByRole("button", { name: "Add EVSE" }).click()
  const second = page.getByRole("group", { name: "EVSE 2" })
  await second.getByLabel("Maximum power").fill("60")
  await second.getByLabel("Connectors").fill("CCS2, CHAdeMO")
  await main(page).getByRole("button", { name: "Save model" }).click()
  await expect(second.getByLabel("Maximum power")).toBeFocused()
  await expect(second).toContainText("such as 50kW")
  await second.getByLabel("Maximum power").fill("60kW")
  await page.screenshot({ path: "test-results/new-model.png", fullPage: true })
  await main(page).getByRole("button", { name: "Save model" }).click()
  await expect(page.getByText("Duo 60 is in your library.")).toBeVisible()
  await expect(model(page, "Duo 60")).toContainText("50 kW CCS2, 60 kW CCS2 / CHAdeMO")

  for (const name of ["West", "East"]) {
    await page.getByRole("link", { name: "Create", exact: true }).click()
    await page.getByRole("link", { name: "Create site" }).click()
    await page.getByLabel("Site name").fill(name)
    await page.getByLabel("CSMS URL").fill("ws://localhost:9001")
    await page.getByLabel("Model", { exact: true }).selectOption({ label: "Acme Duo 60 · CCS2" })
    await page.getByLabel("Count").fill("1")
    await main(page).getByRole("button", { name: "Create", exact: true }).click()
    await expect(page.getByText(name + " is created and stopped.")).toBeVisible()
  }
  await openModels(page)
  await expect(model(page, "Duo 60")).toContainText("Used by East, West")
  const file = join(plugyard.dir, "home", "Plugyard", "models", "acme-duo-60.yaml")
  expect(await readFile(join(plugyard.dir, "home", "Plugyard", "sites", "West", "site.yaml"), "utf8")).toContain("../../models/acme-duo-60.yaml")
  await plugyard.cli("run", file, "--csms", "ws://localhost:9001", "--id", "SOLO", "--no-start")
  expect(await plugyard.ps()).toMatchObject({ "SOLO/SOLO": "stopped" })
})

test("a Chargerfile is imported, duplicated and exported", async ({ page, plugyard }) => {
  const home = join(plugyard.dir, "home")
  await openModels(page)
  await main(page).getByRole("button", { name: "Import" }).click()
  const files = page.getByRole("dialog", { name: "Choose a Chargerfile" })
  await files.getByRole("button", { name: "Parent folder" }).click()
  await files.getByRole("button", { name: "Chargerfile", exact: true }).click()
  await expect(page.getByText("is in your library.")).toBeVisible()
  const original = await readFile(join(plugyard.dir, "Chargerfile"), "utf8")
  expect(await readFile(join(home, "Plugyard", "models", "Chargerfile"), "utf8")).toBe(original)
  const row = main(page).getByRole("listitem").filter({ hasText: join("models", "Chargerfile") })

  await row.getByRole("button", { name: "Duplicate" }).click()
  await page.getByRole("dialog").getByLabel("Model name").fill("Second")
  await page.getByRole("dialog").getByRole("button", { name: "Duplicate" }).click()
  await expect(page.getByText("Second is in your library.")).toBeVisible()

  await model(page, "Second").getByRole("button", { name: "Export" }).click()
  await page.getByRole("dialog", { name: "Choose a folder" }).getByRole("button", { name: "Use this folder" }).click()
  await expect(page.getByText("Second is exported.")).toBeVisible()
  await model(page, "Second").getByRole("button", { name: "Export" }).click()
  await page.getByRole("dialog", { name: "Choose a folder" }).getByRole("button", { name: "Use this folder" }).click()
  await expect(page.getByText(/already exists and was left alone/)).toBeVisible()
  await page.setViewportSize({ width: 360, height: 720 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)
})
