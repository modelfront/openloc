import { afterEach, describe, expect, it, vi } from 'vitest'
import { setPortalHost } from './portal-host'
import { rememberPortalSignIn, signInPath, signsInOnPortal } from './sign-in-page'

afterEach(() => {
  vi.restoreAllMocks()
  localStorage.clear()
  setPortalHost(false)
})

describe('signInPath', () => {
  it('is the app’s page until the person turns out to be a customer', () => {
    expect(signInPath()).toBe('/signin')
    rememberPortalSignIn(true)
    expect(signInPath()).toBe('/portal/sign-in')
    rememberPortalSignIn(false)
    expect(signInPath()).toBe('/signin')
  })

  it('is the app’s page while storage is blocked', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => { throw new Error('blocked') })
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => { throw new Error('blocked') })
    rememberPortalSignIn(true)
    expect(signsInOnPortal()).toBe(false)
    expect(signInPath()).toBe('/signin')
  })
})

describe('signInPath on the app’s host while the Portal has its own', () => {
  it('is the app’s page, whatever the browser remembers', () => {
    rememberPortalSignIn(true)
    setPortalHost(false, 'https://portal.example.com')
    expect(signsInOnPortal()).toBe(false)
    expect(signInPath()).toBe('/signin')
  })

  it('writes no note', () => {
    setPortalHost(false, 'https://portal.example.com')
    rememberPortalSignIn(true)
    expect(localStorage).toHaveLength(0)
  })
})

describe('signInPath on the Portal’s own host', () => {
  it('is the Portal’s page, whatever the browser remembers', () => {
    setPortalHost(true)
    expect(signsInOnPortal()).toBe(true)
    expect(signInPath()).toBe('/portal/sign-in')
  })

  it('leaves the note as it is', () => {
    setPortalHost(true)
    rememberPortalSignIn(true)
    expect(localStorage).toHaveLength(0)
    setPortalHost(false)
    rememberPortalSignIn(true)
    setPortalHost(true)
    rememberPortalSignIn(false)
    expect(localStorage).toHaveLength(1)
  })
})
