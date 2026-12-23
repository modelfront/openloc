// Addresses of the pages before the app: signing in and picking an
// organization. `/login` still opens the sign-in page: emails and the
// backend's redirects name it.

export const SIGN_IN_PATH = '/signin'

/**
 * The translation portal's own sign-in page. The server names it too: a
 * Google or Microsoft sign-in that fails comes back to it.
 */
export const PORTAL_SIGN_IN_PATH = '/portal/sign-in'

/** Sign-up, on a server we host and share; any other server goes on to the sign-in form. */
export const CREATE_ACCOUNT_PATH = '/create-account'

/** Where a person with no organization creates one, or reads whom to ask. */
export const CREATE_ORG_PATH = '/create-org'

export const SELECT_ORG_PATH = '/select-org'
