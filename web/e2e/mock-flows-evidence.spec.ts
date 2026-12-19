import { mkdirSync } from 'node:fs'
import path from 'node:path'

import { expect, test } from './support'

const DEMO = `http://127.0.0.1:${process.env.INSTEADLY_E2E_DEMO_PORT || '18085'}`
const EVIDENCE = path.resolve(process.cwd(), '../docs/evidence/phase6e')

test.use({ baseURL: DEMO })

mkdirSync(EVIDENCE, { recursive: true })

async function capture(page: import('@playwright/test').Page, name: string) {
  await page.waitForLoadState('networkidle')
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.screenshot({ path: path.join(EVIDENCE, `${name}-desktop.png`), fullPage: true })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.screenshot({ path: path.join(EVIDENCE, `${name}-mobile.png`), fullPage: true })
  await page.setViewportSize({ width: 1440, height: 900 })
}

test('capture the labelled demo journey evidence', async ({ page }) => {
  const unique = `${Date.now()}-${Math.random().toString(36).slice(2)}`
  const query = new URLSearchParams({
    email: `demo-evidence-${unique}@example.test`,
    uid: `demo-evidence-uid-${unique}`,
    phone: 'verified',
  })
  await page.goto(`/__e2e/seed-session?${query.toString()}`)
  await expect(page).toHaveURL(/\/app\/account$/)

  await page.goto('/app/')
  await expect(page.getByTestId('demo-banner')).toBeVisible()
  await expect(page.getByText('Demo General Medicine Practice One').first()).toBeVisible()
  await capture(page, 'dashboard-seeded')

  await page.goto('/app/search')
  await expect(page.getByTestId('synthetic-banner')).toBeVisible()
  await expect(page.getByText('Demo General Medicine Practice One')).toBeVisible()
  await capture(page, 'search')

  await page.goto('/app/call-cards/new?any=1&market=at-vienna')
  await page.getByLabel('Requester full name').fill('Demo Requester')
  await page.getByLabel('Patient full name').fill('Demo Patient')
  await page.getByLabel('Reason for the call').fill('Demo appointment reason')
  await page.getByLabel('Call language').selectOption('de')
  await page.getByLabel('Describe what you want in your own words').fill('Haut Termin Demo')
  await page.getByRole('button', { name: 'Get suggestions' }).click()
  await expect(page.getByText('Reason: Demo appointment reason')).toBeVisible()
  await capture(page, 'call-card-assistant')
  await page.getByRole('button', { name: 'Apply' }).first().click()
  await page.getByRole('button', { name: 'Save draft' }).click()
  await expect(page).toHaveURL(/\/app\/call-cards\/[a-f0-9]{32}$/)
  await expect(page.getByText('Call consent and AI disclosure (provisional)').first()).toBeVisible()
  await expect(page.getByText('Health data consent (provisional)').first()).toBeVisible()
  await capture(page, 'call-card-consent')

  await page.getByLabel('I reviewed this call card revision.').check()
  await page.getByLabel('I am authorized to request this call.').check()
  await page.getByLabel(/I accept Call consent and AI disclosure \(provisional\)/).check()
  await page.getByLabel(/I accept Health data consent \(provisional\)/).check()
  await page.getByLabel(/I accept Call transcript consent \(provisional\)/).check()
  await page.getByRole('button', { name: 'Review and confirm' }).click()
  await expect(page).toHaveURL(/\/app\/requests\/[a-f0-9]{32}$/)
  await expect(page.getByText('Demo Dermatology Practice One').first()).toBeVisible()
  // Capture the running call as soon as the live transcript has its first utterance.
  await expect(page.getByText('Guten Tag, ich bin ein KI-Assistent. Dieser Anruf ist ein Demo-Anruf mit Demo-Daten.')).toBeVisible()
  await capture(page, 'request-live-transcript')
  await expect(page.getByText('Appointment booked').first()).toBeVisible()
  await expect(page.getByText(/DEMO-[A-Z0-9]+/).first()).toBeVisible()
  await expect(page.getByText('Demo Doctor').first()).toBeVisible()
  await capture(page, 'outcome-appointment')
})
