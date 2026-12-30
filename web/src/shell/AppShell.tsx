import { useEffect, useRef, useState, type MouseEvent, type ReactNode } from 'react'

import { useAuth } from '../auth/AuthProvider'
import { useI18n } from '../i18n'
import { useRouter } from '../router'

interface NavItem {
  href: string
  labelKey: string
  callsOnly?: boolean
}

const navItems: NavItem[] = [
  { href: '/app/', labelKey: 'nav_overview' },
  { href: '/app/search', labelKey: 'nav_search', callsOnly: true },
  { href: '/app/call-cards', labelKey: 'nav_call_cards', callsOnly: true },
  { href: '/app/requests', labelKey: 'nav_requests', callsOnly: true },
  { href: '/app/credits', labelKey: 'nav_credits' },
  { href: '/app/appointments', labelKey: 'nav_appointments', callsOnly: true },
  { href: '/app/notifications', labelKey: 'nav_notifications' },
]

function isActive(path: string, href: string): boolean {
  if (href === '/app/') return path === '/app' || path === '/app/'
  return path === href || path === `${href}/` || path.startsWith(`${href}/`)
}

// AppShell is the single customer chrome: skip link, brand, primary navigation, account
// menu, Help link and the one <main id="main">. Staff support is deliberately absent.
export function AppShell({ children }: { children: ReactNode }) {
  const { user, logout, config } = useAuth()
  const { t, locale } = useI18n()
  const { path, navigate } = useRouter()
  const callsAvailable = config?.operations?.calls_available !== false
  const visibleNavItems = navItems.filter((item) => callsAvailable || !item.callsOnly)
  const [navOpen, setNavOpen] = useState(false)
  const [menuOpen, setMenuOpen] = useState(false)
  const navButtonRef = useRef<HTMLButtonElement>(null)
  const menuButtonRef = useRef<HTMLButtonElement>(null)
  const menuRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    setNavOpen(false)
    setMenuOpen(false)
  }, [path])

  useEffect(() => {
    if (!menuOpen) return
    function onKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        setMenuOpen(false)
        menuButtonRef.current?.focus()
      }
    }
    function onPointerDown(event: PointerEvent) {
      if (menuRef.current && !menuRef.current.contains(event.target as Node)) setMenuOpen(false)
    }
    document.addEventListener('keydown', onKeyDown)
    document.addEventListener('pointerdown', onPointerDown)
    return () => {
      document.removeEventListener('keydown', onKeyDown)
      document.removeEventListener('pointerdown', onPointerDown)
    }
  }, [menuOpen])

  useEffect(() => {
    if (!navOpen) return
    function onKeyDown(event: KeyboardEvent) {
      if (event.key === 'Escape') {
        setNavOpen(false)
        navButtonRef.current?.focus()
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [navOpen])

  function go(href: string, event: MouseEvent<HTMLAnchorElement>) {
    if (
      event.defaultPrevented ||
      event.button !== 0 ||
      event.metaKey ||
      event.ctrlKey ||
      event.shiftKey ||
      event.altKey
    ) {
      return
    }
    event.preventDefault()
    setNavOpen(false)
    setMenuOpen(false)
    navigate(href)
  }

  async function signOut() {
    setMenuOpen(false)
    try {
      await logout()
    } catch {
      // AuthProvider always clears the local session; land on sign-in even on failure.
    }
    navigate('/app/sign-in', { replace: true })
  }

  const publicHelp = `/${locale}/help`

  return (
    <div className="app-shell">
      <a className="skip-link" href="#main">
        {t('skip_to_content')}
      </a>
      <header className="app-shell__header">
        <div className="app-shell__bar">
          <a className="app-shell__brand" href="/app/" onClick={(event) => go('/app/', event)}>
            Insteadly
          </a>
          <button
            ref={navButtonRef}
            type="button"
            className="ds-button ds-button--quiet app-shell__nav-toggle"
            aria-expanded={navOpen}
            aria-controls="app-primary-nav"
            onClick={() => setNavOpen((open) => !open)}
          >
            {t('nav_menu')}
          </button>
          <nav
            id="app-primary-nav"
            className="ds-nav app-shell__nav"
            data-open={navOpen ? 'true' : 'false'}
            aria-label={t('nav_primary')}
          >
            <ul>
              {visibleNavItems.map((item) => (
                <li key={item.href}>
                  <a
                    className="ds-nav__link"
                    href={item.href}
                    aria-current={isActive(path, item.href) ? 'page' : undefined}
                    onClick={(event) => go(item.href, event)}
                  >
                    {t(item.labelKey)}
                  </a>
                </li>
              ))}
            </ul>
          </nav>
          <div className="app-shell__actions">
            <a className="ds-nav__link app-shell__help" href={publicHelp}>
              {t('nav_help')}
            </a>
            {user && (
              <div className="app-shell__account" ref={menuRef}>
                <button
                  ref={menuButtonRef}
                  type="button"
                  className="ds-button ds-button--secondary"
                  aria-haspopup="menu"
                  aria-expanded={menuOpen}
                  aria-controls="app-account-menu"
                  onClick={() => setMenuOpen((open) => !open)}
                >
                  {t('account_menu_button')}
                </button>
                {menuOpen && (
                  <div className="app-shell__menu ds-card" id="app-account-menu" role="menu">
                    <p className="app-shell__menu-email">{user.email}</p>
                    <a
                      className="app-shell__menu-item"
                      role="menuitem"
                      href="/app/account"
                      onClick={(event) => go('/app/account', event)}
                    >
                      {t('account_link')}
                    </a>
                    {user.role === 'admin' && (
                      <a
                        className="app-shell__menu-item"
                        role="menuitem"
                        href="/app/admin"
                        onClick={(event) => go('/app/admin', event)}
                      >
                        {t('account_menu_admin')}
                      </a>
                    )}
                    <a
                      className="app-shell__menu-item"
                      role="menuitem"
                      href="/app/privacy"
                      onClick={(event) => go('/app/privacy', event)}
                    >
                      {t('account_menu_privacy')}
                    </a>
                    <button
                      type="button"
                      className="ds-button ds-button--quiet app-shell__menu-item"
                      role="menuitem"
                      onClick={() => void signOut()}
                    >
                      {t('sign_out')}
                    </button>
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
        {user && !user.email_verified && (
          <div className="ds-notice ds-notice--warning app-shell__banner" role="note">
            <p>{t('verify_email_banner')}</p>
            <a href="/app/verify-email" onClick={(event) => go('/app/verify-email', event)}>
              {t('verify_email_banner_link')}
            </a>
          </div>
        )}
      </header>
      <main id="main" className="app-shell__main" tabIndex={-1}>
        {children}
      </main>
    </div>
  )
}

interface PageHeaderProps {
  title: string
  description?: string
  eyebrow?: string
  actions?: ReactNode
}

// Every customer page uses PageHeader for the single H1 and the route focus target.
export function PageHeader({ title, description, eyebrow, actions }: PageHeaderProps) {
  return (
    <header className="app-page-header">
      {eyebrow && <p className="ds-eyebrow">{eyebrow}</p>}
      <h1 className="app-page-header__title" data-route-heading tabIndex={-1}>
        {title}
      </h1>
      {description && <p className="app-page-header__description">{description}</p>}
      {actions && <div className="ds-actions app-page-header__actions">{actions}</div>}
    </header>
  )
}
