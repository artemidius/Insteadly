import { initializeApp, type FirebaseApp } from 'firebase/app'
import {
  GoogleAuthProvider,
  OAuthProvider,
  RecaptchaVerifier,
  connectAuthEmulator,
  createUserWithEmailAndPassword,
  deleteUser,
  getIdToken,
  initializeAuth,
  inMemoryPersistence,
  linkWithPhoneNumber,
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

// initializeFirebase lazily builds the one Auth instance with in-memory persistence. The
// app session is the HttpOnly cookie; Firebase refresh/ID tokens are never persisted.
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
  firebaseAuth = initializeAuth(firebaseApp, { persistence: inMemoryPersistence })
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
  'auth/operation-not-allowed': 'This sign-in method is not enabled.',
  'auth/too-many-requests': 'Too many attempts. Try again later.',
  'auth/quota-exceeded': 'Phone verification is temporarily unavailable.',
  'auth/invalid-phone-number': 'Use a phone number in international E.164 format, starting with +.',
  'auth/missing-phone-number': 'Enter a phone number in international E.164 format.',
  'auth/captcha-check-failed': 'The verification check failed. Try again.',
  'auth/network-request-failed': 'The service could not be reached. Try again.',
}

// firebaseErrorMessage maps provider errors to reviewed English messages without echoing
// SDK internals, tokens, UIDs or phone numbers.
export function firebaseErrorMessage(error: unknown): string {
  if (typeof error === 'object' && error !== null && 'code' in error) {
    const code = String((error as { code?: unknown }).code ?? '')
    if (safeMessages[code]) return safeMessages[code]
  }
  return 'Sign-in could not be completed. Try again.'
}
