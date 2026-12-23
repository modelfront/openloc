import { CREATE_ACCOUNT_PATH, CREATE_ORG_PATH, PORTAL_SIGN_IN_PATH, SELECT_ORG_PATH, SIGN_IN_PATH } from './auth-paths'

// Same-origin redirect guard. A `?next=` value is
// attacker-controllable, so it may only ever drive a navigation to a path on
// OUR origin. Prefix checks alone are not enough: browsers normalize `\` to
// `/`, so `/\evil.example` becomes the protocol-relative `//evil.example` and
// a naive `!startsWith('//')` lets it through. Two layers close it: reject any
// authority-introducing prefix, then resolve against our origin and require it
// to stay same-origin.
export function isSameOriginPath(next: string): boolean {
  if (typeof next !== 'string' || !next.startsWith('/')) return false
  // `//host` and `/\host` (and `\/`) both introduce an authority in a browser.
  if (/^\/[/\\]/.test(next)) return false
  try {
    return new URL(next, window.location.origin).origin === window.location.origin
  } catch {
    return false
  }
}

// Pages never worth coming back to: the home page, the sign-in pages, and the
// pages before an org is open, since a new sign-in with several orgs has none.
const NO_RETURN = new Set(['/', '/login', SIGN_IN_PATH, CREATE_ACCOUNT_PATH, '/awaiting-approval'])

// Pages that hand on the page they were given: the org picker, the create
// organization page, and the portal's sign-in page, which also shows to a
// person who is signed in.
const HANDS_ON = new Set([SELECT_ORG_PATH, CREATE_ORG_PATH, PORTAL_SIGN_IN_PATH])

// The page to open after signing in: `next` on the sign-in pages.
function returnTarget(): string | null {
  const { pathname, search, hash } = window.location
  if (HANDS_ON.has(pathname)) return nextFrom(new URLSearchParams(search))
  if (NO_RETURN.has(pathname)) return null
  return pathname + search + hash
}

/** `path` with the current page added as `next`, when there is one to return to. */
export function withReturnTo(path: string): string {
  return withNext(path, returnTarget())
}

/** `path` with `next` added to its query, when there is one. */
export function withNext(path: string, next: string | null): string {
  if (!next) return path
  const url = new URL(path, window.location.origin)
  url.searchParams.set('next', next)
  return url.pathname + url.search
}

/** The `next` of a sign-in page's query, when it is a path on our origin. */
export function nextFrom(params: URLSearchParams): string | null {
  const next = params.get('next')
  return next && isSameOriginPath(next) ? next : null
}
