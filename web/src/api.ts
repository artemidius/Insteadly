import type {
  ApiErrorBody,
  AdminUsersResponse,
  PromoCode,
  PromoCodeCreateInput,
  PromoCodesResponse,
  AssistantDraftResponse,
  CallCard,
  CallCardConfirmInput,
  CreditBalance,
  CreditLedgerResponse,
  CreditPurchase,
  CreditWithdrawalRequest,
  CreditsCheckoutInput,
  CreditsCheckoutResponse,
  CreditsPromoRedeemInput,
  CreditsPromoRedeemResponse,
  CreditsPacksResponse,
  CallCardFields,
  CallCardRequirements,
  CallRequest,
  CallRequestTranscript,
  Appointment,
  CheckoutResponse,
  ConsentsResponse,
  DirectorySearchInput,
  DirectorySearchResponse,
  LegalDocumentVersion,
  Order,
  OrderCreateInput,
  Practice,
  PublicClientConfig,
  PublicMarket,
  User,
  NotificationPage,
  NotificationPreferences,
  NotificationPreferenceUpdate,
  SupportAuditEvent,
  SupportCallRequest,
  SupportLot,
  SupportMe,
  SupportNotice,
  SupportPurchase,
  SupportRequestCategory,
  SupportRequestMessage,
  SupportRequestMetadata,
  SupportRequestRecord,
  SupportRequestStatus,
  SupportSegment,
} from './types'

// ApiError carries the stable error-envelope code so the UI can branch on it without
// parsing messages.
export class ApiError extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

export function errorMessage(error: unknown): string {
  if (error instanceof ApiError) return error.message
  if (error instanceof Error) return error.message
  return 'Something went wrong'
}

let unauthorizedHandler: (() => void) | null = null

// onUnauthorized registers the AuthProvider listener for a genuine 401 "unauthorized"
// session expiry. Reauth-required and invalid-identity responses are not session expiry.
export function onUnauthorized(handler: (() => void) | null): void {
  unauthorizedHandler = handler
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const headers = new Headers(init.headers)
  if (init.body !== undefined && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json')
  }
  // The session is an HttpOnly cookie; credentials:'include' also works through the
  // Vite dev proxy and a same-origin production deployment.
  const response = await fetch(path, { credentials: 'include', ...init, headers })
  if (response.status === 204) {
    return undefined as T
  }
  const text = await response.text()
  let body: unknown
  if (text) {
    try {
      body = JSON.parse(text)
    } catch {
      body = text
    }
  }
  if (!response.ok) {
    const envelope = body as Partial<ApiErrorBody> | undefined
    const code = envelope?.error?.code ?? 'http_error'
    const message = envelope?.error?.message ?? `request failed with status ${response.status}`
    if (response.status === 401 && code === 'unauthorized') unauthorizedHandler?.()
    throw new ApiError(response.status, code, message)
  }
  return body as T
}

export const api = {
  logout(): Promise<void> {
    return request<void>('/api/v1/auth/logout', { method: 'POST' })
  },

  async me(): Promise<User> {
    const body = await request<{ user: User }>('/api/v1/auth/me')
    return body.user
  },

  publicClientConfig(): Promise<PublicClientConfig> {
    return request<PublicClientConfig>('/api/v1/public/client-config')
  },

  async firebaseExchange(
    idToken: string,
    acceptedLegal: Array<Pick<LegalDocumentVersion, 'document_id' | 'version'>> = [],
  ): Promise<{ user: User; created: boolean }> {
    return request<{ user: User; created: boolean }>('/api/v1/auth/firebase/exchange', {
      method: 'POST',
      body: JSON.stringify({
        id_token: idToken,
        accepted_legal: acceptedLegal.map((document) => ({
          document_id: document.document_id,
          version: document.version,
        })),
      }),
    })
  },

  async identitySync(idToken: string): Promise<User> {
    const body = await request<{ user: User }>('/api/v1/account/identity-sync', {
      method: 'POST',
      body: JSON.stringify({ id_token: idToken }),
    })
    return body.user
  },

  consents(): Promise<ConsentsResponse> {
    return request<ConsentsResponse>('/api/v1/account/consents')
  },

  acceptLegal(accepted: Array<Pick<LegalDocumentVersion, 'document_id' | 'version'>>): Promise<ConsentsResponse> {
    return request<ConsentsResponse>('/api/v1/account/legal-acceptances', {
      method: 'POST',
      body: JSON.stringify({
        accepted_legal: accepted.map((document) => ({
          document_id: document.document_id,
          version: document.version,
        })),
      }),
    })
  },

  requestDeletion(idToken: string): Promise<void> {
    return request<void>('/api/v1/account/deletion-requests', {
      method: 'POST',
      body: JSON.stringify({ confirm: true, id_token: idToken }),
    })
  },

  // Synchronous owner data export. The response body is returned as a blob and never
  // stored by the app (no localStorage/analytics).
  async exportAccountData(idToken: string): Promise<Blob> {
    const response = await fetch('/api/v1/account/exports', {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ confirm: true, id_token: idToken }),
    })
    if (!response.ok) {
      let code = 'http_error'
      let message = `request failed with status ${response.status}`
      try {
        const body = (await response.json()) as Partial<ApiErrorBody>
        code = body?.error?.code ?? code
        message = body?.error?.message ?? message
      } catch {
        // keep the safe fallback message
      }
      throw new ApiError(response.status, code, message)
    }
    return response.blob()
  },

  adminUsers(limit = 25, cursor = ''): Promise<AdminUsersResponse> {
    const params = new URLSearchParams({ limit: String(limit) })
    if (cursor) params.set('cursor', cursor)
    return request<AdminUsersResponse>(`/api/v1/admin/users?${params.toString()}`)
  },

  adminPromote(id: string): Promise<void> {
    return request<void>(`/api/v1/admin/users/${encodeURIComponent(id)}/promote`, { method: 'POST' })
  },

  adminDemote(id: string): Promise<void> {
    return request<void>(`/api/v1/admin/users/${encodeURIComponent(id)}/demote`, { method: 'POST' })
  },

  adminSuspend(id: string): Promise<void> {
    return request<void>(`/api/v1/admin/users/${encodeURIComponent(id)}/suspend`, { method: 'POST' })
  },

  adminUnsuspend(id: string): Promise<void> {
    return request<void>(`/api/v1/admin/users/${encodeURIComponent(id)}/unsuspend`, { method: 'POST' })
  },

  adminPromotions(limit = 25, cursor = ''): Promise<PromoCodesResponse> {
    const params = new URLSearchParams({ limit: String(limit) })
    if (cursor) params.set('cursor', cursor)
    return request<PromoCodesResponse>(`/api/v1/admin/promotions?${params.toString()}`)
  },

  adminCreatePromotion(input: PromoCodeCreateInput): Promise<PromoCode> {
    return request<PromoCode>('/api/v1/admin/promotions', {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },

  listOrders(): Promise<Order[]> {
    return request<Order[]>('/api/v1/orders')
  },

  getOrder(id: string): Promise<Order> {
    return request<Order>(`/api/v1/orders/${encodeURIComponent(id)}`)
  },

  createOrder(input: OrderCreateInput): Promise<Order> {
    return request<Order>('/api/v1/orders', {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },

  checkout(id: string): Promise<CheckoutResponse> {
    return request<CheckoutResponse>(`/api/v1/orders/${encodeURIComponent(id)}/checkout`, {
      method: 'POST',
    })
  },

  eventsURL(id: string): string {
    return `/api/v1/orders/${encodeURIComponent(id)}/events`
  },

  // --- Stage 3A ---

  async publicMarkets(): Promise<PublicMarket[]> {
    const body = await request<{ markets: PublicMarket[] }>('/api/v1/public/markets')
    return body.markets ?? []
  },

  directorySearch(input: DirectorySearchInput): Promise<DirectorySearchResponse> {
    return request<DirectorySearchResponse>('/api/v1/directory/search', {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },

  getPractice(id: string): Promise<Practice> {
    return request<Practice>(`/api/v1/directory/practices/${encodeURIComponent(id)}`)
  },

  callCardRequirements(locale: string): Promise<CallCardRequirements> {
    return request<CallCardRequirements>(`/api/v1/call-cards/requirements?locale=${encodeURIComponent(locale)}`)
  },

  listCallCards(): Promise<CallCard[]> {
    return request<CallCard[]>('/api/v1/call-cards')
  },

  getCallCard(id: string): Promise<CallCard> {
    return request<CallCard>(`/api/v1/call-cards/${encodeURIComponent(id)}`)
  },

  createCallCard(input: CallCardFields): Promise<CallCard> {
    return request<CallCard>('/api/v1/call-cards', {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },

  updateCallCard(id: string, expectedRevision: number, input: CallCardFields): Promise<CallCard> {
    return request<CallCard>(`/api/v1/call-cards/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify({ expected_revision: expectedRevision, ...input }),
    })
  },

  confirmCallCard(id: string, input: CallCardConfirmInput): Promise<{ call_request: CallRequest; call_card: CallCard }> {
    return request<{ call_request: CallRequest; call_card: CallCard }>(
      `/api/v1/call-cards/${encodeURIComponent(id)}/confirm`,
      { method: 'POST', body: JSON.stringify(input) },
    )
  },

  assistantDraft(input: {
    locale: string
    market_id: string
    message: string
    draft: CallCardFields
  }): Promise<AssistantDraftResponse> {
    return request<AssistantDraftResponse>('/api/v1/intake/assistant/drafts', {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },

  listCallRequests(): Promise<CallRequest[]> {
    return request<CallRequest[]>('/api/v1/call-requests')
  },

  getCallRequest(id: string): Promise<CallRequest> {
    return request<CallRequest>(`/api/v1/call-requests/${encodeURIComponent(id)}`)
  },

  cancelCallRequest(id: string): Promise<CallRequest> {
    return request<CallRequest>(`/api/v1/call-requests/${encodeURIComponent(id)}/cancel`, {
      method: 'POST',
      body: JSON.stringify({}),
    })
  },

  callRequestEventsURL(id: string): string {
    return `/api/v1/call-requests/${encodeURIComponent(id)}/events`
  },

  getCallRequestTranscript(id: string): Promise<CallRequestTranscript> {
    return request<CallRequestTranscript>(
      `/api/v1/call-requests/${encodeURIComponent(id)}/transcript`,
    )
  },

  callRequestTranscriptStreamURL(id: string): string {
    return `/api/v1/call-requests/${encodeURIComponent(id)}/transcript/stream`
  },

  appointments(): Promise<Appointment[]> {
    return request<Appointment[]>('/api/v1/appointments')
  },

  appointment(id: string): Promise<Appointment> {
    return request<Appointment>(`/api/v1/appointments/${encodeURIComponent(id)}`)
  },

  async notifications(limit = 50, cursor = ''): Promise<NotificationPage> {
    const params = new URLSearchParams({ limit: String(limit) })
    if (cursor) params.set('cursor', cursor)
    return request<NotificationPage>(`/api/v1/notifications?${params.toString()}`)
  },

  markNotificationRead(id: string): Promise<void> {
    return request<void>(`/api/v1/notifications/${encodeURIComponent(id)}/read`, { method: 'POST' })
  },

  notificationPreferences(): Promise<NotificationPreferences> {
    return request<NotificationPreferences>('/api/v1/account/notification-preferences')
  },

  updateNotificationPreferences(input: NotificationPreferenceUpdate): Promise<NotificationPreferences> {
    return request<NotificationPreferences>('/api/v1/account/notification-preferences', {
      method: 'PUT',
      body: JSON.stringify(input),
    })
  },

  supportMe(): Promise<SupportMe> {
    return request<SupportMe>('/api/v1/support/me')
  },

  async supportGrants(): Promise<SupportMe['grants']> {
    const body = await request<{ grants: SupportMe['grants'] }>('/api/v1/support/grants')
    return body.grants
  },

  supportCallRequest(id: string): Promise<SupportCallRequest> {
    return request<SupportCallRequest>(`/api/v1/support/call-requests/${encodeURIComponent(id)}`)
  },

  async supportCallRequestTranscript(id: string): Promise<SupportSegment[]> {
    const body = await request<{ segments: SupportSegment[] }>(
      `/api/v1/support/call-requests/${encodeURIComponent(id)}/transcript`,
    )
    return body.segments
  },

  supportPurchase(id: string): Promise<SupportPurchase> {
    return request<SupportPurchase>(`/api/v1/support/purchases/${encodeURIComponent(id)}`)
  },

  async supportCreditLot(id: string): Promise<{ lot: SupportLot; ledger: SupportPurchase['ledger'] }> {
    return request<{ lot: SupportLot; ledger: SupportPurchase['ledger'] }>(
      `/api/v1/support/credit-lots/${encodeURIComponent(id)}`,
    )
  },

  async supportAudit(cursor = '', limit = 50): Promise<{ events: SupportAuditEvent[]; next_cursor?: string }> {
    const params = new URLSearchParams({ limit: String(limit) })
    if (cursor) params.set('cursor', cursor)
    return request<{ events: SupportAuditEvent[]; next_cursor?: string }>(`/api/v1/support/audit?${params.toString()}`)
  },

  async supportRequests(): Promise<{ requests: SupportRequestRecord[]; notice?: SupportNotice }> {
    return request<{ requests: SupportRequestRecord[]; notice?: SupportNotice }>('/api/v1/support/requests')
  },

  submitSupportRequest(input: {
    category: SupportRequestCategory
    message: string
    idempotency_key: string
  }): Promise<SupportRequestRecord> {
    return request<SupportRequestRecord>('/api/v1/support/requests', {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },

  async supportQueue(cursor = '', limit = 50): Promise<{ requests: SupportRequestMetadata[]; next_cursor?: string }> {
    const params = new URLSearchParams({ limit: String(limit) })
    if (cursor) params.set('cursor', cursor)
    return request<{ requests: SupportRequestMetadata[]; next_cursor?: string }>(
      `/api/v1/support/queue?${params.toString()}`,
    )
  },

  supportQueueRequest(id: string): Promise<SupportRequestMetadata> {
    return request<SupportRequestMetadata>(`/api/v1/support/queue/${encodeURIComponent(id)}`)
  },

  supportQueueMessage(id: string): Promise<SupportRequestMessage> {
    return request<SupportRequestMessage>(`/api/v1/support/queue/${encodeURIComponent(id)}/message`)
  },

  supportQueueStatus(
    id: string,
    input: { status: SupportRequestStatus; reason_code: string },
  ): Promise<SupportRequestMetadata> {
    return request<SupportRequestMetadata>(`/api/v1/support/queue/${encodeURIComponent(id)}/status`, {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },

  // --- Stage 3B ---

  creditsPacks(marketID: string): Promise<CreditsPacksResponse> {
    return request<CreditsPacksResponse>(`/api/v1/credits/packs?market_id=${encodeURIComponent(marketID)}`)
  },

  creditsCheckout(input: CreditsCheckoutInput): Promise<CreditsCheckoutResponse> {
    return request<CreditsCheckoutResponse>('/api/v1/credits/checkout', {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },

  creditsRedeemPromo(input: CreditsPromoRedeemInput): Promise<CreditsPromoRedeemResponse> {
    return request<CreditsPromoRedeemResponse>('/api/v1/credits/promo', {
      method: 'POST',
      body: JSON.stringify(input),
    })
  },

  creditBalance(): Promise<CreditBalance> {
    return request<CreditBalance>('/api/v1/credits/balance')
  },

  creditLedger(cursor = ''): Promise<CreditLedgerResponse> {
    const query = cursor ? `?cursor=${encodeURIComponent(cursor)}` : ''
    return request<CreditLedgerResponse>(`/api/v1/credits/ledger${query}`)
  },

  creditPurchases(): Promise<CreditPurchase[]> {
    return request<CreditPurchase[]>('/api/v1/credits/purchases')
  },

  creditPurchase(id: string): Promise<CreditPurchase> {
    return request<CreditPurchase>(`/api/v1/credits/purchases/${encodeURIComponent(id)}`)
  },

  creditWithdrawals(): Promise<CreditWithdrawalRequest[]> {
    return request<CreditWithdrawalRequest[]>('/api/v1/credits/withdrawal-requests')
  },

  requestCreditWithdrawal(
    purchaseID: string,
    idToken: string,
    idempotencyKey: string,
  ): Promise<CreditWithdrawalRequest> {
    return request<CreditWithdrawalRequest>(
      `/api/v1/credits/purchases/${encodeURIComponent(purchaseID)}/withdrawal-requests`,
      {
        method: 'POST',
        body: JSON.stringify({ id_token: idToken, idempotency_key: idempotencyKey }),
      },
    )
  },
}
