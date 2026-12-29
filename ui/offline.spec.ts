import { spawn } from "node:child_process"
import { once } from "node:events"
import { mkdtemp, rm } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join, resolve } from "node:path"
import { expect, test } from "@playwright/test"

const executable = resolve(process.platform === "win32" ? "../plugyard.exe" : "../plugyard")

test("the standalone executable renders the Web UI offline", async ({ page }) => {
  const data = await mkdtemp(join(tmpdir(), "py-"))
  const server = spawn(executable, ["ui", "--no-open"], {
    env: { PLUGYARD_DATA_DIR: data, TEMP: data, TMP: data, TMPDIR: data, PATH: "" },
  })
  const stopped = once(server, "exit")
  let output = ""
  for (const stream of [server.stdout, server.stderr]) {
    stream.on("data", chunk => { output += chunk })
  }
  try {
    await expect.poll(() => output).toContain("manually")
    const origin = new URL(output.match(/Web UI: (http:\/\/127\.0\.0\.1:\d+)\//)![1]).origin
    const errors: string[] = []
    page.on("pageerror", error => errors.push(error.message))
    page.on("requestfailed", request => errors.push(request.url()))
    page.on("response", response => {
      if (!response.ok()) errors.push(response.url())
    })
    await page.route("**/*", route => {
      if (new URL(route.request().url()).origin === origin) return route.continue()
      errors.push(route.request().url())
      return route.abort()
    })
    await page.emulateMedia({ colorScheme: "dark" })
    await page.goto(origin)
    await expect(page.getByRole("heading", { name: "Welcome to Plugyard" })).toBeVisible()
    await page.evaluate(() => document.fonts.ready)
    expect(await page.evaluate(() => Array.from(document.fonts)
      .filter(font => font.status === "loaded").map(font => font.family))).toEqual(
        expect.arrayContaining(["Geist", "Geist Mono"]))
    await expect(page.locator("html")).toHaveCSS("color-scheme", "dark")
    await page.screenshot({ path: "test-results/dark.png" })
    await page.getByRole("button", { name: "Use light theme" }).click()
    await page.reload()
    await expect(page.locator("html")).toHaveCSS("color-scheme", "light")
    await page.getByRole("button", { name: "Collapse sidebar" }).click()
    await expect(page.getByRole("button", { name: "Expand sidebar" })).toBeVisible()
    await page.setViewportSize({ width: 360, height: 720 })
    await expect(page.getByRole("heading")).toBeInViewport()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(360)
    await page.screenshot({ path: "test-results/light.png" })
    expect(errors).toEqual([])
  } finally {
    server.kill()
    await stopped
    await rm(data, { recursive: true, force: true })
  }
})
