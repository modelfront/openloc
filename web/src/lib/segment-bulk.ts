// Bulk actions on the CAT editor's segment selection: the server's per-row
// result and the toast that reports it. The server takes at most
// SEGMENT_BULK_MAX ids per request; larger selections go in chunks.

import { toast } from 'sonner'
import { asContinuedPart } from '@/api/request'
import { count } from './plural'
import { chunk } from './utils'

export const SEGMENT_BULK_MAX = 500

export type SegmentBulkAction = 'confirm' | 'unconfirm' | 'lock' | 'unlock' | 'clear'

/** A row Unconfirm writes: confirmed and not locked. */
export function isUnconfirmable(row: { locked?: boolean; status: string } | undefined | null): boolean {
  return !!row && !row.locked && (row.status === 'approved' || row.status === 'auto_approved')
}

export type BulkSkipReason =
  | 'not_found' | 'locked' | 'held' | 'empty' | 'unchanged' | 'conflict' | 'qa_error' | 'tag_not_in_source' | 'auto_approved'
  | 'outside_part'

export interface SegmentBulkResult {
  applied: number[]
  skipped: { id: number; reason: BulkSkipReason }[]
  workflow_reopened?: boolean
  task_reopened?: boolean
}

/** The sender of one action's requests (actionParts). */
export type PartSender = ReturnType<typeof actionParts>

/**
 * How the chunks of mapChunks go out. `send`: the sender of an action that
 * other requests belong to as well (several jobs); without it the chunks are
 * an action of their own. `counts`: whether a chunk's answer says the server
 * counted it (default: every chunk that succeeds).
 */
export interface PartOptions<R> {
  send?: PartSender
  counts?: (result: R) => boolean
}

/**
 * Runs `fn` on each chunk of `ids` (SEGMENT_BULK_MAX unless `size` says), one
 * after another (never in parallel: each request may write the same job), and
 * returns the results in order.
 */
export async function mapChunks<T, R>(ids: readonly T[], fn: (part: T[]) => Promise<R>, size = SEGMENT_BULK_MAX,
  opts: PartOptions<R> = {}): Promise<R[]> {
  const { results, failed, error } = await mapChunksUntilFailure(ids, fn, size, opts)
  if (failed) throw error
  return results
}

/**
 * The sender of one action's requests, so the server's feature use counts
 * the action once: requests go as they are until one counted, and every
 * request after that goes as a later part of it (asContinuedPart). A request
 * counted when it succeeded and `counts` says so of its answer; a failed one
 * leaves the next request to count. While a request that may count is under
 * way, the others wait for it.
 */
export function actionParts() {
  let counted = false
  let trying: Promise<unknown> | undefined
  return async <R>(send: () => Promise<R>, counts: (result: R) => boolean = () => true): Promise<R> => {
    while (!counted && trying) await trying.catch(() => undefined)
    if (counted) return asContinuedPart(send)
    const first = send()
    trying = first
    try {
      const result = await first
      if (counts(result)) counted = true
      return result
    } finally {
      trying = undefined
    }
  }
}

/**
 * mapChunks that stops at the first failed chunk and keeps what the chunks
 * before it returned: each chunk is its own write, so those already landed.
 * The chunks are parts of one action (actionParts).
 */
export async function mapChunksUntilFailure<T, R>(ids: readonly T[], fn: (part: T[]) => Promise<R>, size = SEGMENT_BULK_MAX,
  { send = actionParts(), counts }: PartOptions<R> = {}): Promise<{ results: R[]; failed: boolean; error?: unknown }> {
  const results: R[] = []
  for (const part of chunk(ids, size)) {
    try {
      results.push(await send(() => fn(part), counts))
    } catch (error) {
      return { results, failed: true, error }
    }
  }
  return { results, failed: false }
}

/**
 * Runs `fn` on each job's rows in chunks, job after job, as one action, and
 * yields each job's results before the next job is sent: what the caller does
 * with a written job happens even when a later job fails.
 */
export async function* mapJobChunks<R>(byJob: Iterable<[number, number[]]>, fn: (jobId: number, part: number[]) => Promise<R>,
  size = SEGMENT_BULK_MAX): AsyncGenerator<[jobId: number, results: R[]]> {
  const send = actionParts()
  for (const [jobId, ids] of byJob) yield [jobId, await mapChunks(ids, part => fn(jobId, part), size, { send })]
}

/** The note for a bulk write's `held` count (rows someone else has open), or null for none. */
export function heldSkipNote(held: number | undefined, noun = 'segment'): string | null {
  if (!held) return null
  const one = held === 1
  return `${count(held, noun)} ${one ? 'was' : 'were'} skipped because someone else is editing ${one ? 'it' : 'them'}.`
}

/** Warns with heldSkipNote when a bulk write left held rows alone. */
export function warnHeldSkipped(held: number | undefined, noun?: string) {
  const note = heldSkipNote(held, noun)
  if (note) toast.warning(note)
}

export function mergeResults(results: readonly SegmentBulkResult[]): SegmentBulkResult {
  return {
    applied: results.flatMap(r => r.applied),
    skipped: results.flatMap(r => r.skipped),
    workflow_reopened: results.some(r => r.workflow_reopened),
    task_reopened: results.some(r => r.task_reopened),
  }
}

const DONE: Record<SegmentBulkAction, string> = { confirm: 'Confirmed', unconfirm: 'Unconfirmed', lock: 'Locked', unlock: 'Unlocked', clear: 'Cleared' }

function skipLabel(action: SegmentBulkAction, reason: BulkSkipReason): string {
  switch (reason) {
    case 'not_found': return 'not in this task'
    case 'locked': return 'locked'
    case 'held': return 'being edited by someone else'
    case 'empty': return action === 'confirm' ? 'empty' : 'already empty'
    case 'conflict': return 'changed meanwhile'
    case 'qa_error': return 'with QA errors'
    case 'tag_not_in_source': return 'with a tag the source does not have'
    case 'auto_approved': return 'auto-approved (confirm one by one)'
    case 'outside_part': return "in another linguist's part"
    case 'unchanged':
      if (action === 'lock') return 'already locked'
      if (action === 'unlock') return 'already unlocked'
      if (action === 'confirm') return 'already confirmed'
      if (action === 'unconfirm') return 'not confirmed'
      return 'unchanged'
  }
}

/** "Locked 7 segments · 3 already locked". */
export function bulkSummary(action: SegmentBulkAction, res: SegmentBulkResult): string {
  const counts = new Map<string, number>()
  for (const s of res.skipped) {
    const label = skipLabel(action, s.reason)
    counts.set(label, (counts.get(label) ?? 0) + 1)
  }
  const parts = [`${DONE[action]} ${count(res.applied.length, 'segment')}`]
  for (const [label, n] of counts) parts.push(`${n} ${label}`)
  return parts.join(' · ')
}
