import type { Page, Route } from '@playwright/test'

const FIREBASE_PROJECT_ID = 'demo-insteadly'

export interface OobRequest {
  requestType: string
  email: string
  continueUrl: string
}

export interface FirebaseMock {
  verifyEmail: (email: string) => void
  oobRequests: OobRequest[]
}

interface E2EClaims {
  uid: string
  email: string
  email_verified: boolean
  provider: string
  auth_time: number
  iat: number
  exp: number
  nonce: string
  phone?: string
}

export function uidFor(email: string): string {
  return `e2e-uid-${Buffer.from(email).toString('hex')}`
}

function base64url(value: unknown): string {
  return Buffer.from(JSON.stringify(value)).toString('base64url')
}

function tokenFor(email: string, uid: string, emailVerified: boolean, phone?: string): string {
  const now = Math.floor(Date.now() / 1000)
  const claims: E2EClaims = {
    uid,
    email,
    email_verified: emailVerified,
    provider: 'password',
    auth_time: now,
    iat: now,
    exp: now + 3600,
    nonce: `${Date.now()}.${Math.random()}`,
    phone,
  }
  return `e2e.${base64url(claims)}`
}

function refreshTokenFor(email: string, uid: string): string {
  return `e2e-refresh.${base64url({ email, uid })}`
}

function parseClaims(token: string): E2EClaims | null {
  if (!token.startsWith('e2e.')) return null
  try {
    return JSON.parse(Buffer.from(token.slice(4), 'base64url').toString()) as E2EClaims
  } catch {
    return null
  }
}

function jsonHeaders(route: Route, origin: string): Record<string, string> {
  const requested = route.request().headers()['access-control-request-headers']
  return {
    'content-type': 'application/json',
    'access-control-allow-origin': origin,
    'access-control-allow-credentials': 'true',
    'access-control-allow-headers': requested || 'content-type',
    'access-control-allow-methods': 'POST, GET, OPTIONS',
  }
}

async function fulfillJSON(route: Route, origin: string, body: unknown, status = 200) {
  await route.fulfill({
    status,
    headers: jsonHeaders(route, origin),
    body: JSON.stringify(body),
  })
}

// Fake Firebase Auth network fixture. It intercepts only identitytoolkit/securetoken,
// issues opaque e2e-prefixed claims tokens understood by the test-only Go fixture and
// tracks per-email verification state so verification/reset flows can be asserted. No
// live Firebase/Google/Apple endpoint is contacted.
export async function installFirebaseMock(
  page: Page,
  origin: string,
): Promise<FirebaseMock> {
  const verified = new Map<string, boolean>()
  const phones = new Map<string, string>()
  const pendingPhoneSessions = new Map<string, string>()
  const oobRequests: OobRequest[] = []
  const tokenForUid = (email: string, uid: string, emailVerified: boolean) =>
    tokenFor(email, uid, emailVerified, phones.get(uid))
  const pendingPhone = (sessionInfo: string) => {
    const phone = pendingPhoneSessions.get(sessionInfo)
    if (!phone) throw new Error(`unknown e2e phone session ${sessionInfo}`)
    return phone
  }

  await page.route('https://identitytoolkit.googleapis.com/**', async (route) => {
    if (route.request().method() === 'OPTIONS') {
      await route.fulfill({ status: 204, headers: jsonHeaders(route, origin) })
      return
    }
    const url = new URL(route.request().url())
    const body = JSON.parse(route.request().postData() || '{}') as {
      email?: string
      idToken?: string
      requestType?: string
      continueUrl?: string
    }
    if (url.pathname.endsWith('/accounts:signInWithPassword') || url.pathname.endsWith('/accounts:signUp')) {
      const email = body.email || ''
      const uid = uidFor(email)
      const isSignUp = url.pathname.endsWith('/accounts:signUp')
      if (!verified.has(email)) verified.set(email, !isSignUp)
      const emailVerified = verified.get(email) ?? false
      await fulfillJSON(route, origin, {
        kind: isSignUp ? 'identitytoolkit#SignupNewUserResponse' : 'identitytoolkit#VerifyPasswordResponse',
        localId: uid,
        email,
        displayName: '',
        idToken: tokenForUid(email, uid, emailVerified),
        refreshToken: refreshTokenFor(email, uid),
        expiresIn: '3600',
        registered: !isSignUp,
      })
      return
    }
    if (url.pathname.endsWith('/accounts:lookup')) {
      const claims = parseClaims(body.idToken || '')
      if (!claims) {
        await fulfillJSON(route, origin, { error: { code: 400, message: 'INVALID_ID_TOKEN' } }, 400)
        return
      }
      const emailVerified = verified.has(claims.email) ? verified.get(claims.email) : claims.email_verified
      await fulfillJSON(route, origin, {
        users: [
          {
            localId: claims.uid,
            email: claims.email,
            emailVerified,
            phoneNumber: phones.get(claims.uid) ?? claims.phone,
            providerUserInfo: [
              { providerId: 'password', email: claims.email },
              ...(phones.get(claims.uid) || claims.phone
                ? [{ providerId: 'phone', phoneNumber: phones.get(claims.uid) ?? claims.phone }]
                : []),
            ],
          },
        ],
      })
      return
    }
    if (url.pathname.endsWith('/accounts:sendVerificationCode')) {
      const phoneNumber = String((body as { phoneNumber?: string }).phoneNumber || '')
      if (!phoneNumber) {
        await fulfillJSON(route, origin, { error: { code: 400, message: 'MISSING_PHONE_NUMBER' } }, 400)
        return
      }
      const sessionInfo = `e2e-phone-session-${Date.now()}-${Math.random()}`
      pendingPhoneSessions.set(sessionInfo, phoneNumber)
      await fulfillJSON(route, origin, { sessionInfo })
      return
    }
    if (url.pathname.endsWith('/accounts:signInWithPhoneNumber')) {
      const request = body as { idToken?: string; sessionInfo?: string; code?: string }
      const claims = parseClaims(request.idToken || '')
      const phoneNumber = request.sessionInfo ? pendingPhone(request.sessionInfo) : ''
      if (!claims || !phoneNumber || !request.code) {
        await fulfillJSON(route, origin, { error: { code: 400, message: 'INVALID_PHONE_VERIFICATION' } }, 400)
        return
      }
      phones.set(claims.uid, phoneNumber)
      const emailVerified = verified.get(claims.email) ?? claims.email_verified
      const idToken = tokenFor(claims.email, claims.uid, emailVerified, phoneNumber)
      await fulfillJSON(route, origin, {
        kind: 'identitytoolkit#VerifyPhoneNumberResponse',
        localId: claims.uid,
        email: claims.email,
        phoneNumber,
        idToken,
        refreshToken: refreshTokenFor(claims.email, claims.uid),
        expiresIn: '3600',
        providerId: 'phone',
      })
      return
    }
    if (url.pathname.endsWith('/accounts:sendOobCode')) {
      const email = body.email || parseClaims(body.idToken || '')?.email || ''
      if (body.requestType && email) {
        oobRequests.push({
          requestType: body.requestType,
          email,
          continueUrl: body.continueUrl || '',
        })
      }
      await fulfillJSON(route, origin, { email })
      return
    }
    if (url.pathname.endsWith('/v1/recaptchaParams')) {
      await fulfillJSON(route, origin, { recaptchaSiteKey: 'e2e-recaptcha-site-key' })
      return
    }
    await fulfillJSON(route, origin, { error: { code: 404, message: 'UNSUPPORTED_E2E_ENDPOINT' } }, 404)
  })

  await page.route('https://securetoken.googleapis.com/**', async (route) => {
    if (route.request().method() === 'OPTIONS') {
      await route.fulfill({ status: 204, headers: jsonHeaders(route, origin) })
      return
    }
    const params = new URLSearchParams(route.request().postData() || '')
    const refresh = params.get('refresh_token') || ''
    let email = ''
    let uid = ''
    try {
      const parsed = JSON.parse(Buffer.from(refresh.split('.')[1] || '', 'base64url').toString()) as {
        email: string
        uid: string
      }
      email = parsed.email
      uid = parsed.uid
    } catch {
      // The test intentionally fails closed if Firebase changes its refresh shape.
    }
    if (!email || !uid) {
      await fulfillJSON(route, origin, { error: { code: 400, message: 'INVALID_GRANT' } }, 400)
      return
    }
    const token = tokenForUid(email, uid, verified.get(email) ?? true)
    await fulfillJSON(route, origin, {
      access_token: token,
      expires_in: '3600',
      token_type: 'Bearer',
      refresh_token: refreshTokenFor(email, uid),
      id_token: token,
      user_id: uid,
      project_id: FIREBASE_PROJECT_ID,
    })
  })

  return {
    verifyEmail: (email: string) => {
      verified.set(email, true)
    },
    oobRequests,
  }
}
