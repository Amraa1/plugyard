import { expect, type Page } from "@playwright/test"
import { mkdir, readFile, rename, writeFile } from "node:fs/promises"
import { join } from "node:path"
import { test, type Environment } from "./environment"

const site = (page: Page, name: string) => page.locator("main").getByRole("listitem", { name, exact: true })

// A site Yard whose folder has moved since it was brought up.
async function moveYard(plugyard: Environment, password = "", query = "") {
  const home = join(plugyard.dir, "home")
  await mkdir(join(home, "old"))
  await writeFile(join(home, "old", "Chargerfile"), await readFile(join(plugyard.dir, "Chargerfile"), "utf8"))
  await writeFile(join(home, "old", "site.yaml"), [
    "# Mine", "name: Yard", `csms: { url: "ws://localhost:9001/ocpp${query}"${password && ", password: " + password} }`, "chargers:",
    "  bay: { model: ./Chargerfile, id: 'BAY-{n}', count: 2, state: { connection: offline } }",
  ].join("\n"))
  await plugyard.cli("site", "up", "-f", join(home, "old", "site.yaml"), "--no-start")
  await rename(join(home, "old"), join(home, "new"))
  return join(home, "new", "site.yaml")
}

test("a site whose folder moved keeps running and finds its file again", async ({ page, plugyard }) => {
  const file = await moveYard(plugyard)
  await page.getByRole("link", { name: "Files", exact: true }).click()
  await expect(site(page, "Yard")).toContainText("File missing")

  // The saved settings are enough to run it.
  await plugyard.cli("site", "start", "-s", "Yard")
  expect(await plugyard.ps()).toMatchObject({ "Yard/BAY-1": "offline", "Yard/BAY-2": "offline" })

  await site(page, "Yard").getByRole("button", { name: "Find the file of Yard" }).click()
  const browser = page.getByRole("dialog", { name: "Choose a site file" })
  await browser.getByRole("button", { name: "new", exact: true }).click()
  await browser.getByRole("button", { name: "site.yaml" }).click()
  await expect(page.getByText("Yard uses this file now. Its settings were not changed.")).toBeVisible()
  await expect(site(page, "Yard")).toContainText(file)
  await expect(site(page, "Yard")).not.toContainText("File missing")
  expect(await readFile(file, "utf8")).toContain("# Mine")
  expect(await plugyard.ps()).toMatchObject({ "Yard/BAY-1": "offline" })

  // The command line uses the file that was found, too.
  await plugyard.cli("site", "stop", "-s", "Yard")
  await plugyard.cli("site", "up", "-f", file, "-d")
  expect(await plugyard.ps()).toMatchObject({ "Yard/BAY-1": "offline", "Yard/BAY-2": "offline" })
})

test("lost files are written again without making up a password", async ({ page, plugyard }) => {
  await moveYard(plugyard, "hunter2", "?token=hunter3")
  await page.getByRole("link", { name: "Files", exact: true }).click()
  await expect(site(page, "Yard")).toContainText("2 chargers need a password")
  await page.screenshot({ path: "test-results/recover.png", fullPage: true })
  await page.setViewportSize({ width: 360, height: 740 })
  await page.screenshot({ path: "test-results/recover-360.png", fullPage: true })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(360)
  await page.setViewportSize({ width: 1280, height: 720 })
  await site(page, "Yard").getByRole("button", { name: "Write the file of Yard again" }).click()
  await expect(page.getByText("The files of Yard are saved.")).toBeVisible()
  await expect(page.getByText("the file refers to PLUGYARD_CSMS_PASSWORD")).toBeVisible()
  await expect(page.getByText("the file refers to PLUGYARD_CSMS_URL.")).toBeVisible()
  await expect(site(page, "Yard")).toContainText("PLUGYARD_CSMS_PASSWORD is not set")
  await page.screenshot({ path: "test-results/recover-written.png", fullPage: true })
  const text = await readFile(join(plugyard.dir, "home", "Plugyard", "sites", "Yard", "site.yaml"), "utf8")
  expect(text).toContain("password: ${PLUGYARD_CSMS_PASSWORD}")
  expect(text).toContain("${PLUGYARD_CSMS_URL}")
  expect(text).not.toContain("hunter")
})
