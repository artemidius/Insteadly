import { useCallback, useEffect, useState } from 'react'

import { api, errorMessage } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { useI18n } from '../i18n'
import { PageHeader } from '../shell/AppShell'
import type { AdminUserSummary } from '../types'
import { PromotionsTab } from './PromotionsTab'

type AdminAction = 'promote' | 'demote' | 'suspend' | 'unsuspend'

const actionLabels: Record<AdminAction, string> = {
  promote: 'admin_action_promote',
  demote: 'admin_action_demote',
  suspend: 'admin_action_suspend',
  unsuspend: 'admin_action_unsuspend',
}

const confirmTitles: Record<AdminAction, string> = {
  promote: 'admin_confirm_promote_title',
  demote: 'admin_confirm_demote_title',
  suspend: 'admin_confirm_suspend_title',
  unsuspend: 'admin_confirm_unsuspend_title',
}

const confirmBodies: Record<AdminAction, string> = {
  promote: 'admin_confirm_promote_body',
  demote: 'admin_confirm_demote_body',
  suspend: 'admin_confirm_suspend_body',
  unsuspend: 'admin_confirm_unsuspend_body',
}

function formatMoney(locale: string, minor: number, currency: string): string {
  try {
    return new Intl.NumberFormat(locale, { style: 'currency', currency }).format(minor / 100)
  } catch {
    return `${minor / 100} ${currency}`
  }
}

export function AdminPage() {
  const { user } = useAuth()
  const { t, locale, formatDateTime } = useI18n()
  const [users, setUsers] = useState<AdminUserSummary[]>([])
  const [cursorStack, setCursorStack] = useState<string[]>([''])
  const [nextCursor, setNextCursor] = useState('')
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [actionError, setActionError] = useState<string | null>(null)
  const [pending, setPending] = useState<{ action: AdminAction; target: AdminUserSummary } | null>(null)
  const [busy, setBusy] = useState(false)
  const [tab, setTab] = useState<'users' | 'promotions'>('users')
  const isAdmin = user?.role === 'admin'
  const cursor = cursorStack[cursorStack.length - 1] ?? ''

  const load = useCallback(
    async (next: string) => {
      setLoading(true)
      try {
        const response = await api.adminUsers(25, next)
        setUsers(response.users)
        setNextCursor(response.next_cursor)
        setError(null)
      } catch (err) {
        setError(errorMessage(err))
      } finally {
        setLoading(false)
      }
    },
    [],
  )

  useEffect(() => {
    if (!isAdmin) return
    void load(cursor)
  }, [cursor, isAdmin, load])

  if (!isAdmin) {
    return (
      <div className="app-page">
        <PageHeader title={t('admin_title')} />
        <div className="page-body">
          <div className="ds-state ds-state--error" role="alert">
            <p>{t('admin_forbidden_title')}</p>
            <p className="muted">{t('admin_forbidden_body')}</p>
          </div>
        </div>
      </div>
    )
  }

  async function runAction(action: AdminAction, target: AdminUserSummary) {
    setBusy(true)
    setActionError(null)
    try {
      if (action === 'promote') await api.adminPromote(target.id)
      else if (action === 'demote') await api.adminDemote(target.id)
      else if (action === 'suspend') await api.adminSuspend(target.id)
      else await api.adminUnsuspend(target.id)
      setPending(null)
      await load(cursor)
    } catch (err) {
      setActionError(errorMessage(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="app-page">
      <PageHeader title={t('admin_title')} />
      <div className="page-body">
        <div role="tablist" aria-label={t('admin_tabs_label')}>
          <button
            type="button"
            role="tab"
            id="admin-tab-users"
            aria-selected={tab === 'users'}
            aria-controls="admin-panel-users"
            className={`ds-button ${tab === 'users' ? 'ds-button--secondary' : 'ds-button--quiet'}`}
            onClick={() => setTab('users')}
          >
            {t('admin_tab_users')}
          </button>
          <button
            type="button"
            role="tab"
            id="admin-tab-promotions"
            aria-selected={tab === 'promotions'}
            aria-controls="admin-panel-promotions"
            className={`ds-button ${tab === 'promotions' ? 'ds-button--secondary' : 'ds-button--quiet'}`}
            onClick={() => setTab('promotions')}
          >
            {t('admin_tab_promotions')}
          </button>
        </div>
        {tab === 'users' ? (
          <div role="tabpanel" id="admin-panel-users" aria-labelledby="admin-tab-users">
            {actionError && (
          <p role="alert" className="error">
            {actionError}
          </p>
        )}
        {loading && (
          <div className="ds-state ds-state--loading" role="status">
            {t('admin_loading')}
          </div>
        )}
        {!loading && error && (
          <div className="ds-state ds-state--error" role="alert">
            <p>{t('admin_error')}</p>
            <p>{error}</p>
            <button type="button" className="ds-button ds-button--secondary" onClick={() => void load(cursor)}>
              {t('admin_retry')}
            </button>
          </div>
        )}
        {!loading && !error && users.length === 0 && (
          <div className="ds-state ds-state--empty">{t('admin_users_empty')}</div>
        )}
        {!loading && !error && users.length > 0 && (
          <>
            <div className="ds-table-wrap">
              <table className="ds-table">
                <thead>
                  <tr>
                    <th scope="col">{t('admin_users_email')}</th>
                    <th scope="col">{t('admin_users_registered')}</th>
                    <th scope="col">{t('admin_users_calls')}</th>
                    <th scope="col">{t('admin_users_spent')}</th>
                    <th scope="col">{t('admin_users_role')}</th>
                    <th scope="col">{t('admin_users_status')}</th>
                    <th scope="col">{t('admin_users_actions')}</th>
                  </tr>
                </thead>
                <tbody>
                  {users.map((row) => {
                    const self = row.id === user?.id
                    const spent =
                      row.money_spent.length > 0
                        ? row.money_spent
                            .map((money) => formatMoney(locale, money.amount_minor, money.currency))
                            .join(' · ')
                        : t('admin_users_spent_none')
                    return (
                      <tr key={row.id}>
                        <td>{row.email}</td>
                        <td>{formatDateTime(row.created_at)}</td>
                        <td>{row.calls_made}</td>
                        <td>{spent}</td>
                        <td>{t(row.role === 'admin' ? 'admin_role_admin' : 'admin_role_user')}</td>
                        <td>
                          <span className={`ds-badge ${row.suspended ? 'ds-badge--warning' : 'ds-badge--success'}`}>
                            {t(row.suspended ? 'admin_status_suspended' : 'admin_status_active')}
                          </span>
                        </td>
                        <td>
                          <div className="ds-actions">
                            {self && <span className="muted">{t('admin_self_hint')}</span>}
                            <button
                              type="button"
                              className="ds-button ds-button--secondary"
                              disabled={self || busy}
                              onClick={() => setPending({ action: row.role === 'admin' ? 'demote' : 'promote', target: row })}
                            >
                              {t(row.role === 'admin' ? 'admin_action_demote' : 'admin_action_promote')}
                            </button>
                            <button
                              type="button"
                              className="ds-button ds-button--secondary"
                              disabled={self || busy}
                              onClick={() => setPending({ action: row.suspended ? 'unsuspend' : 'suspend', target: row })}
                            >
                              {t(row.suspended ? 'admin_action_unsuspend' : 'admin_action_suspend')}
                            </button>
                          </div>
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
            <nav className="ds-actions" aria-label={t('admin_pagination_label')}>
              <button
                type="button"
                className="ds-button ds-button--secondary"
                disabled={cursorStack.length <= 1 || loading || busy}
                onClick={() => setCursorStack((stack) => stack.slice(0, -1))}
              >
                {t('admin_previous')}
              </button>
              <button
                type="button"
                className="ds-button ds-button--secondary"
                disabled={!nextCursor || loading || busy}
                onClick={() => setCursorStack((stack) => [...stack, nextCursor])}
              >
                {t('admin_next')}
              </button>
            </nav>
          </>
        )}
            {pending && (
              <div className="ds-dialog" role="dialog" aria-label={t(confirmTitles[pending.action])}>
                <h2 className="ds-dialog__title">{t(confirmTitles[pending.action])}</h2>
                <p>{t(confirmBodies[pending.action])}</p>
                <div className="ds-dialog__actions">
                  <button
                    type="button"
                    className="ds-button ds-button--primary"
                    disabled={busy}
                    onClick={() => void runAction(pending.action, pending.target)}
                  >
                    {busy ? t('admin_action_busy') : t(actionLabels[pending.action])}
                  </button>
                  <button
                    type="button"
                    className="ds-button ds-button--quiet"
                    disabled={busy}
                    onClick={() => setPending(null)}
                  >
                    {t('admin_cancel_button')}
                  </button>
                </div>
              </div>
            )}
          </div>
        ) : (
          <div role="tabpanel" id="admin-panel-promotions" aria-labelledby="admin-tab-promotions">
            <PromotionsTab />
          </div>
        )}
      </div>
    </div>
  )
}
