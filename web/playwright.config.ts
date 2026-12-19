import { defineConfig, devices } from '@playwright/test'

const port = Number(process.env.INSTEADLY_E2E_PORT || 18080)
const ga4Port = Number(process.env.INSTEADLY_E2E_GA4_PORT || 18081)
const accountPort = Number(process.env.INSTEADLY_E2E_ACCOUNT_PORT || 18082)
const pilotPort = Number(process.env.INSTEADLY_E2E_PILOT_PORT || 18083)
const testPhonePort = Number(process.env.INSTEADLY_E2E_TEST_PHONE_PORT || 18084)
const demoPort = Number(process.env.INSTEADLY_E2E_DEMO_PORT || 18085)
const baseURL = `http://127.0.0.1:${port}`
const ga4BaseURL = `http://127.0.0.1:${ga4Port}`
const accountBaseURL = `http://127.0.0.1:${accountPort}`
const pilotBaseURL = `http://127.0.0.1:${pilotPort}`
const testPhoneBaseURL = `http://127.0.0.1:${testPhonePort}`
const demoBaseURL = `http://127.0.0.1:${demoPort}`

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
    {
      // Test-only SPA/API fixture with the fake legal source and opaque-token verifier.
      // It embeds the built web bundle (make web-e2e builds it first) and exposes a
      // test-only seeded-session endpoint outside the production routes.
      command: "cd .. && go test -tags webembed ./internal/httpapi -run '^TestE2EAccountFixtureServer$' -count=1 -timeout 0",
      url: `${accountBaseURL}/healthz`,
      reuseExistingServer: !process.env.CI,
      timeout: 120_000,
      env: {
        INSTEADLY_E2E_ACCOUNT_FIXTURE: '1',
        INSTEADLY_E2E_ACCOUNT_PORT: String(accountPort),
      },
    },
    {
      // Isolated Stage 5C pilot fixture: same test-only server on a separate port with
      // pilot mode enabled (fake email capture, staff/grant fixture, synthetic retention
      // policy, mutable fixture clock and deterministic hooks). Loopback only.
      command: "cd .. && go test -tags webembed ./internal/httpapi -run '^TestE2EAccountFixtureServer$' -count=1 -timeout 0",
      url: `${pilotBaseURL}/healthz`,
      reuseExistingServer: !process.env.CI,
      timeout: 120_000,
      env: {
        INSTEADLY_E2E_ACCOUNT_FIXTURE: '1',
        INSTEADLY_E2E_ACCOUNT_PORT: String(pilotPort),
        INSTEADLY_E2E_PILOT: '1',
      },
    },
    {
      // Separate Stage 6E demo fixture: the production-importable demo directory, assistant,
      // mock runner and translator with the test-only auth provider and local test DB.
      command: "cd .. && go test -tags webembed ./internal/httpapi -run '^TestE2EAccountFixtureServer$' -count=1 -timeout 0",
      url: `${demoBaseURL}/healthz`,
      reuseExistingServer: !process.env.CI,
      timeout: 120_000,
      env: {
        INSTEADLY_E2E_ACCOUNT_FIXTURE: '1',
        INSTEADLY_E2E_ACCOUNT_PORT: String(demoPort),
        INSTEADLY_E2E_DEMO: '1',
      },
    },
    {
      // Dedicated Stage 6C fixture for the isolated non-production test-phone flag. It is
      // never enabled on the default/live fixture or the production binary.
      command: "cd .. && go test -tags webembed ./internal/httpapi -run '^TestE2EAccountFixtureServer$' -count=1 -timeout 0",
      url: `${testPhoneBaseURL}/healthz`,
      reuseExistingServer: !process.env.CI,
      timeout: 120_000,
      env: {
        INSTEADLY_E2E_ACCOUNT_FIXTURE: '1',
        INSTEADLY_E2E_ACCOUNT_PORT: String(testPhonePort),
        INSTEADLY_E2E_TEST_PHONE_FALLBACK: '1',
      },
    },
  ],
})
