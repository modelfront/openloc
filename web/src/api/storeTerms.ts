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
  accepted: boolean
  accepted_at?: string
  /** Nobody gets in until an owner or admin accepts: the organization has not accepted the Store Terms, or `papers` is not empty. */
  sign_in_required: boolean
  /** On a shared server: the papers the organization must still tick, with one tick (the Store Terms too); else empty. */
  papers: Paper[]
  /** Staff gave the organization a trial in the Store that has not started: an owner or admin starts it once the organization accepted. */
  trial_waiting: boolean
  /** Owners and admins: the papers the organization accepted whose newer version it has not accepted yet. Blocks nothing. */
  changed: Paper[]
}

/** Every member: the held page shows it too. */
export const getStoreTermsStatus = () =>
  request<{ data: StoreTermsStatus }>('/store-terms').then(r => r.data)

/** Owner/admin: the tick, on the papers of a shared server when the status lists them, else on the Store Terms. */
export const acceptStoreTerms = (status: StoreTermsStatus | undefined) =>
  request<{ data: StoreTermsStatus }>('/store-terms/accept', {
    method: 'POST',
    ...(status?.papers.length ? { body: JSON.stringify({ accept_papers: tickOf(status.papers) }) } : {}),
  }).then(r => r.data)

/** Owner/admin: accepts the newer versions the banner shows, each with the version it showed. */
export const acceptChangedPapers = (changed: Paper[]) =>
  request<{ data: StoreTermsStatus }>('/store-terms/accept', {
    method: 'POST',
    body: JSON.stringify({ accept_papers: tickOf(changed) }),
  }).then(r => r.data)

/** Owner/admin: starts the trial that waits; the server refuses it until the organization accepted. */
export const startWaitingTrial = () =>
  request<{ data: StoreTermsStatus }>('/store-terms/start-trial', { method: 'POST' }).then(r => r.data)
