import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'

interface RouterValue {
  path: string
  search: string
  navigate: (to: string, options?: { replace?: boolean }) => void
}

const RouterContext = createContext<RouterValue | null>(null)

function currentLocation(): { path: string; search: string } {
  return { path: window.location.pathname, search: window.location.search }
}

function splitTarget(to: string): { path: string; search: string } {
  const query = to.indexOf('?')
  if (query < 0) return { path: to, search: '' }
  return { path: to.slice(0, query), search: to.slice(query) }
}

export function RouterProvider({ children }: { children: ReactNode }) {
  const [location, setLocation] = useState(currentLocation)

  useEffect(() => {
    const onPopState = () => setLocation(currentLocation())
    window.addEventListener('popstate', onPopState)
    return () => window.removeEventListener('popstate', onPopState)
  }, [])

  const navigate = useCallback((to: string, options?: { replace?: boolean }) => {
    if (!to.startsWith('/') || to.startsWith('//') || to.includes('\\')) {
      throw new Error('only same-origin paths can be navigated')
    }
    if (options?.replace) {
      window.history.replaceState(null, '', to)
    } else {
      window.history.pushState(null, '', to)
    }
    setLocation(currentLocation())
  }, [])

  const value = useMemo(() => ({ ...location, navigate }), [location, navigate])
  return <RouterContext.Provider value={value}>{children}</RouterContext.Provider>
}

export function useRouter(): RouterValue {
  const context = useContext(RouterContext)
  if (context === null) {
    throw new Error('useRouter must be used inside <RouterProvider>')
  }
  return context
}

// safeAppPath accepts only same-origin app/legacy paths. It rejects absolute URLs,
// protocol-relative URLs, backslashes and non-app paths so a return parameter cannot
// become an open redirect.
export function safeAppPath(raw: string | null | undefined): string | null {
  if (!raw || !raw.startsWith('/') || raw.startsWith('//') || raw.includes('\\')) {
    return null
  }
  if (raw.includes('://')) return null
  let parsed: URL
  try {
    parsed = new URL(raw, 'https://insteadly.invalid')
  } catch {
    return null
  }
  if (parsed.origin !== 'https://insteadly.invalid') return null
  const path = parsed.pathname
  if (
    path === '/app' ||
    path.startsWith('/app/') ||
    path === '/dashboard' ||
    path.startsWith('/dashboard/') ||
    path === '/orders' ||
    path.startsWith('/orders/')
  ) {
    return raw
  }
  return null
}

export function returnPathFromSearch(search: string): string | null {
  return safeAppPath(new URLSearchParams(search).get('return'))
}

export function pathWithReturn(path: '/app/sign-in' | '/app/sign-up', returnTo?: string | null): string {
  const safe = safeAppPath(returnTo)
  return safe ? `${path}?return=${encodeURIComponent(safe)}` : path
}

export function signInPath(returnTo?: string | null): string {
  return pathWithReturn('/app/sign-in', returnTo)
}

export function verifyEmailPath(returnTo?: string | null): string {
  const safe = safeAppPath(returnTo)
  return safe ? `/app/verify-email?return=${encodeURIComponent(safe)}` : '/app/verify-email'
}

export { splitTarget }
