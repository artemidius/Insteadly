import type { CallRequestOutcome } from '../types'

type Translate = (key: string) => string

export function requestStatusLabel(t: Translate, status: string): string {
  const known: Record<string, string> = {
    confirmed: 'request_status_confirmed',
    needs_credits: 'request_status_needs_credits',
    scheduled: 'request_status_scheduled',
    calling: 'request_status_calling',
    completed: 'request_status_completed',
    cancelled: 'request_status_cancelled',
  }
  const key = known[status]
  return key ? t(key) : status
}

export function attemptStatusLabel(t: Translate, status: string): string {
  const key = `request_attempt_status_${status}`
  const label = t(key)
  return label === key ? status : label
}

export function outcomeLabel(t: Translate, outcome: CallRequestOutcome): string {
  switch (outcome.kind) {
    case 'booked':
      return t('outcome_booked')
    case 'callback_needed':
      return t('outcome_callback_needed')
    case 'failed':
      return t('outcome_failed')
    case 'aborted':
      return t('outcome_aborted')
    default:
      return outcome.kind
  }
}

export function abortSourceLabel(t: Translate, source?: string): string {
  switch (source) {
    case 'consumer':
      return t('abort_consumer')
    case 'practice':
      return t('abort_practice')
    case 'agent':
      return t('abort_agent')
    case 'system':
      return t('abort_system')
    case 'operator':
      return t('abort_operator')
    case 'runner_shutdown':
      return t('abort_runner_shutdown')
    case 'kill_switch':
      return t('abort_kill_switch')
    default:
      return t('abort_unknown')
  }
}

export function safeFailReason(reason?: string): string {
  if (!reason) return '—'
  return reason.replaceAll('_', ' ')
}
