import { expect, type Page } from "@playwright/test"
import { badTag } from "./csms"
import { connector, open, press } from "./drive"
import { test } from "./environment"

const list = (page: Page) => page.getByRole("group", { name: "Logs" })
const entry = (page: Page, name: RegExp) => list(page).getByRole("button", { name })
const selected = (page: Page) => page.getByRole("complementary", { name: "Selected entry" })

for (const id of ["V16", "V201"]) {
  test(`${id}: exchanges show request, reply and result, without secrets`, async ({ page, plugyard, bay }) => {
    const errors: string[] = []
    page.on("console", (message) => message.type() === "error" && errors.push(message.text()))
    const legacy = id === "V16"
    await open(page, id)
    await press(page, 1, "Plug in EV")
    await connector(page, 1).getByRole("textbox", { name: "Tag" }).fill(badTag)
    await press(page, 1, "Present tag")
    await expect(connector(page, 1).getByRole("alert")).toContainText("refused")
    await page.getByRole("region", { name: id + " on Bay" }).getByRole("link", { name: "Logs" }).click()
    await expect(page.getByRole("heading", { name: "Logs" })).toBeFocused()
    await expect(page.getByRole("combobox", { name: "Charger" })).toHaveValue(JSON.stringify(["Bay", id]))

    await expect(list(page).locator("time").first()).toHaveText(/^\d\d:\d\d:\d\d\.\d{3}$/)

    // Our request with the CSMS's answer.
    await entry(page, /Authorize.*To the CSMS.*Invalid/).click()
    await expect(selected(page)).toContainText(badTag)
    await expect(selected(page).getByRole("region", { name: "Reply" })).toContainText('"status": "Invalid"')
    await selected(page).getByRole("region", { name: "Request" }).getByRole("button", { name: "Raw" }).click()
    await expect(selected(page).getByRole("region", { name: "Reply" }).locator(".cm-content")).toContainText("Invalid")
    const frame = await selected(page).getByRole("region", { name: "Request" }).locator("pre").textContent()
    expect(JSON.parse(frame!)).toMatchObject([2, expect.any(String), "Authorize", {}])

    // The CSMS's request with our answer, live and without the password.
    bay.call(id, ...(legacy ? ["ChangeConfiguration", { key: "AuthorizationKey", value: "s3cret-s3cret-s3cret" }]
      : ["SetVariables", { setVariableData: [{
        component: { name: "SecurityCtrlr" }, variable: { name: "BasicAuthPassword" }, attributeValue: "s3cret-s3cret-s3cret",
      }] }]) as [string, unknown])
    await entry(page, legacy ? /ChangeConfiguration.*From the CSMS/ : /SetVariables.*From the CSMS/).click()
    await expect(selected(page).getByRole("region", { name: "Request" })).toContainText("•••")
    await expect(selected(page)).not.toContainText("s3cret")
    await expect(selected(page).getByRole("region", { name: "Reply" })).toContainText("tatus")

    await page.screenshot({ path: "test-results/logs-" + id + ".png" })

    // Other chargers stay out until they are asked for.
    const other = legacy ? "V201" : "V16"
    await expect(entry(page, new RegExp(other + " · Bay"))).toHaveCount(0)
    await page.getByRole("combobox", { name: "Charger" }).selectOption("")
    await page.getByRole("combobox", { name: "Action" }).selectOption("BootNotification")
    await expect(entry(page, /BootNotification/)).toHaveCount(2)
    await page.getByRole("searchbox").fill(other)
    await expect(entry(page, /BootNotification/)).toHaveCount(1)
    await page.getByRole("searchbox").fill("")
    await page.getByRole("combobox", { name: "Action" }).selectOption("")
    await page.getByRole("combobox", { name: "Show" }).selectOption("Events")
    await expect(entry(page, /To the CSMS|From the CSMS/)).toHaveCount(0)
    await expect(entry(page, /Event/).first()).toBeVisible()
    expect(errors).toEqual([])
    expect(await plugyard.ps()).toMatchObject({ ["Bay/" + id]: "online" })
  })
}

test("the log follows, pauses without stopping the charger, and catches up", async ({ page, plugyard, bay }) => {
  test.setTimeout(60000)
  await page.getByRole("navigation").getByRole("link", { name: "Logs" }).click()
  await plugyard.cli("exec", "V16", "plug", "--evse", "1", "-n", "1")
  await plugyard.cli("exec", "V16", "tap", "GOODTAG", "--evse", "1", "-n", "1")
  const meters = entry(page, /MeterValues/)
  await expect(meters.first()).toBeInViewport({ timeout: 15000 })
  await page.getByRole("button", { name: "Pause" }).click()
  await expect(page.getByText("Paused. The chargers keep running.")).toBeVisible()
  const count = () => page.getByText(/\d+ shown\./).textContent().then((text) => Number(text!.match(/(\d+) shown/)![1]))
  await page.waitForTimeout(300)
  const shown = await count()
  const sent = bay.of("V16", "MeterValues").length
  await expect.poll(() => bay.of("V16", "MeterValues").length, { timeout: 15000 }).toBeGreaterThan(sent + 3)
  expect(await count()).toBe(shown)
  await page.getByRole("button", { name: "Resume" }).click()
  await expect.poll(count).toBeGreaterThan(shown + 3)

  // Scrolling up holds the place, however much arrives.
  await expect.poll(() => list(page).evaluate((box) => box.scrollHeight > box.clientHeight + 200), { timeout: 20000 }).toBe(true)
  await list(page).hover()
  await page.mouse.wheel(0, -5000)
  await expect(page.getByRole("button", { name: "Jump to latest" })).toBeVisible()
  const before = await count()
  await expect.poll(count, { timeout: 15000 }).toBeGreaterThan(before)
  expect(await list(page).evaluate((box) => box.scrollTop)).toBe(0)
  await page.getByRole("button", { name: "Jump to latest" }).click()
  await expect(meters.last()).toBeInViewport()
  await page.setViewportSize({ width: 360, height: 720 })
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)
})
