import { execFile, spawn } from "node:child_process"
import { once } from "node:events"
import { copyFile, mkdtemp, rm, writeFile } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join, resolve } from "node:path"
import { promisify } from "node:util"
import { expect, test } from "@playwright/test"

test("two tabs follow CLI changes and resynchronize after an SSE outage", async ({ page, context }) => {
  test.setTimeout(60000)
  let second: import("@playwright/test").Page | undefined
  const dir = await mkdtemp(join(tmpdir(), "py-sync-"))
  const env = { ...process.env, PLUGYARD_DATA_DIR: dir }
  const exe = resolve(process.platform === "win32" ? "../plugyard.exe" : "../plugyard")
  const cli = (...args: string[]) => promisify(execFile)(exe, args, { env, timeout: 10000 })
  await copyFile("../examples/Chargerfile", join(dir, "Chargerfile"))
  const server = spawn(exe, ["ui", "--no-open"], { env })
  const stopped = once(server, "exit")
  let output = ""
  for (const stream of [server.stdout, server.stderr]) {
    stream.on("data", (data) => {
      output += data
    })
  }
  try {
    const file = join(dir, "North.yaml")
    await writeFile(
      file,
      [
        "name: North",
        "csms: {url: ws://localhost:9001/private}",
        "chargers:",
        "  north:",
        "    model: ./Chargerfile",
        "    id: CP-1",
        "    state: { connection: offline }",
      ].join("\n"),
    )
    await cli("site", "up", "-f", file, "--no-start")

    await expect.poll(() => output).toMatch(/file:\/\/\S+\.html/)
    await page.goto(output.match(/file:\/\/\S+\.html/)![0])
    await expect(page.getByRole("button", { name: /North Stopped/ })).toBeVisible()

    const popup = context.waitForEvent("page")
    await page.evaluate(() => window.open("/", "_blank"))
    second = await popup
    await second.waitForLoadState("domcontentloaded")
    await expect(second.getByRole("button", { name: /North Stopped/ })).toBeVisible()

    await cli("site", "start", "-s", "North")
    await expect.poll(async () => await cli("ps", "--format", "json").then((r) => r.stdout), { timeout: 20000 })
      .toContain('"chargePointId":"CP-1"')
    await expect(page.getByRole("button", { name: /North Running/ })).toBeVisible({ timeout: 20000 })
    await expect(second.getByRole("button", { name: /North Running/ })).toBeVisible({ timeout: 20000 })

    await context.setOffline(true)
    await cli("site", "stop", "-s", "North")
    await context.setOffline(false)
    await expect(page.getByRole("button", { name: /North Stopped/ })).toBeVisible({ timeout: 10000 })
    await expect(second.getByRole("button", { name: /North Stopped/ })).toBeVisible({ timeout: 10000 })
  } finally {
    if (second && !second.isClosed()) await second.close()
    await page.close()
    if (server.exitCode === null) server.kill()
    await stopped
    await new Promise((resolve) => setTimeout(resolve, 1500))
    await context.close()
    try {
      await rm(dir, { recursive: true, force: true, maxRetries: 10, retryDelay: 250 })
    } catch {
      // Windows can keep a browser file or process handle briefly locked after shutdown.
    }
  }
})
