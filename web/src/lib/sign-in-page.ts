import { PORTAL_SIGN_IN_PATH, SIGN_IN_PATH } from './auth-paths'
import { isPortalHost, portalIsElsewhere } from './portal-host'

// Which of the two sign-in pages this browser's person belongs to: a customer
// signs in on the portal's page, the team on the app's. Opening either page
// sets it, and so does the role once signed in, so signing out, an ended
// session and a password reset lead back to the right one. When the
// Portal has a host of its own, each host has one sign-in page, and the note is
// neither read nor written.
const KEY = 'openloc.portal-sign-in'

export function rememberPortalSignIn(portal: boolean) {
  if (isPortalHost() || portalIsElsewhere()) return
  try {
    if (portal) localStorage.setItem(KEY, '1')
    else localStorage.removeItem(KEY)
  } catch { /* storage blocked: the app's sign-in page */ }
}

export function signsInOnPortal(): boolean {
  if (isPortalHost()) return true
  if (portalIsElsewhere()) return false
  try { return localStorage.getItem(KEY) === '1' } catch { return false }
}

/** The sign-in page to send this browser's person to. */
export function signInPath(): string {
  return signsInOnPortal() ? PORTAL_SIGN_IN_PATH : SIGN_IN_PATH
}
