import { describe, expect, it, vi } from 'vitest'

import { initializeFirebase } from './firebase'

const mocks = vi.hoisted(() => {
  const app = { name: 'insteadly-auth' }
  const auth = { currentUser: null }
  return {
    app,
    auth,
    initializeApp: vi.fn(() => app),
    initializeAuth: vi.fn(() => auth),
    connectAuthEmulator: vi.fn(),
    inMemoryPersistence: { type: 'NONE' },
    browserPopupRedirectResolver: { type: 'POPUP_REDIRECT' },
  }
})

vi.mock('firebase/app', () => ({
  initializeApp: mocks.initializeApp,
}))

vi.mock('firebase/auth', () => ({
  GoogleAuthProvider: vi.fn(),
  OAuthProvider: vi.fn(),
  RecaptchaVerifier: vi.fn(),
  browserPopupRedirectResolver: mocks.browserPopupRedirectResolver,
  connectAuthEmulator: mocks.connectAuthEmulator,
  createUserWithEmailAndPassword: vi.fn(),
  deleteUser: vi.fn(),
  getIdToken: vi.fn(),
  initializeAuth: mocks.initializeAuth,
  inMemoryPersistence: mocks.inMemoryPersistence,
  linkWithPhoneNumber: vi.fn(),
  reload: vi.fn(),
  sendEmailVerification: vi.fn(),
  sendPasswordResetEmail: vi.fn(),
  signInWithEmailAndPassword: vi.fn(),
  signInWithPopup: vi.fn(),
  signOut: vi.fn(),
}))

describe('initializeFirebase', () => {
  it('passes the browser popup redirect resolver with in-memory persistence', () => {
    initializeFirebase({
      project_id: 'demo-insteadly',
      api_key: 'public-test-key',
      auth_domain: 'demo-insteadly.firebaseapp.com',
      app_id: '1:123456:web:abcdef',
      emulator_host: null,
    })

    expect(mocks.initializeAuth).toHaveBeenCalledWith(mocks.app, {
      persistence: mocks.inMemoryPersistence,
      popupRedirectResolver: mocks.browserPopupRedirectResolver,
    })
  })
})
