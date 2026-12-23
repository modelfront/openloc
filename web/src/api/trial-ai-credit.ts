import { request } from './request'

// The trial AI credit (/api/trial-ai-credit): in a trial on a server we host
// and share, the Assistant and AI translation may run without a key of the
// organization's own. Each has a budget of its own, with its own limit,
// turned on and used up apart from the other.
export type TrialAICreditUse = 'assistant' | 'translation'

export interface TrialAICreditBudget {
  /** This budget is offered to the organization: a limit above 0, in its trial. */
  offered: boolean
  limit_cents: number
  on: boolean
  spent_cents: number
}

export interface TrialAICredit {
  /** At least one budget is offered. */
  offered: boolean
  assistant: TrialAICreditBudget
  translation: TrialAICreditBudget
}

export const getTrialAICredit = () =>
  request<{ data: TrialAICredit }>('/trial-ai-credit').then(r => r.data)

export const setTrialAICredit = ({ use, on }: { use: TrialAICreditUse; on: boolean }) =>
  request<{ data: TrialAICredit }>('/trial-ai-credit', { method: 'PUT', body: JSON.stringify({ use, on }) }).then(r => r.data)

/** AI engines can run on the credit now: its translation budget is on and not used up. */
export const translatesOnCredit = (credit: TrialAICredit | undefined): boolean =>
  !!credit && credit.translation.offered && credit.translation.on && credit.translation.spent_cents < credit.translation.limit_cents

/** Why a credit that was on no longer runs the assistant: used up, or no longer offered. */
export function trialCreditEndedNotice(credit: TrialAICredit | undefined): string | undefined {
  if (!credit?.assistant.on) return undefined
  return credit.assistant.offered ? 'The trial AI credit is used up.' : 'The trial AI credit has ended.'
}

/** What to do while the assistant's credit is offered and off: turn it on, or add a key. */
export function trialCreditOffer(credit: TrialAICredit | undefined): string | undefined {
  if (!credit?.assistant.offered || credit.assistant.on) return undefined
  return `Turn on the ${usd(credit.assistant.limit_cents)} trial AI credit, or add your own key.`
}

/** US cents as "US$10" or "US$6.40". */
export function usd(cents: number): string {
  const v = Math.max(cents, 0) / 100
  return `US$${Number.isInteger(v) ? v : v.toFixed(2)}`
}
