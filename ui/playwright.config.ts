import { defineConfig } from "@playwright/test"

export default defineConfig({
  // The server looks for sites that a terminal started every 5 seconds, so the
  // usual wait of 5 seconds is sometimes too short for the page to show one.
  expect: { timeout: 15000 },
  timeout: 60000,
  use: { channel: process.env.PLAYWRIGHT_CHANNEL },
})
