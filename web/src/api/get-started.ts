import { request } from './request'

// The Start guide (/api/get-started). The server decides who sees
// which step and how far the organization got; every route answers the
// guide as it now is.
export type GetStartedStepId = 'ai' | 'mcp' | 'store' | 'integrations' | 'project' | 'invite'
export type GetStartedState = 'todo' | 'done' | 'skipped'

export interface GetStartedStep {
  id: GetStartedStepId
  state: GetStartedState
  /** The AI step's key vendor (`claude`), or `trial_ai_credit`. */
  detail?: string
}

export interface GetStartedStatus {
  audience: 'admin' | 'manager' | 'none'
  hidden: boolean
  steps: GetStartedStep[]
  /** The person looks at these steps and does none of them: another role's, or a platform admin's view of the organization. */
  view_only?: boolean
  /** The person has a live connection on MCP settings. */
  mcp_connected: boolean
  assistant_ready: boolean
  /** The provider refuses the key the assistant would use, and no other provider's key works. */
  assistant_key_rejected?: boolean
  /** AI can translate in projects: on an own key, or on the trial AI credit. */
  translation_ready: boolean
  /** The vendor of the organization's own translation key, also of a key that cannot run: rejected, or an Azure key with no deployment; absent on the credit. */
  translation_provider?: string
  /** The vendor rejected that key. */
  translation_key_rejected?: boolean
  /** AI translation adds a Hybrid step that checks and fixes the translation with AI; without it, people translate and review. */
  ai_review: boolean
  /** An owner or admin skipped the key for translation. */
  translation_skipped?: boolean
  /** Projects still translate on the trial AI credit, although the organization has that key. */
  translation_on_credit?: boolean
  /** The trial AI credit is offered to this organization: one budget for the assistant and one for AI translation, each with its own limit. */
  trial_ai_credit: boolean
  /** The assistant's limit; absent while its budget is not offered. */
  trial_ai_credit_cents?: number
  /** AI translation's limit; absent while its budget is not offered. */
  trial_ai_credit_translation_cents?: number
  /** The credit is offered and the assistant's budget is on. */
  trial_ai_credit_assistant_on?: boolean
  /** The credit is offered and AI translation's budget is on. */
  trial_ai_credit_translation_on?: boolean
  /** AI translation's budget is on and no longer offered, as when the trial ended. */
  trial_ai_credit_translation_ended?: boolean
  /** What each budget spent, in US cents, rounded up. */
  trial_ai_credit_assistant_spent_cents?: number
  trial_ai_credit_translation_spent_cents?: number
  /** The budget is on and its limit is spent. */
  trial_ai_credit_assistant_used_up?: boolean
  trial_ai_credit_translation_used_up?: boolean
  /** Where the credit's model runs: 'eu' or 'us'; absent for any other region. */
  trial_ai_credit_area?: 'eu' | 'us'
  /** The hosted privacy notice the Store gives this server. */
  trial_ai_credit_privacy_url?: string
  /** The organization has a project that is not a draft. */
  has_project: boolean
}

export const getGetStarted = () =>
  request<{ data: GetStartedStatus }>('/get-started').then(r => r.data)

/** The steps a new project manager of the organization sees; an owner's or admin's to ask. */
export const getManagersGetStarted = () =>
  request<{ data: GetStartedStatus }>('/get-started?as=manager').then(r => r.data)

export const skipGetStartedStep = (step: 'store' | 'integrations' | 'invite' | 'project' | 'translation') =>
  request<{ data: GetStartedStatus }>('/get-started/skip', { method: 'POST', body: JSON.stringify({ step }) }).then(r => r.data)

export const skipGetStartedMCP = () =>
  request<{ data: GetStartedStatus }>('/get-started/mcp-skip', { method: 'POST' }).then(r => r.data)

export const setGetStartedHidden = (hidden: boolean) =>
  request<{ data: GetStartedStatus }>('/get-started/hidden', { method: 'PUT', body: JSON.stringify({ hidden }) }).then(r => r.data)

/** Prepares what the first project needs, and answers the message that asks the assistant to create it. */
export const prepareFirstProject = () =>
  request<{ data: { prompt: string } }>('/get-started/first-project', { method: 'POST' }).then(r => r.data)
