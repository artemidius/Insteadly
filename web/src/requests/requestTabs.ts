import type { CallRequest } from '../types'

export type RequestTab = 'upcoming' | 'done' | 'failed' | 'canceled'

export const REQUEST_TABS: RequestTab[] = ['upcoming', 'done', 'failed', 'canceled']

// requestTab partitions the existing request list. A completed request without an
// outcome (or with a booked outcome) is done; any other completed outcome is failed.
// done and failed stay disjoint so no row appears in both tabs.
export function requestTab(request: CallRequest): RequestTab {
  if (request.status === 'cancelled') return 'canceled'
  if (request.status === 'completed') {
    return request.outcome && request.outcome.kind !== 'booked' ? 'failed' : 'done'
  }
  return 'upcoming'
}

export function groupRequests(requests: CallRequest[]): Record<RequestTab, CallRequest[]> {
  const groups: Record<RequestTab, CallRequest[]> = {
    upcoming: [],
    done: [],
    failed: [],
    canceled: [],
  }
  for (const request of requests) {
    groups[requestTab(request)].push(request)
  }
  return groups
}
