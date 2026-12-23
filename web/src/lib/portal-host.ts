import { PORTAL_SIGN_IN_PATH } from './auth-paths'
import { isCustomerRole } from './roles'

// Whether this address is the Portal's own host, and where that host is (the
// server's `portal_host` and `portal_url` in /api/auth/config). PortalHostGate sets it before the first route renders,
// so everything under it reads a settled answer. False on the app's host and
// on a server with one host.
let portalHost = false
let portalUrl = ''

export function setPortalHost(value: boolean, url = '') {
  portalHost = value
  portalUrl = url
}

export function isPortalHost(): boolean {
  return portalHost
}

/** Whether the Portal is on another host than this one: this is the app's, for the team alone. */
export function portalIsElsewhere(): boolean {
  return !portalHost && portalUrl !== ''
}

/** The full address where customers sign in, to show and to send. */
export function portalSignInUrl(): string {
  return (portalUrl || window.location.origin) + PORTAL_SIGN_IN_PATH
}

/**
 * Whether the person has the Translate page alone, with no projects, editor
 * or portal settings: on the Portal's host, everyone but a customer. The
 * team's other pages are on the app's host.
 */
export function translateOnly(role: string | undefined | null): boolean {
  return portalHost && !isCustomerRole(role)
}
