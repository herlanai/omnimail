import { defineConfig } from "@playwright/test"
import { randomUUID } from "node:crypto"
import { tmpdir } from "node:os"
import { join } from "node:path"

const baseURL = "http://127.0.0.1:7387"

export default defineConfig({
  testDir: "./tests",
  // Browser contexts share the same local mailbox while the Go host is up.
  workers: 1,
  reporter: "list",
  use: {
    baseURL,
    channel: "chrome",
    locale: "zh-CN",
    viewport: { width: 1280, height: 820 },
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
  webServer: {
    command: "go run . -web -port 7387",
    url: baseURL,
    // Keep the demo mailbox separate from the developer's normal preview.
    reuseExistingServer: false,
    env: { OMNIMAIL_DATA_DIR: join(tmpdir(), "omnimail-e2e-" + randomUUID()) },
    timeout: 120_000,
  },
})
