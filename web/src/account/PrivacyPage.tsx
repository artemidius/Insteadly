import { useEffect, useState } from 'react'

import { api, ApiError } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { ReauthPanel } from '../auth/ReauthPanel'
import { currentFirebaseUser, freshFirebaseIDToken, signOutFirebase } from '../auth/firebase'
import { flowErrorMessage } from '../auth/firebaseFlow'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import { PageHeader } from '../shell/AppShell'
import type { ConsentsResponse } from '../types'

const publicLegalPages = [
  { path: 'privacy', labelKey: 'legal_link_privacy' },
  { path: 'terms', labelKey: 'legal_link_terms' },
  { path: 'cookies', labelKey: 'legal_link_cookies' },
  { path: 'imprint', labelKey: 'legal_link_imprint' },
  { path: 'subprocessors', labelKey: 'legal_link_subprocessors' },
]

export function PrivacyPage() {
  const { user, config, setUser, refreshConfig } = useAuth()
  const { t, formatDate, formatDateTime, locale } = useI18n()
  const { navigate } = useRouter()
  const [consents, setConsents] = useState<ConsentsResponse | null>(null)
  const [consentsLoading, setConsentsLoading] = useState(true)
  const [consentsError, setConsentsError] = useState<string | null>(null)
  const [accepting, setAccepting] = useState(false)
  const [confirmDelete, setConfirmDelete] = useState(false)
  const [needsReauth, setNeedsReauth] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const [deleteError, setDeleteError] = useState<string | null>(null)
  const [confirmExport, setConfirmExport] = useState(false)
  const [exporting, setExporting] = useState(false)
  const [exportNeedsReauth, setExportNeedsReauth] = useState(false)
  const [exportError, setExportError] = useState<string | null>(null)

  useEffect(() => {
    let cancelled = false
    api
      .consents()
      .then((result) => {
        if (!cancelled) {
          setConsents(result)
          setConsentsError(null)
        }
      })
      .catch((err: unknown) => {
        if (!cancelled) {
          setConsentsError(
            err instanceof ApiError && err.code === 'legal_unavailable'
              ? t('account_legal_unavailable')
              : flowErrorMessage(err, t),
          )
        }
      })
      .finally(() => {
        if (!cancelled) setConsentsLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [t])

  if (!user || !config) return null

  const exportAvailable = config.operations?.account_export !== false
  const deletionAvailable = config.operations?.account_deletion !== false

  async function reloadConsents() {
    setConsentsLoading(true)
    setConsentsError(null)
    try {
      setConsents(await api.consents())
    } catch (err) {
      setConsentsError(
        err instanceof ApiError && err.code === 'legal_unavailable'
          ? t('account_legal_unavailable')
          : flowErrorMessage(err, t),
      )
    } finally {
      setConsentsLoading(false)
    }
  }

  async function acceptCurrent() {
    if (!consents) return
    setAccepting(true)
    setConsentsError(null)
    try {
      const updated = await api.acceptLegal(
        consents.current.map((document) => ({ document_id: document.document_id, version: document.version })),
      )
      setConsents(updated)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'consent_required') {
        await refreshConfig()
        await reloadConsents()
        return
      }
      setConsentsError(flowErrorMessage(err, t))
    } finally {
      setAccepting(false)
    }
  }

  async function attemptDelete() {
    setDeleting(true)
    setDeleteError(null)
    try {
      const firebaseUser = currentFirebaseUser()
      if (!firebaseUser) {
        setNeedsReauth(true)
        return
      }
      const token = await freshFirebaseIDToken(firebaseUser)
      await api.requestDeletion(token)
      setUser(null)
      await signOutFirebase().catch(() => undefined)
      navigate('/app/sign-in?deleted=1', { replace: true })
    } catch (err) {
      if (err instanceof ApiError && err.code === 'reauth_required') {
        setNeedsReauth(true)
        setDeleteError(t('account_delete_reauth'))
      } else if (err instanceof ApiError && err.code === 'identity_mismatch') {
        await signOutFirebase().catch(() => undefined)
        setNeedsReauth(true)
        setDeleteError(t('auth_identity_mismatch'))
      } else {
        setDeleteError(flowErrorMessage(err, t))
      }
    } finally {
      setDeleting(false)
    }
  }

  async function handleReauthenticated() {
    setNeedsReauth(false)
    await attemptDelete()
  }

  async function attemptExport() {
    setExporting(true)
    setExportError(null)
    try {
      const firebaseUser = currentFirebaseUser()
      if (!firebaseUser) {
        setExportNeedsReauth(true)
        return
      }
      const token = await freshFirebaseIDToken(firebaseUser)
      const blob = await api.exportAccountData(token)
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = url
      anchor.download = `insteadly-export-${new Date().toISOString().replace(/[:.]/g, '-')}.json`
      anchor.rel = 'noopener'
      anchor.click()
      URL.revokeObjectURL(url)
    } catch (err) {
      if (err instanceof ApiError && err.code === 'reauth_required') {
        setExportNeedsReauth(true)
        setExportError(t('account_export_reauth'))
      } else if (err instanceof ApiError && err.code === 'identity_mismatch') {
        await signOutFirebase().catch(() => undefined)
        setExportNeedsReauth(true)
        setExportError(t('auth_identity_mismatch'))
      } else {
        setExportError(flowErrorMessage(err, t))
      }
    } finally {
      setExporting(false)
    }
  }

  async function handleExportReauthenticated() {
    setExportNeedsReauth(false)
    await attemptExport()
  }

  return (
    <div className="app-page">
      <PageHeader title={t('privacy_title')} description={t('privacy_body')} />
      <div className="app-page__grid">
        <section className="ds-card" aria-labelledby="legal-heading">
          <h2 id="legal-heading" className="ds-card__title">
            {t('account_legal_title')}
          </h2>
          {consentsLoading ? (
            <p className="muted">{t('account_loading')}</p>
          ) : consentsError ? (
            <p className="auth-error" role="alert">
              {consentsError}
            </p>
          ) : consents ? (
            <>
              <p className="muted">
                {consents.up_to_date ? t('account_legal_up_to_date') : t('account_legal_stale')}
              </p>
              <h3>{t('account_legal_current')}</h3>
              <ul className="app-list">
                {consents.current.map((document) => (
                  <li key={`${document.document_id}-${document.version}`}>
                    {document.title} · {t('consent_version', { version: document.version })} ·{' '}
                    {t('consent_effective', { date: formatDate(document.effective_date) })}
                  </li>
                ))}
              </ul>
              <h3>{t('account_legal_accepted')}</h3>
              {consents.accepted.length === 0 ? (
                <p className="muted">{t('account_legal_none')}</p>
              ) : (
                <ul className="app-list">
                  {consents.accepted.map((record) => (
                    <li key={`${record.document_id}-${record.version}`}>
                      {record.document_id} · {t('consent_version', { version: record.version })} ·{' '}
                      {formatDateTime(record.accepted_at)}
                    </li>
                  ))}
                </ul>
              )}
              {!consents.up_to_date && (
                <button
                  type="button"
                  className="ds-button ds-button--primary"
                  onClick={acceptCurrent}
                  disabled={accepting}
                >
                  {accepting ? t('account_loading') : t('account_legal_accept')}
                </button>
              )}
            </>
          ) : null}
        </section>

        <section className="ds-card" aria-labelledby="public-legal-heading">
          <h2 id="public-legal-heading" className="ds-card__title">
            {t('privacy_legal_links_title')}
          </h2>
          <ul className="app-list">
            {publicLegalPages.map((page) => (
              <li key={page.path}>
                <a href={`/${locale}/legal/${page.path}`}>{t(page.labelKey)}</a>
              </li>
            ))}
          </ul>
        </section>

        <section className="ds-card" aria-labelledby="export-heading">
          <h2 id="export-heading" className="ds-card__title">
            {t('account_export_title')}
          </h2>
          {exportAvailable ? (
            <>
              <p>{t('account_export_body')}</p>
              <label className="check-label" htmlFor="export-confirm">
                <input
                  id="export-confirm"
                  type="checkbox"
                  checked={confirmExport}
                  onChange={(event) => setConfirmExport(event.target.checked)}
                  disabled={exporting}
                />
                {t('account_export_confirm')}
              </label>
              <button
                type="button"
                className="ds-button ds-button--primary"
                disabled={!confirmExport || exporting}
                onClick={() => void attemptExport()}
              >
                {exporting ? t('account_loading') : t('account_export_button')}
              </button>
              {exportNeedsReauth && (
                <ReauthPanel
                  email={user.email}
                  methods={config.auth.methods}
                  idPrefix="export-reauth"
                  onAuthenticated={handleExportReauthenticated}
                />
              )}
              {exportError && (
                <p className="auth-error" role="alert">
                  {exportError}
                </p>
              )}
            </>
          ) : (
            <p className="muted">{t('account_export_unavailable')}</p>
          )}
        </section>

        <section className="ds-card" aria-labelledby="delete-heading">
          <h2 id="delete-heading" className="ds-card__title">
            {t('account_delete_title')}
          </h2>
          {deletionAvailable ? (
            <>
              <p>{t('account_delete_body')}</p>
              <label className="check-label" htmlFor="delete-confirm">
                <input
                  id="delete-confirm"
                  type="checkbox"
                  checked={confirmDelete}
                  onChange={(event) => setConfirmDelete(event.target.checked)}
                  disabled={deleting}
                />
                {t('account_delete_confirm')}
              </label>
              <button
                type="button"
                className="ds-button ds-button--primary"
                disabled={!confirmDelete || deleting}
                onClick={() => void attemptDelete()}
              >
                {deleting ? t('account_loading') : t('account_delete_button')}
              </button>
              {needsReauth && (
                <ReauthPanel
                  email={user.email}
                  methods={config.auth.methods}
                  idPrefix="delete-reauth"
                  onAuthenticated={handleReauthenticated}
                />
              )}
              {deleteError && (
                <p className="auth-error" role="alert">
                  {deleteError}
                </p>
              )}
            </>
          ) : (
            <p className="muted">{t('account_deletion_unavailable')}</p>
          )}
        </section>
      </div>
    </div>
  )
}
