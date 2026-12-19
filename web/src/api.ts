import type {
  ApiErrorBody,
  AssistantDraftResponse,
  CallCard,
  CallCardConfirmInput,
  CreditBalance,
  CreditLedgerResponse,
  CreditPurchase,
  CreditsCheckoutInput,
  CreditsCheckoutResponse,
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
    throw new ApiError(response.status, code, message)
  }
  return body as T
}

export const api = {
  async register(email: string, password: string): Promise<User> {
    const body = await request<{ user: User }>('/api/v1/auth/register', {
      method: 'POST',
      body: JSON.stringify({ email, password }),
    })
    return body.user
  },

  async login(email: string, password: string): Promise<User> {
    const body = await request<{ user: User }>('/api/v1/auth/login', {
      method: 'POST',
      body: JSON.stringify({ email, password }),
    })
    return body.user
  },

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
}
