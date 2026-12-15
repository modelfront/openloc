import { request, BASE } from './request'
import type { AuthRequestError } from './auth'

/** One organization an email change touches. */
export interface EmailChangeOrg {
  tenant_id: number
  name: string
  role: string
  /** On a blocking org: the role another member needs first. */
  needs?: 'admin' | 'owner'
}

/** What a change would do now: the orgs it disables, and the ones that block it. */
export interface EmailChangeCheck {
  email: string
  orgs: EmailChangeOrg[]
  blocked: EmailChangeOrg[]
  /** The server sends email, so a link can prove the new address. */
  link_available: boolean
}

/** Where a change starts; a refused Google or Microsoft change comes back there. */
export type EmailChangeFrom = 'orgs' | 'settings'

export const getEmailChange = () =>
  request<{ data: EmailChangeCheck }>('/auth/email-change').then(r => r.data)

/** Mails a one-hour confirmation link to the new address. */
export const requestEmailChange = (email: string) =>
  request<{ data: { sent_to: string } }>('/auth/email-change', {
    method: 'POST',
    body: JSON.stringify({ email }),
  }).then(r => r.data)

/**
 * Redeems a confirmation link. Works without a session (the link may open in
 * another browser); on success the server signs the browser in afresh.
 */
export const confirmEmailChange = (token: string) =>
  fetch(`${BASE}/auth/email-change/confirm`, {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ token }),
  }).then(async res => {
    const body = await res.json().catch(() => ({ error: { message: res.statusText } }))
    if (!res.ok) {
      const e: AuthRequestError = new Error(body.error?.message || res.statusText)
      e.code = body.error?.code
      e.status = res.status
      throw e
    }
    return body.data as { email: string; orgs: EmailChangeOrg[] }
  })

/** The Google or Microsoft sign-in that proves the new address. */
export const emailChangeSsoHref = (provider: 'google' | 'microsoft', from: EmailChangeFrom) =>
  `${BASE}/auth/${provider}?purpose=email_change&from=${from}`

/** Why a change was refused, by the code the server sends back. */
export const EMAIL_CHANGE_ERRORS: Record<string, string> = {
  email_change_blocked: 'Someone else in each of your organizations must be able to enable you first.',
  email_taken: 'This address already belongs to another account.',
  email_unchanged: 'This is already your email.',
  email_change_refused: "This email can't be changed here.",
  invalid_token: 'This link is invalid or has expired. Ask for a new one.',
  failed: 'The email could not be changed. Try again.',
}
