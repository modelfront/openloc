import { useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { joinSegments, splitSegment, unjoinSegment, type JoinRow, type SegmentEditResult, type SplitRequest } from '../api'
import type { IndexLookup, IndexRow } from '../lib/editor-index'
import type { ScopeFile } from '../types/editor'
import type { EditorId } from '../lib/editor-scope'
import { invalidateJobContext } from '../lib/query-invalidation'
import { queryKeys } from '../lib/query-keys'
import { crossesParagraph, loadedVersion } from '../lib/segment-edit'
import { undoToast } from '../lib/undo-toast'
import { isTaskLockedError, taskLockFailure } from '../lib/task-edit'
import { useMutationWithToast } from './use-mutation-with-toast'
import { refetchIndexWithPages } from './useEditorRows'

interface Options {
  /** The editor the rows are in: a job, or several files opened together. */
  editorId: EditorId
  projectId: number | null
  /** The editor index's rows: a join of two paragraphs asks first. */
  rows: readonly Pick<IndexRow, 'joinsNextParagraph' | 'fileIdx'>[]
  /** The editor index's files, by `fileIdx`. */
  files: readonly Pick<ScopeFile, 'file_format'>[]
  /** The editor index's lookup: the edited rows are found in it once the
   *  index is fetched again. */
  lookup: IndexLookup
  /** Opens and shows the row of a translation. */
  openTranslation: (translationId: number) => void
}

/** A split, sent to the job of the row's file. */
export interface ScopedSplit {
  jobId: number
  req: SplitRequest
}

interface ScopedJoin {
  jobId: number
  rows: JoinRow[]
}

/** A join waiting for the user to confirm it. */
interface PendingJoin {
  jobId: number
  rows: JoinRow[]
  /** Runs once the join succeeds (the caller clears its selection). */
  onJoined?: () => void
}

/** The warning before a join of two paragraphs; see JoinParagraphsDialog. */
export interface JoinWarning {
  open: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: () => void
}

/**
 * Split and join for the CAT editor. Each edit goes to the job of the rows'
 * file. Both replace rows: the editor's new index comes in with the pages on
 * screen already loaded, so no row shows as loading, then the rest of the job
 * context is fetched again, and the first row that now stands where the
 * edited ones were opens.
 */
export function useSegmentSplitJoin({ editorId, projectId, rows, files, lookup, openTranslation }: Options) {
  const queryClient = useQueryClient()
  const reopenRef = useRef<number | null>(null)
  const [pending, setPending] = useState<PendingJoin | null>(null)
  // The row the last join here made: Ctrl+Z on it undoes that join.
  const [lastJoinedId, setLastJoinedId] = useState<number | null>(null)
  // That row's version right after the join, once its page is loaded again:
  // any save after the join moves it, and the server then refuses the undo.
  // The id says which join the version belongs to, as joins may overlap.
  const joinedRef = useRef<{ id: number; version: string | null } | null>(null)

  useEffect(() => {
    const id = reopenRef.current
    if (id === null || !lookup.byTranslation.has(id)) return
    reopenRef.current = null
    openTranslation(id)
  }, [lookup, openTranslation])

  const invalidate = (jobId: number, editorRowsFresh: boolean) => {
    if (projectId) invalidateJobContext(queryClient, projectId, jobId, { editorRowsFresh })
    else if (!editorRowsFresh) void queryClient.invalidateQueries({ queryKey: queryKeys.job.translations(editorId) })
  }
  /** Resolves true once the editor's index and pages hold the edit. */
  const done = (res: SegmentEditResult, { jobId }: { jobId: number }): Promise<boolean> => {
    reopenRef.current = res.translation_ids[0] ?? null
    // The rest of the job context follows the early fetch, which leaves the
    // editor's index and pages fresh. When it fails, the invalidation brings
    // the new index; its rows then show as loading until their pages arrive.
    return refetchIndexWithPages(queryClient, editorId).then(
      () => { invalidate(jobId, true); return true },
      () => { invalidate(jobId, false); return false },
    )
  }
  // A task that refused the edit is announced for the job it came from.
  const lockFailure = (err: Error, { jobId }: { jobId: number }) =>
    taskLockFailure(queryClient, projectId ?? 0, jobId).onError(err)
  const errorToast = (err: Error) => !isTaskLockedError(err)

  const split = useMutationWithToast<SegmentEditResult, ScopedSplit>({
    mutationFn: ({ jobId, req }) => splitSegment(jobId, req),
    successMessage: 'Segment split.',
    errorMessage: 'Split failed',
    errorToast,
    onError: lockFailure,
    onSuccess: (res, vars) => {
      setLastJoinedId(null)
      done(res, vars)
    },
  })
  const join = useMutationWithToast<SegmentEditResult, ScopedJoin>({
    mutationFn: ({ jobId, rows }) => joinSegments(jobId, rows),
    // onSuccess shows the message, with its Undo.
    successMessage: () => null,
    errorMessage: 'Join failed',
    errorToast,
    onError: lockFailure,
    onSuccess: (res, vars) => {
      const id = res.translation_ids[0] ?? null
      setLastJoinedId(id)
      const joined = id === null ? null : { id, version: null as string | null }
      joinedRef.current = joined
      void done(res, vars).then(fresh => {
        if (fresh && joined && joinedRef.current === joined) joined.version = loadedVersion(queryClient, editorId, joined.id) ?? null
      })
      toast.success('Segments joined.', id === null
        ? undefined
        : undoToast(() => unjoin.mutate({ jobId: vars.jobId, translationId: id })))
    },
  })
  const unjoin = useMutationWithToast<SegmentEditResult, { jobId: number; translationId: number }>({
    mutationFn: ({ jobId, translationId }) => unjoinSegment(jobId, translationId),
    successMessage: 'Join undone.',
    errorMessage: 'Undo failed',
    errorToast,
    onError: lockFailure,
    onSuccess: (res, vars) => {
      setLastJoinedId(null)
      joinedRef.current = null
      // An undo gives the rows back their versions from before the join,
      // older than the ones the join's pages hold; loadedVersion takes the
      // newest, so those pages go before the rows load again.
      queryClient.removeQueries({ queryKey: queryKeys.job.editorRows(editorId) })
      void done(res, vars)
    },
  })

  /** Undoes the join that made the row of this translation, and says
   *  whether it tried. `version` is the row's version now (Ctrl+Z gives
   *  it): once a save moved it past the join's, the undo is not sent, so
   *  Ctrl+Z does nothing instead of failing. The server decides the rest. */
  const undoJoin = (jobId: number, translationId: number, version?: string): boolean => {
    const joined = joinedRef.current?.id === translationId ? joinedRef.current.version : null
    if (version && joined && version !== joined) {
      setLastJoinedId(null)
      return false
    }
    unjoin.mutate({ jobId, translationId })
    return true
  }
  // A join of two paragraphs is checked before the warning, so a pair the
  // server refuses shows why at once instead of after the user confirms.
  const check = useMutationWithToast<SegmentEditResult, ScopedJoin>({
    mutationFn: ({ jobId, rows }) => joinSegments(jobId, rows, { dryRun: true }),
    successMessage: () => null,
    errorMessage: 'Join failed',
    errorToast,
    onError: lockFailure,
  })

  const sendJoin = ({ jobId, rows: joinRows, onJoined }: PendingJoin) =>
    join.mutate({ jobId, rows: joinRows }, { onSuccess: () => onJoined?.() })

  /** Joins the rows of these translations of one job, in document order,
   *  with the versions the editor holds now; `versions` gives a row's version
   *  the caller already knows (the open row's, after its draft save). A join
   *  of two paragraphs is checked with the server, then waits for
   *  joinWarning to be confirmed. `onJoined` runs once the join succeeds,
   *  never after a cancel or a refusal. */
  const joinTranslations = (
    jobId: number,
    ids: readonly number[],
    versions: Readonly<Record<number, string>> = {},
    onJoined?: () => void,
  ) => {
    const joinRows: JoinRow[] = []
    for (const id of ids) {
      const version = versions[id] ?? loadedVersion(queryClient, editorId, id)
      if (!version) {
        toast.error('Scroll the rows into view, then join them again.')
        return
      }
      joinRows.push({ translation_id: id, expected_updated_at: version })
    }
    const indices = ids.flatMap(id => lookup.byTranslation.get(id) ?? [])
    const scoped = { jobId, rows: joinRows, onJoined }
    if (!crossesParagraph(rows, indices)) sendJoin(scoped)
    // A PDF's check would read the file again, OCR included for a scan, so
    // it warns at once and the join itself says when it cannot go.
    else if (files[rows[indices[0]]?.fileIdx]?.file_format === 'pdf') setPending(scoped)
    else check.mutate({ jobId, rows: joinRows }, { onSuccess: () => setPending(scoped) })
  }

  const joinWarning: JoinWarning = {
    open: pending !== null,
    onOpenChange: open => { if (!open) setPending(null) },
    onConfirm: () => {
      if (pending) sendJoin(pending)
      setPending(null)
    },
  }

  return {
    split, joinTranslations, joinWarning, undoJoin, lastJoinedId,
    pending: split.isPending || join.isPending || check.isPending || unjoin.isPending,
  }
}
