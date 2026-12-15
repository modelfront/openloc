// The Undo of an editor's last bulk text change of one kind: Find and
// replace's Replace all, or spell check's Change all. The browser keeps what
// the change wrote until the user undoes it, runs the next one, or leaves the
// editor's files; a reload forgets it. lib/bulk-undo.ts does the write.

import { useCallback, useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import type { ApiError } from '../api'
import {
  changedCount, undoComplete, undoChanges, undoSummary, type FileChanges, type UndoWrites,
} from '../lib/bulk-undo'
import { errorText } from '../lib/error-text'
import { count } from '../lib/plural'
import { useLatestRef } from './useLatestRef'

interface Args {
  /** The button that made the change, as the progress toast names it. */
  action: 'Replace all' | 'Change all'
  /** Names the editor's files; a new value forgets the run. */
  scopeKey: string
  /** Runs first: closes the open segment and saves its draft, so no editor
   *  holds text the undo writes under. */
  beforeUndo: () => Promise<void>
  /** The undo wrote segments: refresh what shows them. */
  onWritten: (writes: UndoWrites) => void
  /** A job's task-edit guard refused the undo. */
  onTaskLocked: (err: ApiError, jobId: number) => void
}

export interface BulkUndo {
  /** Segments the last run can put back; 0 when there is nothing to undo. */
  undoCount: number
  /** Remembers a run's changes, replacing the one before. */
  remember: (changed: FileChanges[]) => void
  /** Puts the last run's segments back. Stable. */
  undo: () => Promise<void>
  /** The translations the last Undo put back: a new array after each Undo
   *  that put some back, for a view that has to catch up with them. */
  reverted: readonly number[]
}

export function useBulkUndo({ action, scopeKey, beforeUndo, onWritten, onTaskLocked }: Args): BulkUndo {
  // A ref, not state: the toast's Undo button keeps the callback of the render
  // that showed it, and has to undo the latest run all the same.
  const lastRef = useRef<FileChanges[]>([])
  // Counts what was remembered: a new run can land while an undo runs,
  // and the undo's leftovers must not take the newer run's place.
  const runRef = useRef(0)
  const [undoCount, setUndoCount] = useState(0)
  const [reverted, setReverted] = useState<readonly number[]>([])
  const callbacks = useLatestRef({ action, beforeUndo, onWritten, onTaskLocked })

  const remember = useCallback((changed: FileChanges[]) => {
    runRef.current += 1
    lastRef.current = changed
    setUndoCount(changedCount(changed))
  }, [])

  // An undo belongs to the files it ran in.
  useEffect(() => () => remember([]), [scopeKey, remember])

  const undo = useCallback(async () => {
    const changed = lastRef.current
    const { action, beforeUndo, onWritten, onTaskLocked } = callbacks.current
    if (changed.length === 0) return
    // Taken at once, so a second click while this one runs does nothing.
    remember([])
    const run = runRef.current
    const keepUndoable = (rest: FileChanges[]) => { if (runRef.current === run) remember(rest) }
    try {
      await beforeUndo()
    } catch (err) {
      keepUndoable(changed)
      toast.error(errorText(err, 'Undo failed'))
      return
    }
    // A large undo takes a while: one toast shows how far it is, and its
    // result replaces it.
    const total = changedCount(changed)
    const progress = (sent: number) => `Undoing ${action}: ${sent} of ${count(total, 'segment')}…`
    const id = toast.loading(progress(0))
    const out = await undoChanges(changed, sent => toast.loading(progress(sent), { id }))
    if (out.writtenJobs.length > 0 || out.reopenedJobs.length > 0) onWritten(out)
    if (out.revertedIds.length > 0) setReverted(out.revertedIds)
    for (const { jobId, err } of out.locked) onTaskLocked(err, jobId)
    // Whatever was not sent stays undoable, unless a newer run is.
    keepUndoable(out.remaining)
    if (out.error) {
      toast.error(errorText(out.error, 'Undo failed'), {
        id,
        description: `${out.reverted > 0 ? `${undoSummary(out)} ` : ''}Undo again to put back the rest.`,
      })
      return
    }
    // Only refused files: their notice has said it all.
    if (out.reverted + out.changedSince + out.held + out.failed === 0) {
      toast.dismiss(id)
      return
    }
    if (undoComplete(out) && out.locked.length === 0) toast.success(undoSummary(out), { id })
    else toast.warning(undoSummary(out), { id })
  }, [callbacks, remember])

  return { undoCount, remember, undo, reverted }
}
