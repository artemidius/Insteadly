import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'

import { api, ApiError, onUnauthorized } from '../api'
import type { PublicClientConfig, User } from '../types'
import { initializeFirebase, signOutFirebase } from './firebase'

export type AuthMethod = 'password' | 'google' | 'apple' | 'phone'

export interface PendingIdentity {
  idToken: string
  method: AuthMethod
  signupIntent: boolean
  returnTo?: string | null
}

interface AuthContextValue {
  user: User | null
  loading: boolean
  suspended: boolean
  config: PublicClientConfig | null
  logout: () => Promise<void>
  refresh: () => Promise<void>
  refreshConfig: () => Promise<void>
  setUser: (user: User | null) => void
  pendingIdentity: PendingIdentity | null
  setPendingIdentity: (pending: PendingIdentity | null) => void
}

const AuthContext = createContext<AuthContextValue | null>(null)

function fallbackConfig(): PublicClientConfig {
  return {
    locales: [],
    default_locale: 'en',
    auth: { mode: 'off', available: false, methods: [] },
    legal: { ready: false, required: [] },
    analytics: { provider: 'off', measurement_id: '' },
    operations: {
      account_export: false,
      account_deletion: false,
      support_intake: false,
      calls_available: true,
      temporary_checkout_only: false,
    },
  }
}

function configureFirebase(config: PublicClientConfig): void {
  if (config.auth.mode === 'firebase' && config.auth.available && config.auth.firebase) {
    try {
      initializeFirebase(config.auth.firebase)
    } catch {
      // A failed SDK initialization is surfaced when a sign-in action is attempted; the
      // server remains the source of truth and no fake availability is shown.
    }
  }
}

// AuthProvider bootstraps the app session from the HttpOnly cookie and the public runtime
// config. Firebase ID/refresh tokens stay in memory; the app cookie is the durable session.
export function AuthProvider({ children }: { children: ReactNode }) {
  const [user, setUser] = useState<User | null>(null)
  const [loading, setLoading] = useState(true)
  const [suspended, setSuspended] = useState(false)
  const [config, setConfig] = useState<PublicClientConfig | null>(null)
  const [pendingIdentity, setPendingIdentity] = useState<PendingIdentity | null>(null)

  const applyConfig = useCallback((next: PublicClientConfig) => {
    setConfig(next)
    configureFirebase(next)
  }, [])

  const refreshConfig = useCallback(async () => {
    try {
      applyConfig(await api.publicClientConfig())
    } catch {
      applyConfig(fallbackConfig())
    }
  }, [applyConfig])

  useEffect(() => {
    onUnauthorized(() => setUser(null))
    return () => onUnauthorized(null)
  }, [])

  useEffect(() => {
    let cancelled = false
    async function bootstrap() {
      let next: PublicClientConfig
      try {
        next = await api.publicClientConfig()
      } catch {
        next = fallbackConfig()
      }
      if (cancelled) return
      applyConfig(next)
      // Auth-off is a deliberate deployment mode. Do not probe the disabled session
      // endpoint: the server answers 501 and the browser reports a failed request.
      if (next.auth.mode === 'off') {
        setUser(null)
        setLoading(false)
        return
      }
      try {
        const current = await api.me()
        if (!cancelled) {
          setUser(current)
          setSuspended(false)
        }
      } catch (error) {
        if (!cancelled) {
          setUser(null)
          setSuspended(error instanceof ApiError && error.code === 'account_suspended')
        }
      }
      if (!cancelled) setLoading(false)
    }
    void bootstrap()
    return () => {
      cancelled = true
    }
  }, [applyConfig])

  const logout = useCallback(async () => {
    let failure: unknown
    try {
      await api.logout()
    } catch (error) {
      failure = error
    }
    try {
      await signOutFirebase()
    } catch {
      // The server session is still cleared below; an in-memory Firebase user cannot
      // keep the HttpOnly app session alive.
    }
    setPendingIdentity(null)
    setUser(null)
    setSuspended(false)
    if (failure) throw failure
  }, [])

  const refresh = useCallback(async () => {
    try {
      const current = await api.me()
      setUser(current)
      setSuspended(false)
    } catch (error) {
      setUser(null)
      setSuspended(error instanceof ApiError && error.code === 'account_suspended')
    }
  }, [])

  const value = useMemo(
    () => ({
      user,
      loading,
      suspended,
      config,
      logout,
      refresh,
      refreshConfig,
      setUser,
      pendingIdentity,
      setPendingIdentity,
    }),
    [user, loading, suspended, config, logout, refresh, refreshConfig, pendingIdentity],
  )
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>
}

export function useAuth(): AuthContextValue {
  const context = useContext(AuthContext)
  if (context === null) {
    throw new Error('useAuth must be used inside <AuthProvider>')
  }
  return context
}
