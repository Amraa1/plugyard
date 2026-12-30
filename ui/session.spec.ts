import { execFile, spawn } from "node:child_process"
import { once } from "node:events"
import { mkdtemp, rm } from "node:fs/promises"
import { tmpdir } from "node:os"
import { join, resolve } from "node:path"
import { promisify } from "node:util"
import { expect, test, type Page } from "@playwright/test"

const executable = resolve(process.platform === "win32" ? "../plugyard.exe" : "../plugyard")

async function sessionStatus(page: Page) {
  return page.evaluate(async () => {
    const token = sessionStorage.getItem("plugyard.session")
    const response = await fetch("/_ui/session", {
      headers: token ? { Authorization: "Bearer " + token } : {},
    })
    return response.status
  })
}

test("launch authorizes one tab and reuses the server after the tab closes", async ({ context }) => {
  const dir = await mkdtemp(join(tmpdir(), "py-"))
  const env = { ...process.env, PLUGYARD_DATA_DIR: dir }
  const ui = (...args: string[]) => promisify(execFile)(executable, ["ui", ...args], { env, timeout: 10000 })
  const server = spawn(executable, ["ui", "--no-open"], { env })
  const stopped = once(server, "exit")
  let output = ""
  for (const stream of [server.stdout, server.stderr]) {
    stream.on("data", chunk => { output += chunk })
  }

  try {
    await expect.poll(() => output).toMatch(/file:\/\/\S+\.html/)
    const origin = output.match(/http:\/\/127\.0\.0\.1:\d+/)![0]
    const launch = async (message: string) => {
      expect(message).not.toContain("#launch=")
      const page = await context.newPage()
      await page.goto(message.match(/file:\/\/\S+\.html/)![0])
      await page.waitForURL(origin + "/")
      await expect(page.getByText(/^Simulate EV chargers/)).toBeVisible()
      return page
    }

    const first = await launch(output)
    await first.reload()
    await expect(first.getByText(/^Simulate EV chargers/)).toBeVisible()
    const other = await context.newPage()
    await other.goto(origin)
    await expect(other.getByRole("heading", { name: "This tab is not connected" })).toBeVisible()
    await expect(other.getByText(/^Open Plugyard from your Start menu or applications, or run plugyard ui/)).toBeVisible()
    await expect(other.getByRole("navigation")).toHaveCount(0)
    expect(await sessionStatus(other)).toBe(401)
    await first.close()
    const status = (await ui("status")).stdout
    expect(status).toContain(origin)
    expect(status).not.toMatch(/file:|#launch=/)
    const reopened = await ui("--no-open")
    await launch(reopened.stdout + reopened.stderr)
    await ui("stop")
    expect((await stopped)[0]).toBe(0)
  } finally {
    if (server.exitCode === null) server.kill()
    await stopped
    await rm(dir, { recursive: true, force: true })
  }
})
