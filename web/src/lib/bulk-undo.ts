// Undo of a bulk text change (Find and replace's Replace all, spell check's
// Change all): every segment it changed gets its text and tags from before
// the change back, as a draft. Statuses and locks stay as the change left
// them: the server keeps no record of them, and a status is never the
// browser's to choose. A segment changed since no longer has the updated_at
// the bulk change gave it, so the save refuses it and it stays as it is.

import type { ApiError } from '../api'
import { batchDraftTranslations, type BatchDraftFix } from '../api/spellcheck'
import { actionParts, heldSkipNote, SEGMENT_BULK_MAX } from './segment-bulk'
import { chunk } from './utils'
import { isTaskLockedError } from './task-edit'
import { count } from './plural'

/** A segment a bulk change wrote, as it was before, with the updated_at the
 *  write gave it: what Undo saves back. */
export interface ChangedSegment {
  translation_id: number
  text: string
  rich_text: string | null
  updated_at: string
}

/** A bulk change's segments in one job's file: what its Undo saves back there. */
export interface FileChanges {
  jobId: number
  fileId: number
  segments: ChangedSegment[]
}

export interface UndoCounts {
  reverted: number
  /** Changed (or locked) since the bulk change; left as it is. */
  changedSince: number
  /** Open in someone else's editor; left as it is. */
  held: number
  /** The save failed; left as it is. */
  failed: number
}

export interface UndoOutcome extends UndoCounts {
  /** The translations put back. */
  revertedIds: number[]
  /** The jobs a save reached. */
  writtenJobs: number[]
  /** The jobs whose completed task a save reopened. */
  reopenedJobs: number[]
  /** The jobs whose task refused the undo. */
  locked: { jobId: number; err: ApiError }[]
  /** The first request that failed for another reason. */
  error?: unknown
  /** What was not sent — a refused or failed file's segments — to undo again. */
  remaining: FileChanges[]
}

/** The draft save that puts one changed segment back. */
function undoFix(c: ChangedSegment): BatchDraftFix {
  return {
    translation_id: c.translation_id,
    human_text: c.text,
    human_rich_text: c.rich_text,
    expected_updated_at: c.updated_at,
  }
}

/**
 * Saves each file's segments back, SEGMENT_BULK_MAX per request, one request
 * after another, and reports after each request how many segments were sent.
 * Each segment is saved on its own, so a request that fails leaves the ones
 * before it put back: the rest of that file goes to `remaining`, and the
 * other files are still undone.
 */
export async function undoChanges(files: readonly FileChanges[], onProgress?: (sent: number) => void): Promise<UndoOutcome> {
  const out: UndoOutcome = {
    reverted: 0, changedSince: 0, held: 0, failed: 0, revertedIds: [], writtenJobs: [], reopenedJobs: [], locked: [], remaining: [],
  }
  let sent = 0
  const send = actionParts()
  for (const file of files) {
    const parts = chunk(file.segments, SEGMENT_BULK_MAX)
    for (let i = 0; i < parts.length; i++) {
      try {
        const r = await send(() => batchDraftTranslations(file.fileId, parts[i].map(undoFix)))
        out.reverted += r.applied.length
        for (const row of r.applied) out.revertedIds.push(row.id)
        out.changedSince += r.conflicts.length + r.locked.length
        out.held += r.held.length
        out.failed += r.rejected.length
        if (r.applied.length > 0 && !out.writtenJobs.includes(file.jobId)) out.writtenJobs.push(file.jobId)
        if (r.taskReopened && !out.reopenedJobs.includes(file.jobId)) out.reopenedJobs.push(file.jobId)
        sent += parts[i].length
        onProgress?.(sent)
      } catch (err) {
        if (isTaskLockedError(err)) out.locked.push({ jobId: file.jobId, err })
        else out.error ??= err
        out.remaining.push({ ...file, segments: parts.slice(i).flat() })
        break
      }
    }
  }
  return out
}

/** "Reverted 41 segments. 2 were changed since and were left as they are." */
export function undoSummary(r: UndoCounts): string {
  const parts = [r.reverted > 0 ? `Reverted ${count(r.reverted, 'segment')}.` : 'Nothing was reverted.']
  if (r.changedSince > 0) {
    parts.push(`${r.changedSince} ${r.changedSince === 1 ? 'was' : 'were'} changed since and ${r.changedSince === 1 ? 'was' : 'were'} left as ${r.changedSince === 1 ? 'it is' : 'they are'}.`)
  }
  const held = heldSkipNote(r.held)
  if (held) parts.push(held)
  if (r.failed > 0) parts.push(`${count(r.failed, 'segment')} could not be saved.`)
  return parts.join(' ')
}

/** The jobs an undo wrote and the jobs whose completed task it reopened:
 *  what an editor refreshes after it. */
export type UndoWrites = Pick<UndoOutcome, 'writtenJobs' | 'reopenedJobs'>

/** Whether every segment sent came back. */
export const undoComplete = (r: UndoCounts) => r.changedSince + r.held + r.failed === 0

/** Segments in a list of file changes. */
export const changedCount = (files: readonly FileChanges[]) => files.reduce((n, f) => n + f.segments.length, 0)
