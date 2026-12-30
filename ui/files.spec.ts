import { expect, type Page } from "@playwright/test"
import { access, mkdir, readFile, writeFile } from "node:fs/promises"
import { join } from "node:path"
import { test } from "./environment"

const main = (page: Page) => page.locator("main")
const site = (page: Page, name: string) => main(page).getByRole("listitem", { name, exact: true })

async function openFiles(page: Page) {
  await page.getByRole("link", { name: "Files", exact: true }).click()
  await expect(page.getByRole("heading", { level: 1, name: "Files" })).toBeFocused()
}

async function createDepot(page: Page, url: string) {
  await page.getByRole("link", { name: "Create", exact: true }).click()
  await page.getByRole("link", { name: "Create site" }).click()
  await page.getByLabel("Site name").fill("Depot")
  await page.getByLabel("CSMS URL").fill(url)
  await page.getByLabel("Model", { exact: true }).selectOption("dc-50-1.6")
  await page.getByLabel("ID template").fill("FAST-{n:03}")
  await page.getByLabel("Count").fill("3")
  await main(page).getByRole("button", { name: "Create", exact: true }).click()
}

test("a created site is an ordinary file that the command line takes over unchanged", async ({ page, plugyard }) => {
  await createDepot(page, "ws://localhost:9001/ocpp")
  const file = join(plugyard.dir, "home", "Plugyard", "sites", "Depot", "site.yaml")
  await expect(page.getByText("Depot is created and stopped.")).toBeVisible()
  await expect(page.getByText(file)).toBeVisible()
  expect(await readFile(file, "utf8")).toContain("model: ../../models/dc-50-1.6.yaml")
  await openFiles(page)
  await expect(site(page, "Depot")).toContainText("In Plugyard")
  await expect(site(page, "Depot")).toContainText("Models: dc-50-1.6.yaml")
  // Sites that the command line brought up are listed with their own files.
  await expect(site(page, "North")).toContainText("Outside the workspace")

  const before = await plugyard.ps()
  await plugyard.cli("site", "up", "-f", file, "--no-start")
  expect(await plugyard.ps()).toEqual(before)

  // Removing the site keeps its files, which bring it back.
  await plugyard.cli("site", "down", "-f", file, "--reset")
  await page.reload()
  await expect(site(page, "Depot")).not.toContainText("In Plugyard")
  await site(page, "Depot").getByRole("button", { name: "Add", exact: true }).click()
  await expect(page.getByText("Depot is created and stopped.")).toBeVisible()
  expect(await plugyard.ps()).toMatchObject({ "Depot/FAST-001": "stopped", "Depot/FAST-003": "stopped" })

  // Without the site, its file is still not written over.
  await plugyard.cli("site", "down", "-f", file, "--reset")
  await writeFile(file, (await readFile(file, "utf8")) + "# mine\n")
  await createDepot(page, "ws://localhost:9001/ocpp")
  await expect(page.getByRole("alert").filter({ hasText: "already exists. It was not changed." })).toContainText(file)
  expect(await readFile(file, "utf8")).toContain("# mine")
})

test("a project elsewhere is opened by name and copied without its secrets being shown or resolved", async ({ page, plugyard }) => {
  const project = join(plugyard.dir, "home", "yard")
  await mkdir(project)
  await writeFile(join(project, "site.yaml"), [
    "# My yard", "name: Yard", "csms: { url: ws://localhost:9001/yard, password: \"${YARD_PASSWORD}\" }",
    "chargers:", "  a: { model: ../../Chargerfile, id: Y-1 }",
  ].join("\n"))
  await openFiles(page)
  await main(page).getByRole("button", { name: "Open", exact: true }).last().click()
  await expect(page.getByLabel("Path")).toHaveAttribute("aria-invalid", "true")
  await page.getByLabel("Path").fill(join(plugyard.dir, "Chargerfile"))
  await page.getByLabel("Path").press("Enter")
  await expect(page.getByLabel("Path")).toHaveAccessibleDescription(/name is required/)

  await page.getByRole("button", { name: "Browse" }).click()
  const dialog = page.getByRole("dialog", { name: "Choose a site file" })
  await dialog.getByRole("button", { name: "yard", exact: true }).click()
  await dialog.getByRole("button", { name: "site.yaml", exact: true }).click()
  await expect(site(page, "Yard")).toContainText("Outside the workspace")
  await expect(site(page, "Yard")).toContainText("YARD_PASSWORD is not set")
  await page.screenshot({ path: "test-results/files.png", fullPage: true })
  await page.setViewportSize({ width: 360, height: 720 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)
  await page.screenshot({ path: "test-results/files-mobile.png", fullPage: true })

  await site(page, "Yard").getByRole("button", { name: "Import a copy" }).click()
  await expect(page.getByText("Yard is copied into your workspace.")).toBeVisible()
  const copy = await readFile(join(plugyard.dir, "home", "Plugyard", "sites", "Yard", "site.yaml"), "utf8")
  expect(copy).toContain("# My yard")
  expect(copy).toContain("${YARD_PASSWORD}")
  expect(copy).toContain('model: "../../models/Chargerfile"')
})

test("the workspace folder is a preference", async ({ page, plugyard }) => {
  const folder = join(plugyard.dir, "projects")
  await page.getByRole("link", { name: "Preferences" }).click()
  await page.getByLabel("Workspace folder").fill("projects")
  await main(page).getByRole("button", { name: "Save", exact: true }).click()
  await expect(page.getByLabel("Workspace folder")).toBeFocused()
  await expect(page.getByText("Enter the complete path of a folder.")).toBeVisible()
  await page.getByLabel("Workspace folder").fill(folder)
  await main(page).getByRole("button", { name: "Save", exact: true }).click()
  await expect(page.getByText("Preferences saved.")).toBeVisible()
  await expect(access(folder)).rejects.toThrow()
  await createDepot(page, "ws://localhost:9001/ocpp")
  await expect(page.getByText(join(folder, "sites", "Depot", "site.yaml"))).toBeVisible()
  await access(join(folder, "models", "dc-50-1.6.yaml"))
})
