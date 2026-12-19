import type { ReactNode } from 'react'

import { useI18n } from '../i18n'

interface AuthLayoutProps {
  title: string
  description?: string
  children: ReactNode
}

// Auth and consent screens use the shared design-system card and never render the
// authenticated app shell. The layout owns the single H1 and the main landmark.
export function AuthLayout({ title, description, children }: AuthLayoutProps) {
  const { t, locale } = useI18n()
  const publicHome = `/${locale}/`
  return (
    <div className="auth-page">
      <a className="skip-link" href="#main">
        {t('skip_to_content')}
      </a>
      <header className="auth-header">
        <a className="auth-brand" href={publicHome}>
          Insteadly
        </a>
        <a className="ds-button ds-button--quiet" href={publicHome}>
          {t('auth_back_to_public')}
        </a>
      </header>
      <main id="main" className="auth-main" tabIndex={-1}>
        <section className="ds-card auth-card">
          <h1 className="auth-title" data-route-heading tabIndex={-1}>
            {title}
          </h1>
          {description && <p className="auth-description">{description}</p>}
          {children}
        </section>
      </main>
    </div>
  )
}
