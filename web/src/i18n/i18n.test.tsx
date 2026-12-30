import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'

import type { ClientLocale } from '../types'
import { I18nProvider, reviewedCatalogs, useI18n } from './index'

function Probe() {
  const { t, locale, dir, setLocale } = useI18n()
  return (
    <div>
      <span data-testid="locale">{locale}</span>
      <span data-testid="dir">{dir}</span>
      <span data-testid="title">{t('sign_in_title')}</span>
      <span data-testid="other">{t('account_title')}</span>
      <button type="button" onClick={() => setLocale('en')}>
        english
      </button>
    </div>
  )
}

const en: ClientLocale = { code: 'en', dir: 'ltr', reviewed: true }

afterEach(() => {
  window.localStorage.clear()
  document.documentElement.lang = ''
  document.documentElement.dir = ''
})

describe('i18n', () => {
  it('publishes only the reviewed English catalog', () => {
    expect(Object.keys(reviewedCatalogs)).toEqual(['en'])
    expect(reviewedCatalogs.en.dir).toBe('ltr')
    expect(reviewedCatalogs.en.messages.sign_in_title).toBeTruthy()
  })

  it('defines the reviewed admin and suspended-account strings', () => {
    const messages = reviewedCatalogs.en.messages
    for (const key of [
      'account_menu_admin',
      'admin_title',
      'admin_tab_users',
      'admin_users_email',
      'admin_users_registered',
      'admin_users_calls',
      'admin_users_spent',
      'admin_users_role',
      'admin_users_status',
      'admin_action_promote',
      'admin_action_demote',
      'admin_action_suspend',
      'admin_action_unsuspend',
      'admin_confirm_suspend_title',
      'admin_users_empty',
      'admin_error',
      'admin_retry',
      'auth_account_suspended',
    ]) {
      expect(messages[key], key).toBeTruthy()
    }
  })

  it('ignores server locales without a compiled reviewed catalog', () => {
    window.localStorage.setItem('insteadly.locale.v1', 'de')
    render(
      <I18nProvider serverLocales={[en, { code: 'de', dir: 'ltr', reviewed: true }, { code: 'zz', dir: 'ltr', reviewed: false }]}>
        <Probe />
      </I18nProvider>,
    )
    expect(screen.getByTestId('locale')).toHaveTextContent('en')
    expect(screen.getByTestId('dir')).toHaveTextContent('ltr')
    expect(screen.getByTestId('title')).toHaveTextContent('Sign in')
  })

  it('applies a synthetic test-only RTL catalog and returns to the reviewed catalog', async () => {
    const catalogs = {
      ...reviewedCatalogs,
      ar: {
        dir: 'rtl' as const,
        messages: {
          sign_in_title: 'تسجيل الدخول',
        },
      },
    }
    const locales: ClientLocale[] = [en, { code: 'ar', dir: 'rtl', reviewed: true }]
    window.localStorage.setItem('insteadly.locale.v1', 'ar')
    render(
      <I18nProvider serverLocales={locales} catalogs={catalogs}>
        <Probe />
      </I18nProvider>,
    )
    expect(screen.getByTestId('locale')).toHaveTextContent('ar')
    expect(screen.getByTestId('dir')).toHaveTextContent('rtl')
    expect(screen.getByTestId('title')).toHaveTextContent('تسجيل الدخول')
    // A key not present in the synthetic catalog falls back to reviewed English.
    expect(screen.getByTestId('other')).toHaveTextContent('Account')
    await waitFor(() => expect(document.documentElement.dir).toBe('rtl'))
    expect(document.documentElement.lang).toBe('ar')
    fireEvent.click(screen.getByRole('button', { name: 'english' }))
    expect(screen.getByTestId('locale')).toHaveTextContent('en')
    await waitFor(() => expect(document.documentElement.dir).toBe('ltr'))
    expect(window.localStorage.getItem('insteadly.locale.v1')).toBe('en')
  })
})
