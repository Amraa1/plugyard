import { readFile } from "node:fs/promises"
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

test("copies and exports hide tags and secrets but still show what went wrong", async ({ page, context, plugyard, bay }) => {
  await context.grantPermissions(["clipboard-read", "clipboard-write"])
  await plugyard.cli("exec", "V16", "tap", badTag, "--evse", "1", "-n", "1")
  await plugyard.cli("exec", "V201", "plug", "--evse", "1", "-n", "1")
  await plugyard.cli("exec", "V201", "tap", "GOODTAG", "--evse", "1", "-n", "1")
  bay.call("V16", "DataTransfer", { vendorId: "acme", data: JSON.stringify({ user: { idTag: badTag, password: "s3cret" }, code: 7 }) })
  bay.call("V16", "ChangeConfiguration", { key: "AuthorizationKey", value: "s3cret-s3cret-s3cret" })
  await page.getByRole("navigation").getByRole("link", { name: "Logs" }).click()
  // Meter values keep arriving and move older entries out of view.
  for (const action of ["ChangeConfiguration", "TransactionEvent"]) {
    await page.getByRole("combobox", { name: "Action" }).selectOption(action)
    await expect(entry(page, new RegExp(action)).first()).toBeVisible()
  }
  await page.getByRole("combobox", { name: "Action" }).selectOption("")

  const download = page.waitForEvent("download")
  await page.getByRole("button", { name: "Export shown" }).click()
  const file = await download
  expect(file.suggestedFilename()).toMatch(/^plugyard-logs-.*\.jsonl$/)
  const exported = await readFile(await file.path(), "utf8")
  await expect(page.getByText(/^Exported \d+ entries\.$/)).toBeVisible()
  await page.getByRole("button", { name: "Copy shown" }).click()
  await expect(page.getByText(/^Copied \d+ entries\.$/)).toBeVisible()
  const copied = await page.evaluate(() => navigator.clipboard.readText())
  for (const text of [exported, copied]) {
    for (const secret of [badTag, "GOODTAG", "s3cret"]) expect(text).not.toContain(secret)
  }

  // The refused tag has one name in its request, in the event and in the
  // vendor's data, and the reply still belongs to the request.
  const lines = exported.trim().split("\n").map((line) => JSON.parse(line))
  const of = (action: string) => lines.find((line) => line.message?.[2] === action && line.chargePointId === "V16")
  const authorize = of("Authorize")
  const tag = authorize.message[3].idTag
  expect(tag).toMatch(/^tag-\d$/)
  const reply = lines.find((line) => line.message?.[0] === 3 && line.message[1] === authorize.message[1])
  expect(reply).toMatchObject({ site: "Bay", chargePointId: "V16", kind: "received", message: [3, authorize.message[1], { idTagInfo: { status: "Invalid" } }] })
  expect(JSON.parse(of("DataTransfer").message[3].data)).toEqual({ user: { idTag: tag, password: "•••" }, code: 7 })
  expect(lines.find((line) => line.kind === "event" && line.text.includes("rejected by the CSMS")).text).toContain("tag " + tag + " rejected")
  const other = lines.find((line) => line.chargePointId === "V201" && line.message?.[2] === "Authorize").message[3].idToken
  expect(other.idToken).toMatch(/^tag-\d$/)
  expect(other.idToken).not.toBe(tag)
  expect(lines.map((line) => line.time)).toEqual(lines.map((line) => line.time).sort())

  // Only what the filters show, and the same rule for a single message.
  await page.getByRole("combobox", { name: "Action" }).selectOption("Authorize")
  await expect(entry(page, /BootNotification/)).toHaveCount(0)
  await page.getByRole("button", { name: "Copy shown" }).click()
  await expect(page.getByText("Copied 2 entries.")).toBeVisible()
  expect((await page.evaluate(() => navigator.clipboard.readText())).trim().split("\n")).toHaveLength(4)
  await entry(page, /V16.*Invalid/).click()
  await expect(selected(page)).toContainText(badTag)
  await selected(page).getByRole("region", { name: "Request" }).getByRole("button", { name: "Copy" }).click()
  await expect(selected(page).getByRole("button", { name: "Copied" })).toBeVisible()
  const single = await page.evaluate(() => navigator.clipboard.readText())
  expect(JSON.parse(single)[3]).toEqual({ idTag: "tag-1" })
})
