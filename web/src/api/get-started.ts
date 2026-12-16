import { request } from './request'

// The Start guide (/api/get-started). The server decides who sees
// which step and how far the organization got; every route answers the
// guide as it now is.
export type GetStartedStepId = 'ai' | 'store' | 'integrations' | 'mcp'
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
  /** The person has a live connection on MCP settings. */
  mcp_connected: boolean
  assistant_ready: boolean
  /** The trial AI credit is offered to this organization, with this limit. */
  trial_ai_credit: boolean
  trial_ai_credit_cents?: number
  /** The credit is offered and turned on. */
  trial_ai_credit_on?: boolean
  /** The organization has a project that is not a draft. */
  has_project: boolean
}

export const getGetStarted = () =>
  request<{ data: GetStartedStatus }>('/get-started').then(r => r.data)

export const skipGetStartedStep = (step: 'store' | 'integrations') =>
  request<{ data: GetStartedStatus }>('/get-started/skip', { method: 'POST', body: JSON.stringify({ step }) }).then(r => r.data)

export const skipGetStartedMCP = () =>
  request<{ data: GetStartedStatus }>('/get-started/mcp-skip', { method: 'POST' }).then(r => r.data)

export const setGetStartedHidden = (hidden: boolean) =>
  request<{ data: GetStartedStatus }>('/get-started/hidden', { method: 'PUT', body: JSON.stringify({ hidden }) }).then(r => r.data)
