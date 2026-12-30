import { expect } from "@playwright/test"
import { test } from "./environment"

test("the Web UI runs without a terminal and is quit from the browser", async ({ page, plugyard }) => {
  await plugyard.cli("ui", "stop")
  const opened = await plugyard.cli("ui", "--background", "--no-open")
  try {
    expect(opened).toContain("running in the background")
    // A second launch reuses it.
    const again = await plugyard.cli("ui", "--background", "--no-open")
    expect(again.match(/http:\S+/)![0]).toBe(opened.match(/http:\S+/)![0])
    await page.goto(again.match(/file:\/\/\S+\.html/)![0])
    await page.getByRole("navigation").getByRole("link", { name: "Preferences" }).click()

    // This environment is chosen by a variable that a sign-in would not have.
    await expect(page.getByText("because PLUGYARD_DATA_DIR selects this environment")).toBeVisible()
    await page.getByRole("button", { name: "Quit the Web UI" }).click()
    await expect(page.getByRole("heading", { name: "The Web UI has stopped" })).toBeFocused()
    await expect(page.locator("main")).toContainText("or run plugyard ui, to come back")
    await expect.poll(() => plugyard.cli("ui", "status")).toContain("not running")
    expect(Object.keys(await plugyard.ps())).toHaveLength(4)
  } finally {
    await plugyard.cli("ui", "stop")
  }
})

test("opening at sign-in follows the system", async ({ page, plugyard }) => {
  void plugyard
  let on = false
  await page.route("**/_ui/app", (route) => route.fulfill({ json: { signIn: on } }))
  await page.route("**/_ui/app/sign-in", (route) => {
    on = route.request().postDataJSON() as boolean
    return route.fulfill({ json: { signIn: on } })
  })
  await page.getByRole("navigation").getByRole("link", { name: "Preferences" }).click()
  const choice = page.getByRole("checkbox", { name: "Open Plugyard when I sign in" })
  await expect(choice).not.toBeChecked()
  await choice.click()
  await expect(choice).toBeChecked()
  expect(on).toBe(true)
  // Turned off in the system's settings meanwhile.
  on = false
  await page.evaluate(() => window.dispatchEvent(new Event("focus")))
  await expect(choice).not.toBeChecked()
  await page.route("**/_ui/app/sign-in", (route) => route.fulfill({ status: 500 }))
  await choice.click()
  await expect(page.getByText("Could not read or change whether Plugyard opens at sign-in.")).toBeVisible()
  await expect(choice).not.toBeChecked()
})
