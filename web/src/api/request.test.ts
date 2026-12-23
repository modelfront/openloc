import { describe, it, expect } from 'vitest'
import { ApiError } from './request'

describe('ApiError', () => {
  it('carries the HTTP status code on the error', () => {
    const err = new ApiError(409, 'translation was updated by another user')
    expect(err.status).toBe(409)
    expect(err.message).toBe('translation was updated by another user')
  })

  it('is an instance of Error (so existing catch blocks still work)', () => {
    const err = new ApiError(500, 'boom')
    expect(err).toBeInstanceOf(Error)
    expect(err).toBeInstanceOf(ApiError)
  })

  it('has a distinctive name for logging / error boundaries', () => {
    const err = new ApiError(404, 'not found')
    expect(err.name).toBe('ApiError')
  })
})

describe('demo_reset', () => {
  it('leaves the old demo, enters the new one and reloads — once', async () => {
    const { request } = await import('./request')
    const { vi } = await import('vitest')
    sessionStorage.clear()
    const calls: string[] = []
    const fetchMock = vi.fn(async (url: string) => {
      calls.push(url)
      if (url.endsWith('/auth/demo/leave') || url.endsWith('/auth/demo/enter')) {
        return new Response(JSON.stringify({ data: { token: `tok-${calls.length}` } }), { status: 200 })
      }
      return new Response(JSON.stringify({ error: { code: 'demo_reset', message: 'The Playground was refreshed.' } }), { status: 403 })
    })
    vi.stubGlobal('fetch', fetchMock)
    const reload = vi.fn()
    const original = window.location
    Object.defineProperty(window, 'location', { configurable: true, value: { ...original, reload } })
    try {
      await expect(request('/projects')).rejects.toThrow('refreshed')
      expect(calls).toEqual(['/api/projects', '/api/auth/demo/leave', '/api/auth/demo/enter'])
      expect(reload).toHaveBeenCalledTimes(1)
      // A second refusal right after does not loop.
      await expect(request('/projects')).rejects.toThrow()
      expect(reload).toHaveBeenCalledTimes(1)
    } finally {
      Object.defineProperty(window, 'location', { configurable: true, value: original })
      vi.unstubAllGlobals()
    }
  })
})

describe('store_terms_required', () => {
  async function refuse(pathname: string) {
    const { request } = await import('./request')
    const { vi } = await import('vitest')
    vi.stubGlobal('fetch', vi.fn(async () =>
      new Response(JSON.stringify({ error: { code: 'store_terms_required', message: 'Accept the Store Terms first.' } }), { status: 403 })))
    const assign = vi.fn()
    const original = window.location
    Object.defineProperty(window, 'location', { configurable: true, value: { ...original, pathname, assign } })
    try {
      await expect(request('/projects')).rejects.toThrow('Accept the Store Terms first.')
    } finally {
      Object.defineProperty(window, 'location', { configurable: true, value: original })
      vi.unstubAllGlobals()
    }
    return assign
  }

  it('sends a held organization to the Store Terms page', async () => {
    const assign = await refuse('/projects')
    expect(assign).toHaveBeenCalledTimes(1)
    expect(assign).toHaveBeenCalledWith('/store-terms')
  })

  it('stays put when already on the Store Terms page', async () => {
    expect(await refuse('/store-terms')).not.toHaveBeenCalled()
  })
})

describe('hasLiveSession', () => {
  const stubFetch = async (answer: () => Promise<Response>) => {
    const { vi } = await import('vitest')
    const fetchMock = vi.fn(answer)
    vi.stubGlobal('fetch', fetchMock)
    return fetchMock
  }

  it('answers false on a 401 and keeps the stored token and the page', async () => {
    const { hasLiveSession, setToken, getToken } = await import('./request')
    const { vi } = await import('vitest')
    setToken('tok-1')
    const href = window.location.href
    const fetchMock = await stubFetch(async () => new Response('{}', { status: 401 }))
    try {
      expect(await hasLiveSession()).toBe(false)
      expect(getToken()).toBe('tok-1')
      expect(window.location.href).toBe(href)
      const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
      expect(url).toMatch(/\/auth\/me$/)
      expect(init.headers).toEqual({ Authorization: 'Bearer tok-1' })
    } finally {
      vi.unstubAllGlobals()
      localStorage.clear()
      sessionStorage.clear()
    }
  })

  it('answers true on a 200 and sends no bearer for a cookie session', async () => {
    const { hasLiveSession, adoptCookieSession } = await import('./request')
    const { vi } = await import('vitest')
    adoptCookieSession()
    const fetchMock = await stubFetch(async () => new Response('{}', { status: 200 }))
    try {
      expect(await hasLiveSession()).toBe(true)
      const [, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit]
      expect(init.headers).toEqual({})
    } finally {
      vi.unstubAllGlobals()
    }
  })

  it('answers false when the network fails', async () => {
    const { hasLiveSession } = await import('./request')
    const { vi } = await import('vitest')
    await stubFetch(async () => { throw new TypeError('offline') })
    try {
      expect(await hasLiveSession()).toBe(false)
    } finally {
      vi.unstubAllGlobals()
    }
  })
})

describe('202 Accepted', () => {
  it('resolves with no body, and with the body when there is one', async () => {
    const { request } = await import('./request')
    const { vi } = await import('vitest')
    const bodies = ['', JSON.stringify({ data: { status: 'deleting' } })]
    vi.stubGlobal('fetch', vi.fn(async () => new Response(bodies.shift(), { status: 202 })))
    try {
      expect(await request('/tenants/current', { method: 'DELETE' })).toBeUndefined()
      expect(await request('/platform/orgs/1', { method: 'DELETE' })).toEqual({ data: { status: 'deleting' } })
    } finally {
      vi.unstubAllGlobals()
    }
  })
})

describe('a session the server refuses (401)', () => {
  it.each([
    ['the app’s host', false, '/signin?signedout=1&next=%2Fissues'],
    ['the Portal’s own host', true, '/portal/sign-in?signedout=1&next=%2Fissues'],
  ])('goes to the sign-in page of %s, and back after', async (_, portalHost, target) => {
    const { request } = await import('./request')
    const { setPortalHost } = await import('@/lib/portal-host')
    const { vi } = await import('vitest')
    vi.stubGlobal('fetch', vi.fn(async () => new Response('{}', { status: 401 })))
    const original = window.location
    const location = { origin: original.origin, pathname: '/issues', search: '', hash: '', href: '' }
    Object.defineProperty(window, 'location', { configurable: true, value: location })
    setPortalHost(portalHost)
    try {
      await expect(request('/issues')).rejects.toThrow('Session expired')
      await vi.waitFor(() => expect(location.href).toBe(target))
    } finally {
      setPortalHost(false)
      Object.defineProperty(window, 'location', { configurable: true, value: original })
      vi.unstubAllGlobals()
    }
  })
})
