import { initializeApp, type FirebaseApp } from 'firebase/app'
import {
  GoogleAuthProvider,
  OAuthProvider,
  RecaptchaVerifier,
  browserPopupRedirectResolver,
  connectAuthEmulator,
  createUserWithEmailAndPassword,
  deleteUser,
  getIdToken,
  initializeAuth,
  inMemoryPersistence,
  linkWithPhoneNumber,
  reload,
  sendEmailVerification,
  sendPasswordResetEmail,
  signInWithEmailAndPassword,
  signInWithPopup,
  signOut,
  type Auth,
  type ConfirmationResult,
  type User as FirebaseUser,
} from 'firebase/auth'

import type { FirebaseClientConfig } from '../types'

let firebaseApp: FirebaseApp | null = null
let firebaseAuth: Auth | null = null

// initializeFirebase lazily builds the one Auth instance with in-memory persistence and the
// browser popup/redirect resolver required by signInWithPopup. The app session is the
// HttpOnly cookie; Firebase refresh/ID tokens are never persisted.
export function initializeFirebase(config: FirebaseClientConfig): Auth {
  if (firebaseAuth) return firebaseAuth
  firebaseApp = initializeApp(
    {
      apiKey: config.api_key,
      authDomain: config.auth_domain,
      projectId: config.project_id,
      appId: config.app_id,
    },
    'insteadly-auth',
  )
  firebaseAuth = initializeAuth(firebaseApp, {
    persistence: inMemoryPersistence,
    popupRedirectResolver: browserPopupRedirectResolver,
  })
  if (config.emulator_host) {
    connectAuthEmulator(firebaseAuth, `http://${config.emulator_host}`, { disableWarnings: true })
  }
  return firebaseAuth
}

export function firebaseAuthInstance(): Auth | null {
  return firebaseAuth
}

export function currentFirebaseUser(): FirebaseUser | null {
  return firebaseAuth?.currentUser ?? null
}

export async function signInEmailPassword(email: string, password: string): Promise<FirebaseUser> {
  if (!firebaseAuth) throw new Error('firebase is not initialized')
  const credential = await signInWithEmailAndPassword(firebaseAuth, email, password)
  return credential.user
}

export async function createEmailPassword(email: string, password: string): Promise<FirebaseUser> {
  if (!firebaseAuth) throw new Error('firebase is not initialized')
  const credential = await createUserWithEmailAndPassword(firebaseAuth, email, password)
  return credential.user
}

export async function signInProvider(method: 'google' | 'apple'): Promise<FirebaseUser> {
  if (!firebaseAuth) throw new Error('firebase is not initialized')
  let provider
  if (method === 'google') {
    provider = new GoogleAuthProvider()
  } else {
    provider = new OAuthProvider('apple.com')
    provider.addScope('email')
    provider.addScope('name')
  }
  const credential = await signInWithPopup(firebaseAuth, provider)
  return credential.user
}

export async function freshFirebaseIDToken(user?: FirebaseUser | null): Promise<string> {
  const target = user ?? firebaseAuth?.currentUser ?? null
  if (!target) throw new Error('firebase user is not signed in')
  return getIdToken(target, true)
}

export async function sendEmailVerificationFor(user: FirebaseUser, continueUrl: string): Promise<void> {
  await sendEmailVerification(user, { url: continueUrl, handleCodeInApp: false })
}

export async function sendPasswordResetFor(email: string, continueUrl: string): Promise<void> {
  if (!firebaseAuth) throw new Error('firebase is not initialized')
  await sendPasswordResetEmail(firebaseAuth, email, { url: continueUrl, handleCodeInApp: false })
}

export async function reloadFirebaseUser(user: FirebaseUser): Promise<void> {
  await reload(user)
}

export async function signOutFirebase(): Promise<void> {
  if (!firebaseAuth) return
  if (firebaseAuth.currentUser) {
    await signOut(firebaseAuth)
  }
}

export async function deleteCurrentFirebaseUser(): Promise<void> {
  if (!firebaseAuth?.currentUser) return
  await deleteUser(firebaseAuth.currentUser)
}

export function createRecaptchaVerifier(containerId: string): RecaptchaVerifier {
  if (!firebaseAuth) throw new Error('firebase is not initialized')
  return new RecaptchaVerifier(firebaseAuth, containerId, { size: 'invisible' })
}

export async function sendPhoneLinkCode(
  user: FirebaseUser,
  phoneNumber: string,
  verifier: RecaptchaVerifier,
): Promise<ConfirmationResult> {
  return linkWithPhoneNumber(user, phoneNumber, verifier)
}

export async function confirmPhoneLinkCode(confirmation: ConfirmationResult, code: string): Promise<void> {
  await confirmation.confirm(code)
}

const safeMessages: Record<string, string> = {
  'auth/invalid-credential': 'The email or password is not valid.',
  'auth/invalid-email': 'The email or password is not valid.',
  'auth/user-not-found': 'The email or password is not valid.',
  'auth/wrong-password': 'The email or password is not valid.',
  'auth/email-already-in-use': 'An account with this email already exists.',
  'auth/popup-closed-by-user': 'The sign-in popup was closed before it completed.',
  'auth/cancelled-popup-request': 'The sign-in popup was closed before it completed.',
  'auth/popup-blocked': 'The sign-in popup was blocked. Allow popups for this site and try again.',
  'auth/unauthorized-domain': 'This site is not authorized for sign-in. Contact support.',
  'auth/account-exists-with-different-credential':
    'An account with this email already exists using a different sign-in method.',
  'auth/operation-not-allowed': 'This sign-in method is not enabled.',
  'auth/too-many-requests': 'Too many attempts. Try again later.',
  'auth/quota-exceeded': 'Phone verification is temporarily unavailable.',
  'auth/invalid-phone-number': 'Use a phone number in international E.164 format, starting with +.',
  'auth/missing-phone-number': 'Enter a phone number in international E.164 format.',
  'auth/captcha-check-failed': 'The verification check failed. Try again.',
  'auth/network-request-failed': 'The service could not be reached. Try again.',
  'auth/billing-not-enabled':
    'Phone verification is unavailable: the SMS provider reports BILLING_NOT_ENABLED (SMS billing is not enabled for this deployment).',
}

const appleConfigCodes = new Set([
  'auth/operation-not-allowed',
  'auth/invalid-oauth-provider',
  'auth/unsupported-provider',
])

export function firebaseErrorCode(error: unknown): string {
  if (typeof error === 'object' && error !== null && 'code' in error) {
    return String((error as { code?: unknown }).code ?? '')
  }
  return ''
}

function safeErrorText(error: unknown): string {
  if (error instanceof Error) return error.message
  if (typeof error === 'object' && error !== null && 'message' in error) {
    return String((error as { message?: unknown }).message ?? '')
  }
  return ''
}

// firebaseErrorMessage maps provider errors to reviewed English messages without echoing
// SDK internals, tokens, UIDs or phone numbers. Apple provider configuration failures get
// a method-specific message rather than looking like a generic network failure.
export function firebaseErrorMessage(error: unknown, method?: 'password' | 'google' | 'apple' | 'phone'): string {
  const code = firebaseErrorCode(error)
  if (method === 'apple' && appleConfigCodes.has(code)) {
    return 'Apple sign-in is not configured for this deployment. Use email or Google instead.'
  }
  if (code && safeMessages[code]) return safeMessages[code]
  return 'Sign-in could not be completed. Try again.'
}

export type PhoneSendFailure = 'billing' | 'unavailable'

// phoneSendFailure classifies the provider's billing/phone send failures. It is used only
// to show the real limitation and the isolated test-mode panel; the real path stays the
// default and no automatic substitution happens.
export function phoneSendFailureMessage(error: unknown): string {
  const failure = phoneSendFailure(error)
  if (failure === 'billing') {
    return 'Phone verification is unavailable: the SMS provider reports BILLING_NOT_ENABLED (SMS billing is not enabled for this deployment).'
  }
  return firebaseErrorMessage(error, 'phone')
}

export function phoneSendFailure(error: unknown): PhoneSendFailure | null {
  const code = firebaseErrorCode(error)
  if (code === 'auth/billing-not-enabled' || safeErrorText(error).includes('BILLING_NOT_ENABLED')) {
    return 'billing'
  }
  if (code === 'auth/operation-not-allowed' || code === 'auth/quota-exceeded' || code === 'auth/too-many-requests') {
    return 'unavailable'
  }
  return null
}
