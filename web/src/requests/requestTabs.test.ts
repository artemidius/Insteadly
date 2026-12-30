import { describe, expect, it } from 'vitest'

import type { CallRequest } from '../types'
import { REQUEST_TABS, groupRequests, requestTab } from './requestTabs'

function request(status: string, outcome: { kind: string } | null = null): CallRequest {
  return { id: `${status}-${outcome?.kind ?? 'none'}`, status, outcome } as CallRequest
}

describe('requestTabs', () => {
  it('keeps the fixed tab order', () => {
    expect(REQUEST_TABS).toEqual(['upcoming', 'done', 'failed', 'canceled'])
  })

  it('partitions every status and outcome without dropping rows', () => {
    expect(requestTab(request('confirmed'))).toBe('upcoming')
    expect(requestTab(request('needs_credits'))).toBe('upcoming')
    expect(requestTab(request('scheduled'))).toBe('upcoming')
    expect(requestTab(request('calling'))).toBe('upcoming')
    expect(requestTab(request('something_new'))).toBe('upcoming')
    expect(requestTab(request('cancelled'))).toBe('canceled')
    expect(requestTab(request('completed'))).toBe('done')
    expect(requestTab(request('completed', { kind: 'booked' }))).toBe('done')
    expect(requestTab(request('completed', { kind: 'callback_needed' }))).toBe('failed')
    expect(requestTab(request('completed', { kind: 'failed' }))).toBe('failed')
    expect(requestTab(request('completed', { kind: 'aborted' }))).toBe('failed')
  })

  it('groups preserving server order', () => {
    const requests = [
      request('confirmed'),
      request('completed', { kind: 'booked' }),
      request('completed', { kind: 'callback_needed' }),
      request('cancelled'),
      request('calling'),
      request('completed', { kind: 'failed' }),
    ]
    const groups = groupRequests(requests)
    expect(groups.upcoming.map((r) => r.id)).toEqual(['confirmed-none', 'calling-none'])
    expect(groups.done.map((r) => r.id)).toEqual(['completed-booked'])
    expect(groups.failed.map((r) => r.id)).toEqual(['completed-callback_needed', 'completed-failed'])
    expect(groups.canceled.map((r) => r.id)).toEqual(['cancelled-none'])
  })
})
