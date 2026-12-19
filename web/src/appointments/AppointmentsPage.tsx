import { useCallback, useEffect, useState } from 'react'

import { api, errorMessage } from '../api'
import { useAuth } from '../auth/AuthProvider'
import { useI18n } from '../i18n'
import { useRouter } from '../router'
import type { Appointment } from '../types'

export function AppointmentsPage() {
  const { t, formatDateTime } = useI18n()
  const { navigate } = useRouter()
  const { user } = useAuth()
  const [appointments, setAppointments] = useState<Appointment[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      setAppointments(await api.appointments())
    } catch (err) {
      setError(errorMessage(err))
    } finally {
      setLoading(false)
    }
  }, [])

  useEffect(() => {
    if (user?.phone_verified) void load()
    else setLoading(false)
  }, [load, user?.phone_verified])

  return (
    <div className="page">
      <header className="topbar">
        <div>
          <h1 data-route-heading>{t('appointments_title')}</h1>
          <p className="muted">{t('appointments_body')}</p>
        </div>
        <div className="account">
          <button type="button" className="link" onClick={() => navigate('/app/notifications')}>
            {t('nav_notifications')}
          </button>
          <button type="button" className="link" onClick={() => navigate('/app/')}>
            {t('back_to_app')}
          </button>
        </div>
      </header>
      {!user?.phone_verified ? (
        <main className="page-body">
          <h2>{t('phone_gate_title')}</h2>
          <p>{t('phone_gate_body')}</p>
          <button type="button" onClick={() => navigate('/app/account')}>
            {t('phone_gate_link')}
          </button>
        </main>
      ) : (
        <main className="page-body">
          {loading && <p>{t('loading')}</p>}
          {error && (
            <div>
              <p role="alert" className="error">
                {error}
              </p>
              <button type="button" onClick={() => void load()}>
                {t('try_again')}
              </button>
            </div>
          )}
          {!loading && !error && appointments.length === 0 && <p>{t('appointments_empty')}</p>}
          {appointments.length > 0 && (
            <ul className="result-list">
              {appointments.map((appointment) => (
                <li key={appointment.id} className="result-card">
                  <h2>{appointment.practice_name || t('appointments_practice')}</h2>
                  <dl>
                    {appointment.doctor_name && (
                      <>
                        <dt>{t('appointments_doctor')}</dt>
                        <dd>{appointment.doctor_name}</dd>
                      </>
                    )}
                    <dt>{t('appointments_starts')}</dt>
                    <dd>
                      <time dateTime={appointment.starts_at}>{formatDateTime(appointment.starts_at)}</time>
                    </dd>
                    <dt>{t('appointments_ends')}</dt>
                    <dd>
                      <time dateTime={appointment.ends_at}>{formatDateTime(appointment.ends_at)}</time>
                    </dd>
                    <dt>{t('appointments_timezone')}</dt>
                    <dd>{appointment.timezone}</dd>
                    <dt>{t('appointments_status')}</dt>
                    <dd>{appointment.status}</dd>
                  </dl>
                </li>
              ))}
            </ul>
          )}
        </main>
      )}
    </div>
  )
}
