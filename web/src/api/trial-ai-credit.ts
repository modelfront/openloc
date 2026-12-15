import { request } from './request'

// The trial AI credit (/api/trial-ai-credit): in a trial on a server we host
// and share, the Assistant may run without a key of the organization's own.
export interface TrialAICredit {
  /** The credit is offered to this organization. */
  offered: boolean
  on: boolean
  limit_cents: number
  spent_cents: number
}

export const getTrialAICredit = () =>
  request<{ data: TrialAICredit }>('/trial-ai-credit').then(r => r.data)

export const setTrialAICredit = (on: boolean) =>
  request<{ data: TrialAICredit }>('/trial-ai-credit', { method: 'PUT', body: JSON.stringify({ on }) }).then(r => r.data)

/** Why a credit that was on no longer runs the assistant: used up, or no longer offered. */
export function trialCreditEndedNotice(credit: TrialAICredit | undefined): string | undefined {
  if (!credit?.on) return undefined
  return credit.offered ? 'The trial AI credit is used up.' : 'The trial AI credit has ended.'
}

/** What to do while the credit is offered and off: turn it on, or add a key. */
export function trialCreditOffer(credit: TrialAICredit | undefined): string | undefined {
  if (!credit?.offered || credit.on) return undefined
  return `Turn on the ${usd(credit.limit_cents)} trial AI credit, or add your own key.`
}

/** US cents as "US$10" or "US$6.40". */
export function usd(cents: number): string {
  const v = Math.max(cents, 0) / 100
  return `US$${Number.isInteger(v) ? v : v.toFixed(2)}`
}
