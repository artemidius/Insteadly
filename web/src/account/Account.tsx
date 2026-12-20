import { useAuth } from '../auth/AuthProvider'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import { PageHeader } from '../shell/AppShell'
import { PhoneVerification } from './PhoneVerification'

export function Account() {
  const { user, config, logout } = useAuth()
  const { t, locale, locales, setLocale } = useI18n()
  const { navigate } = useRouter()

  if (!user || !config) return null

  const supportAvailable = config.operations?.support_intake !== false

  async function handleLogout() {
    try {
      await logout()
    } catch {
      // AuthProvider always clears the local session; navigate even on a network failure.
    }
    navigate('/app/sign-in', { replace: true })
  }

  return (
    <div className="app-page">
      <PageHeader
        title={t('account_title')}
        description={t('account_body')}
        actions={
          <button type="button" className="ds-button ds-button--secondary" onClick={() => void handleLogout()}>
            {t('account_logout')}
          </button>
        }
      />
      <div className="app-page__grid">
        <section className="ds-card" aria-labelledby="identity-heading">
          <h2 id="identity-heading" className="ds-card__title">
            {t('account_email')}
          </h2>
          <dl className="app-details">
            <dt>{t('account_email')}</dt>
            <dd>{user.email}</dd>
            <dt>{t('account_email_status')}</dt>
            <dd>
              {user.email_verified ? t('account_email_verified') : t('account_email_unverified')}
            </dd>
          </dl>
          {!user.email_verified && (
            <>
              <p className="muted">{t('account_email_unverified_hint')}</p>
              <p>
              <a
                className="ds-button ds-button--secondary"
                href="/app/verify-email"
                onClick={(event) => {
                  if (event.defaultPrevented || event.button !== 0) return
                  event.preventDefault()
                  navigate('/app/verify-email')
                }}
              >
                {t('account_email_verify_link')}
              </a>
              </p>
            </>
          )}
          {locales.length > 1 && (
            <div className="ds-field">
              <label className="ds-field__label" htmlFor="account-locale">
                {t('account_locale')}
              </label>
              <select
                id="account-locale"
                className="ds-select"
                value={locale}
                onChange={(event) => setLocale(event.target.value)}
              >
                {locales.map((option) => (
                  <option key={option.code} value={option.code}>
                    {option.code}
                  </option>
                ))}
              </select>
            </div>
          )}
        </section>

        <div className="ds-card">
          <PhoneVerification user={user} config={config} />
        </div>

        <section className="ds-card" aria-labelledby="support-link-heading">
          <h2 id="support-link-heading" className="ds-card__title">
            {t('support_requests_title')}
          </h2>
          {supportAvailable ? (
            <>
              <p className="muted">{t('support_requests_body')}</p>
              <a
                className="ds-button ds-button--secondary"
                href="/app/support-requests"
                onClick={(event) => {
                  if (event.defaultPrevented || event.button !== 0) return
                  event.preventDefault()
                  navigate('/app/support-requests')
                }}
              >
                {t('account_menu_support')}
              </a>
            </>
          ) : (
            <p className="muted">{t('support_unavailable')}</p>
          )}
        </section>

        <section className="ds-card" aria-labelledby="privacy-link-heading">
          <h2 id="privacy-link-heading" className="ds-card__title">
            {t('account_menu_privacy')}
          </h2>
          <p className="muted">{t('privacy_body')}</p>
          <a
            className="ds-button ds-button--secondary"
            href="/app/privacy"
            onClick={(event) => {
              if (event.defaultPrevented || event.button !== 0) return
              event.preventDefault()
              navigate('/app/privacy')
            }}
          >
            {t('account_menu_privacy')}
          </a>
        </section>
      </div>
    </div>
  )
}
