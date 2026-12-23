import { afterEach, describe, expect, it } from 'vitest'
import { portalIsElsewhere, portalSignInUrl, setPortalHost } from './portal-host'

const PORTAL = 'https://portal.example.com'
afterEach(() => setPortalHost(false))

describe('where the Portal is', () => {
  it.each([
    ['one host', false, undefined, false, window.location.origin],
    ['the app’s host of two', false, PORTAL, true, PORTAL],
    ['the Portal’s host of two', true, PORTAL, false, PORTAL],
  ])('%s', (_, portalHost, url, elsewhere, origin) => {
    setPortalHost(portalHost, url)
    expect(portalIsElsewhere()).toBe(elsewhere)
    expect(portalSignInUrl()).toBe(`${origin}/portal/sign-in`)
  })
})
