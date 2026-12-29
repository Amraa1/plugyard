import { execFile, spawn } from "node:child_process"
import { once } from "node:events"
import { copyFile, mkdtemp, rm, writeFile } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join, resolve } from "node:path"
import { promisify } from "node:util"
import { expect, test } from "@playwright/test"

test("Overview keeps duplicate IDs scoped and restores a site after a failed refresh", async ({ page }) => {
  const dir = await mkdtemp(join(tmpdir(), "py-"))
  const env = { ...process.env, PLUGYARD_DATA_DIR: dir }
  const exe = resolve(process.platform === "win32" ? "../plugyard.exe" : "../plugyard")
  const cli = (...args: string[]) => promisify(execFile)(exe, args, { env, timeout: 10000 })
  await copyFile("../examples/Chargerfile", join(dir, "Chargerfile"))
  const server = spawn(exe, ["ui", "--no-open"], { env })
  const stopped = once(server, "exit")
  let output = ""
  for (const stream of [server.stdout, server.stderr])
    stream.on("data", (data) => {
      output += data
    })
  try {
    for (const site of ["North", "South"]) {
      const file = join(dir, site + ".yaml")
      await writeFile(
        file,
        [
          "name: " + site,
          "csms: {url: ws://localhost:" + (site === "North" ? 9001 : 9000) + "/private}",
          "chargers:",
          "  " + site.toLowerCase() + ":",
          "    model: ./Chargerfile",
          "    id: CP-1",
          "    state: { connection: offline }",
        ].join("\n"),
      )
      await cli("site", "up", "-f", file, "--no-start")
    }
    await expect.poll(() => output).toMatch(/file:\/\/\S+\.html/)
    await page.goto(output.match(/file:\/\/\S+\.html/)![0])
    const site = page.getByRole("button", { name: /South/ })
    await site.click({ timeout: 4000 })
    await expect(page.getByText("CP-1", { exact: true })).toHaveCount(1)
    await expect(page.getByRole("region", { name: "South" })).toBeVisible()
    await expect(page.getByText("Off", { exact: true })).toBeVisible()
    await page.getByText("CP-1", { exact: true }).click()
    await expect(page.getByText("ws://localhost:9000", { exact: true })).toBeVisible()
    await page.goBack()
    await expect(site).toHaveAttribute("aria-pressed", "true")
    expect((await cli("ps", "--format", "json")).stdout.trim()).toBe("")
    await page.route("**/_ui/inventory", (route) => route.fulfill({ status: 503 }))
    const refresh = page.getByRole("button", { name: "Refresh" })
    await refresh.click()
    await expect(page.getByText(/Stale/).first()).toBeVisible()
    await page.unroute("**/_ui/inventory")
    await refresh.click()
    await expect(page.getByText(/Stale/)).toHaveCount(0)
    await expect(site).toHaveAttribute("aria-pressed", "true")
    await cli("site", "start", "-s", "North")
    try {
      await refresh.click()
      await page.getByRole("button", { name: /North Running/ }).click({ timeout: 5000 })
      await expect(page.getByText(/Power · On/)).toBeVisible()
      await expect(page.getByText("EVSE 1", { exact: true }).first()).toBeVisible()
      await expect(page.getByText("Offline", { exact: true })).toBeVisible()
      let failure = "unresponsive"
      await page.route("**/_ui/inventory", async (route) => {
        const response = await route.fetch()
        const rows = await response.json()
        await route.fulfill({
          json: rows.map((s: { name: string }) =>
            s.name === "North"
              ? { ...s, status: failure, chargers: [{ id: "CP-2", name: "saved", power: null }] }
              : s,
          ),
        })
      })
      await refresh.click()
      await expect(page.getByText(/Stale · Last seen/)).toBeVisible()
      await expect(page.getByText(/Power · On/)).toBeVisible()
      await expect(page.getByRole("button", { name: /South Stopped/ })).toBeVisible()
      await expect(page.getByText("CP-2", { exact: true })).toBeVisible()
      failure = "incompatible"
      await refresh.click()
      await expect(page.getByText(/Show restart/)).toBeVisible()
      await expect(page.getByText(/Stale · Last seen/)).toBeVisible()
      await expect(page.getByText("CP-2", { exact: true })).toBeVisible()
      await page.unroute("**/_ui/inventory")
      await page.reload()
      await expect(page.getByText("CP-1", { exact: true }).first()).toBeVisible()
      await expect(page.getByText(/Stale/)).toHaveCount(0)
      await expect(page.getByText("CP-2", { exact: true })).toHaveCount(0)
    } finally {
      await cli("site", "stop", "-s", "North")
    }
    await refresh.click()
    await expect(page.getByText("Off", { exact: true })).toBeVisible()
    await expect(page.getByText(/Stale/)).toHaveCount(0)
    await page.setViewportSize({ width: 360, height: 720 })
    expect(await page.evaluate(() => document.body.scrollWidth)).toBe(360)
  } finally {
    if (server.exitCode === null) server.kill()
    await stopped
    await rm(dir, { recursive: true, force: true, maxRetries: 10 })
  }
})
