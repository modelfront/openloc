import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, renderHook } from '@testing-library/react'
import { ThemeProvider } from 'next-themes'
import type { ReactNode } from 'react'
import { useThemeSwitch } from './useThemeSwitch'

const wrapper = ({ children }: { children: ReactNode }) => (
  <ThemeProvider attribute="class" defaultTheme="light" storageKey="test-theme" disableTransitionOnChange>
    {children}
  </ThemeProvider>
)

function mockMatchMedia(reduce: boolean) {
  vi.stubGlobal('matchMedia', (q: string) => ({
    matches: q.includes('reduced-motion') ? reduce : false,
    media: q,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
  }))
}

const html = document.documentElement

describe('useThemeSwitch', () => {
  let classDuringCallback: string[] = []
  const start = vi.fn((cb: () => void) => {
    cb()
    // What the browser snapshots as the "new" page once the callback returns.
    classDuringCallback = [...html.classList]
    return {} as ViewTransition
  })

  beforeEach(() => {
    localStorage.clear()
    html.className = ''
    classDuringCallback = []
    start.mockClear()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    // @ts-expect-error test cleanup of an optional DOM API
    delete document.startViewTransition
  })

  it('crossfades, with the new theme class already on <html> when the snapshot is taken', () => {
    mockMatchMedia(false)
    document.startViewTransition = start as unknown as typeof document.startViewTransition
    const { result } = renderHook(() => useThemeSwitch(), { wrapper })

    act(() => result.current.setTheme('dark'))

    expect(start).toHaveBeenCalledTimes(1)
    expect(classDuringCallback).toContain('dark')
    expect(result.current.theme).toBe('dark')
  })

  it('switches at once when the user asks for reduced motion', () => {
    mockMatchMedia(true)
    document.startViewTransition = start as unknown as typeof document.startViewTransition
    const { result } = renderHook(() => useThemeSwitch(), { wrapper })

    act(() => result.current.setTheme('dark'))

    expect(start).not.toHaveBeenCalled()
    expect(html.classList.contains('dark')).toBe(true)
  })

  it('switches at once when the browser has no view transitions', () => {
    mockMatchMedia(false)
    const { result } = renderHook(() => useThemeSwitch(), { wrapper })

    act(() => result.current.setTheme('dark'))

    expect(html.classList.contains('dark')).toBe(true)
  })
})
