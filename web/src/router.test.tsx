import { fireEvent, render, renderHook, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'

import { RouterProvider, pathWithReturn, returnPathFromSearch, safeAppPath, signInPath, useRouter } from './router'

function Probe() {
  const { path, search, navigate } = useRouter()
  return (
    <div>
      <span data-testid="location">{path + search}</span>
      <button type="button" onClick={() => navigate('/app/account?tab=legal')}>
        account
      </button>
    </div>
  )
}

afterEach(() => {
  window.history.replaceState({}, '', '/')
})

describe('router', () => {
  it('navigates with pushState and exposes path + search', () => {
    render(
      <RouterProvider>
        <Probe />
      </RouterProvider>,
    )
    expect(screen.getByTestId('location')).toHaveTextContent('/')
    fireEvent.click(screen.getByRole('button', { name: 'account' }))
    expect(window.location.pathname).toBe('/app/account')
    expect(window.location.search).toBe('?tab=legal')
    expect(screen.getByTestId('location')).toHaveTextContent('/app/account?tab=legal')
  })

  it('refuses non-same-origin paths', () => {
    const { result } = renderHook(() => useRouter(), { wrapper: RouterProvider })
    expect(() => result.current.navigate('https://evil.example/app/')).toThrow()
  })
})

describe('safe return paths', () => {
  it.each([
    ['/app/', '/app/'],
    ['/app/account?x=1', '/app/account?x=1'],
    ['/dashboard?order=abc', '/dashboard?order=abc'],
    ['/orders', '/orders'],
  ])('accepts %s', (raw, want) => {
    expect(safeAppPath(raw)).toBe(want)
  })

  it.each([
    'https://evil.example/app/',
    '//evil.example/app/',
    '/en/',
    '/app/../admin',
    '/app/%2e%2e/admin',
    '/dashboard\\\\evil',
    'javascript:alert(1)',
    '',
    null,
  ])('rejects %s', (raw) => {
    expect(safeAppPath(raw)).toBeNull()
  })

  it('round-trips allowlisted return paths and builds sign-in links', () => {
    const link = signInPath('/dashboard?order=abc')
    expect(link).toBe('/app/sign-in?return=%2Fdashboard%3Forder%3Dabc')
    expect(returnPathFromSearch('?return=%2Fdashboard%3Forder%3Dabc')).toBe('/dashboard?order=abc')
    expect(pathWithReturn('/app/sign-up', 'https://evil.example')).toBe('/app/sign-up')
    expect(returnPathFromSearch('?return=https%3A%2F%2Fevil.example')).toBeNull()
  })

  it('keeps the credits pack preselection through sign-in', () => {
    const target = '/app/credits?pack=calls-10'
    expect(safeAppPath(target)).toBe(target)
    const link = signInPath(target)
    expect(link).toBe('/app/sign-in?return=%2Fapp%2Fcredits%3Fpack%3Dcalls-10')
    expect(returnPathFromSearch(new URL(link, 'https://insteadly.invalid').search)).toBe(target)
  })
})
