import { request } from './request'

/** One paper a person on a shared server accepts or reads, as the Store lists it. */
export interface Paper {
  id: string
  /** As the tick says it: "Hosted Terms". */
  name: string
  url: string
  version: string
  /** Accepted for the organization; else the person says they read it. */
  accept: boolean
}

/** The tick on a list of papers: the id and version of each paper the page showed. */
export const tickOf = (papers: Paper[]) => papers.map(p => ({ id: p.id, version: p.version }))

/** The OpenLoc Integration Store Terms step of this organization. */
export interface StoreTermsStatus {
  /** The image ships Store Terms; without them there is no step. */
  shipped: boolean
  accepted: boolean
  /** Nobody gets in until an owner or admin accepts: the organization existed before the step, or `papers` is not empty. */
  sign_in_required: boolean
  /** On a shared server: the papers the organization must still tick, with one tick (the Store Terms too); else empty. */
  papers: Paper[]
  /** Staff gave the organization a trial in the Store that has not started: an owner or admin starts it on "Your trial", once the organization accepted. */
  trial_waiting: boolean
  version?: string
  /** The terms as Markdown. */
  markdown?: string
  accepted_version?: string
  accepted_at?: string
  /** The providers whose first key asks for the terms; empty once accepted. */
  preinstalled: string[]
}

/** Every member: the held page shows it too. */
export const getStoreTermsStatus = () =>
  request<{ data: StoreTermsStatus }>('/store-terms').then(r => r.data)

/** Owner/admin: the tick, on the papers of a shared server when the status lists them, else on the Store Terms. */
export const acceptStoreTerms = (status: StoreTermsStatus | undefined) =>
  request<{ data: StoreTermsStatus }>('/store-terms/accept', {
    method: 'POST',
    body: JSON.stringify(status?.papers.length ? { accept_papers: tickOf(status.papers) } : { accept_store_terms: true }),
  }).then(r => r.data)

/** Owner/admin: starts the trial that waits; the server refuses it until the organization accepted. */
export const startWaitingTrial = () =>
  request<{ data: StoreTermsStatus }>('/store-terms/start-trial', { method: 'POST' }).then(r => r.data)

/** The organization must still tick before a waiting trial starts: the papers of a shared server, or the Store Terms. */
export const acceptDue = (s: StoreTermsStatus | undefined) => !!s && (s.papers.length > 0 || storeTermsPending(s))

/** The organization must still accept before its first key for a pre-installed integration or its first Store install. */
export const storeTermsPending = (s: StoreTermsStatus | undefined): s is StoreTermsStatus & { markdown: string } =>
  !!s && s.shipped && !s.accepted && !!s.markdown
