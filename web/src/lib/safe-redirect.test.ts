import { describe, it, expect } from 'vitest'
import { isSameOriginPath, nextFrom, withReturnTo } from './safe-redirect'

describe('isSameOriginPath', () => {
  it('allows genuine same-origin paths', () => {
    expect(isSameOriginPath('/oauth/authorize?client_id=x')).toBe(true)
    expect(isSameOriginPath('/select-org')).toBe(true)
    expect(isSameOriginPath('/')).toBe(true)
  })

  it('rejects the open-redirect payloads', () => {
    // Pins: a backslash after the leading slash introduces an authority.
    expect(isSameOriginPath('/\\evil.example/phish')).toBe(false)
    expect(isSameOriginPath('//evil.example/phish')).toBe(false)
    expect(isSameOriginPath('/\\/evil.example')).toBe(false)
    expect(isSameOriginPath('\\/evil.example')).toBe(false)
    expect(isSameOriginPath('https://evil.example')).toBe(false)
    expect(isSameOriginPath('http:evil.example')).toBe(false)
    expect(isSameOriginPath('javascript:alert(1)')).toBe(false)
    expect(isSameOriginPath('')).toBe(false)
    expect(isSameOriginPath('relative/path')).toBe(false)
    // Browsers strip tab and newline characters before parsing, so these
    // collapse to the protocol-relative `//evil.example`.
    expect(isSameOriginPath('/\t/evil.example')).toBe(false)
    expect(isSameOriginPath('/\n/evil.example')).toBe(false)
  })
})

describe('withReturnTo', () => {
  const at = (path: string) => window.history.replaceState(null, '', path)

  it('adds the current page, with its query and hash, as next', () => {
    at('/projects/7/jobs/9?seg=12#c3')
    expect(withReturnTo('/login')).toBe('/login?next=%2Fprojects%2F7%2Fjobs%2F9%3Fseg%3D12%23c3')
    expect(withReturnTo('/login?signedout=1')).toBe('/login?signedout=1&next=%2Fprojects%2F7%2Fjobs%2F9%3Fseg%3D12%23c3')
  })

  it('adds nothing on the home page, the login page or the pages before an org is open', () => {
    at('/')
    expect(withReturnTo('/login')).toBe('/login')
    at('/login?next=%2Fmemories')
    expect(withReturnTo('/login?signedout=1')).toBe('/login?signedout=1')
    // Signing in again with several orgs gives no org yet: these pages would
    // show the state of no org instead of offering the picker.
    at('/select-org')
    expect(withReturnTo('/login?signedout=1')).toBe('/login?signedout=1')
    at('/awaiting-approval')
    expect(withReturnTo('/login?signedout=1')).toBe('/login?signedout=1')
  })
})

describe('withReturnTo on the org picker', () => {
  it('hands on the page the picker was going to open', () => {
    window.history.replaceState(null, '', '/select-org?next=%2Fmemories%3Fq%3D1')
    expect(withReturnTo('/login?signedout=1')).toBe('/login?signedout=1&next=%2Fmemories%3Fq%3D1')
    window.history.replaceState(null, '', '/select-org?next=%2F%2Fevil.example')
    expect(withReturnTo('/login?signedout=1')).toBe('/login?signedout=1')
  })
})

describe('nextFrom', () => {
  it('gives a same-origin next and drops anything else', () => {
    expect(nextFrom(new URLSearchParams('next=%2Fprojects%2F7%3Ftab%3Dfiles'))).toBe('/projects/7?tab=files')
    expect(nextFrom(new URLSearchParams('next=%2F%2Fevil.example'))).toBeNull()
    expect(nextFrom(new URLSearchParams('next=https%3A%2F%2Fevil.example'))).toBeNull()
    expect(nextFrom(new URLSearchParams(''))).toBeNull()
  })
})
