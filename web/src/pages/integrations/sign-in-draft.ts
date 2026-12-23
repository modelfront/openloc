import type { ConnectionFormValues } from './connection-form'

/**
 * What a sign-in in progress was started from, kept in this tab while the
 * browser is at the content system: where to go back to, and a new
 * connection's form (it holds no secret).
 */
export interface SignInDraft {
  /** The page the sign-in was started on. */
  from: string
  extId?: string
  form?: { login: string; values: ConnectionFormValues }
}

/** Navigation state of "Try again": the form is filled in from the draft. */
export const RESUME_SIGN_IN = { resumeSignIn: true }

export function resumesSignIn(state: unknown): boolean {
  return (state as Partial<typeof RESUME_SIGN_IN> | null)?.resumeSignIn === true
}

const KEY = 'connector-sign-in'

export function saveSignInDraft(draft: SignInDraft): void {
  try {
    sessionStorage.setItem(KEY, JSON.stringify(draft))
  } catch {
    // storage blocked: the form starts empty if the sign-in does not finish
  }
}

export function readSignInDraft(): SignInDraft | null {
  try {
    return JSON.parse(sessionStorage.getItem(KEY) ?? 'null') as SignInDraft | null
  } catch {
    return null
  }
}

export function clearSignInDraft(): void {
  try {
    sessionStorage.removeItem(KEY)
  } catch {
    // storage blocked
  }
}
