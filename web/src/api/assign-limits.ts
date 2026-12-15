// Step and domain limits: which steps of the client's step library and which
// values of its Domain label a person or a vendor org may take tasks in. An
// empty list means any. The language pairs live in userpairs.ts.
import { request } from './request'

/** One entry of a limit: a step definition, or a value of the Domain label. */
export interface LimitValue {
  id: number
  name: string
}

/** An owner's limits; an empty list means any step or any domain. */
export interface AssigneeLimits {
  steps: LimitValue[]
  domains: LimitValue[]
}

/** A whole set of limits to store, by id. */
export interface AssigneeLimitsInput {
  step_definition_ids: number[]
  domain_value_ids: number[]
}

/** Replaces a member's steps and domains. Owner/admin; in a vendor org, only
 *  values its client allows it. */
export const setMemberLimits = (userId: number, input: AssigneeLimitsInput) =>
  request<{ data: AssigneeLimits }>(`/members/${userId}/limits`, { method: 'PUT', body: JSON.stringify(input) }).then(r => r.data)

/** Replaces the steps and domains one of this org's vendor orgs may take.
 *  Owner/admin of the client. */
export const setVendorLimits = (vendorId: number, input: AssigneeLimitsInput) =>
  request<{ data: AssigneeLimits }>(`/vendor-orgs/${vendorId}/limits`, { method: 'PUT', body: JSON.stringify(input) }).then(r => r.data)

/** Why a candidate may not take a task; nobody_for_pair is only a note. */
export type LimitReasonCode = 'pair' | 'step' | 'domain' | 'nobody_for_pair'

export interface LimitReason {
  code: LimitReasonCode
  /** A fragment such as "no en→de language pair". */
  text: string
}

/** Whether a candidate may take every one of the tasks, and why not. */
export interface LimitVerdict {
  qualified: boolean
  reasons: LimitReason[]
}

/** How well a person fits the tasks. With several tasks, pair and domain are
 *  the weakest value across them; "unknown" is a value of its own. */
export interface AssignSignals {
  pair: 'exact' | 'sublanguage' | 'unknown' | 'none'
  domain: 'match' | 'unknown' | 'none'
  /** Jobs whose current step is theirs and in progress. */
  active_jobs: number
}

/** A person's fit for the tasks: the signals the server ordered the list by,
 *  and the same as short notes ("en→de match", "3 active jobs"). Absent when
 *  a step alone was judged. */
export interface AssignRank {
  signals?: AssignSignals
  match?: string[]
}

/** A member, in the server's order: best match first, whoever may not take
 *  the tasks last. */
export interface MemberCandidate extends LimitVerdict, AssignRank {
  id: number
  name: string
  role: string
}

export interface VendorCandidate extends LimitVerdict {
  id: number
  name: string
  language_pairs: { source_lang: string; target_lang: string }[]
}

export interface ClientAssignCandidates {
  members: MemberCandidate[]
  vendor_orgs: VendorCandidate[]
}

/** Everyone the client may give tasks to, judged on the tasks. Managers. */
export const listClientAssignCandidates = (taskIds: number[]) =>
  request<{ data: ClientAssignCandidates }>(`/assign-candidates?task_ids=${taskIds.join(',')}`).then(r => r.data)

/** Everyone the client may make a step's default, judged on the step alone. Managers. */
export const listStepDefaultCandidates = (stepDefinitionId: number) =>
  request<{ data: ClientAssignCandidates }>(`/assign-candidates?step_definition_id=${stepDefinitionId}`).then(r => r.data)

/** A linguist who can't take tasks: they have no language pair. */
export interface LinguistWithoutPairs {
  id: number
  name: string
}

/** How many linguists have no language pair, and the first 10 by name. */
export interface LinguistsWithoutPairs {
  total: number
  members: LinguistWithoutPairs[]
}

/** The Members tab's banner. Owner/admin of a client org. */
export const listLinguistsWithoutPairs = () =>
  request<{ data: LinguistsWithoutPairs }>('/members/without-pairs').then(r => r.data)

/** What a vendor org's admins may put on their members, and what nobody can take. */
export interface VendorLimitOptions {
  steps: LimitValue[]
  domains: LimitValue[]
  /** The client set no list: every value is open. */
  any_step: boolean
  any_domain: boolean
  /** Allowed values no enabled member may take, for the Members page warning. */
  uncovered_steps: LimitValue[]
  uncovered_domains: LimitValue[]
}

/** The vendor org's limit options. Owner/admin of the vendor org. */
export const getVendorLimitOptions = () =>
  request<{ data: VendorLimitOptions }>('/vendor-work/limit-options').then(r => r.data)
