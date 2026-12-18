import { defineConfig, devices } from '@playwright/test'

const port = Number(process.env.INSTEADLY_E2E_PORT || 18080)
const ga4Port = Number(process.env.INSTEADLY_E2E_GA4_PORT || 18081)
const baseURL = `http://127.0.0.1:${port}`
const ga4BaseURL = `http://127.0.0.1:${ga4Port}`

// The suite runs against the local embedded binary built by `make build`. Every test
// blocks non-loopback requests, so no live provider/credential is ever contacted.
export default defineConfig({
  testDir: './e2e',
  timeout: 30_000,
  expect: { timeout: 5_000 },
  fullyParallel: false,
  workers: 1,
  forbidOnly: Boolean(process.env.CI),
  reporter: [['list']],
  use: {
    baseURL,
    headless: true,
    trace: 'off',
    screenshot: 'off',
    video: 'off',
  },
  projects: [
    { name: 'chromium', use: { ...devices['Desktop Chrome'] } },
  ],
  webServer: [
    {
      command: 'cd .. && ./bin/insteadly',
      url: `${baseURL}/healthz`,
      reuseExistingServer: !process.env.CI,
      timeout: 30_000,
      env: {
        INSTEADLY_HTTP_ADDR: `127.0.0.1:${port}`,
        INSTEADLY_STORAGE_LOCAL_DIR: process.env.INSTEADLY_E2E_DATA || '/tmp/insteadly-e2e-data',
        INSTEADLY_PUBLIC_SITE_ORIGIN: baseURL,
        INSTEADLY_PUBLIC_ANALYTICS_PROVIDER: 'off',
      },
    },
    {
      // Test-only Go fixture (package test, not the production binary): reviewed legal
      // pages + a fake GA4 id, so the real consent/analytics JS can be exercised.
      command: "cd .. && go test ./internal/publicsite -run '^TestE2EGA4FixtureServer$' -count=1",
      url: `${ga4BaseURL}/en/`,
      reuseExistingServer: !process.env.CI,
      timeout: 60_000,
      env: {
        INSTEADLY_E2E_GA4_FIXTURE: '1',
        INSTEADLY_E2E_GA4_PORT: String(ga4Port),
      },
    },
  ],
})
