import { useMemo, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { completeEditorScope, type ScopeCompleteResult, type ScopeFile } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { SCOPE_JOBS_PER_REQUEST, type EditorId } from '@/lib/editor-scope'
import { invalidateJobsContext, invalidateProjectStatus } from '@/lib/query-invalidation'
import { PROJECT_ARCHIVED } from '@/lib/task-edit'
import { chunk } from '@/lib/utils'
import { VIEW_COMPLETE_BLOCKED } from '@/lib/filtered-view'
import { OutcomeAdvanced, OutcomeCompleted, OutcomeHandedIn } from '@/types/scopecomplete'

/** The outcomes that leave a file done with its step. */
const DONE = new Set<string>([OutcomeAdvanced, OutcomeCompleted, OutcomeHandedIn])

interface Options {
  editorId: EditorId
  projectId: number
  files: readonly ScopeFile[]
  isManager: boolean
  currentUserId: number | null
  /** Runs before the first request (closes the open segment). */
  beforeSend: () => Promise<unknown>
  /** Every file completed. */
  onAllDone: () => void
  /** A vendor organization's member: a completion that is not a hand-in delivers. */
  vendor?: boolean
}

/** Edit blocks that keep a file out of Complete step: its AI step is still
 *  running, or its project is archived and read-only. */
const SCOPE_COMPLETE_BLOCKS: ReadonlySet<string> = new Set(['ai_step_running', PROJECT_ARCHIVED])

/**
 * The multi-file Complete step: which files it may complete, the dialog's
 * state, and the batched requests. The files and the step each was on are
 * taken when the dialog opens; a retry sends only the files that failed, with
 * those same step ids, so a file a lost answer already moved on is refused
 * instead of completing its next step too.
 */
export function useScopeComplete({ editorId, projectId, files, isManager, currentUserId, beforeSend, onAllDone, vendor }: Options) {
  const queryClient = useQueryClient()
  // A file joined in a filtered view completes through the view's tasks.
  const completable = useMemo(() => files.filter(f =>
    f.step_name && !SCOPE_COMPLETE_BLOCKS.has(f.edit_block?.code ?? '') && f.step_task_view_id == null
    && (isManager || f.step_assignee === currentUserId),
  ), [files, isManager, currentUserId])
  const blockedReason = completable.length > 0 ? null
    : files.some(f => f.step_task_view_id != null) ? VIEW_COMPLETE_BLOCKED
    : 'None of these files has a step you can complete.'
  const [open, setOpen] = useState(false)
  const [failures, setFailures] = useState<ScopeCompleteResult[] | null>(null)
  const [targets, setTargets] = useState<ScopeFile[]>([])
  const openDialog = () => {
    setFailures(null)
    setTargets(completable)
    setOpen(true)
  }
  const invalidateCompleted = () => {
    invalidateJobsContext(queryClient, projectId, targets.map(f => f.job_id))
    invalidateProjectStatus(queryClient, projectId)
    // A vendor's hand-in or delivery changes its task lists and the count of
    // tasks ready to deliver.
    queryClient.invalidateQueries({ queryKey: queryKeys.vendorWork.all })
  }
  const mutation = useMutationWithToast({
    mutationFn: async ({ comment, approveAll, handIn = false, shareComments = false }: { comment: string; approveAll: boolean; handIn?: boolean; shareComments?: boolean }) => {
      await beforeSend()
      // In batches, so no one request runs long.
      const results: ScopeCompleteResult[] = []
      for (const part of chunk(targets, SCOPE_JOBS_PER_REQUEST)) {
        results.push(...await completeEditorScope(editorId, {
          comment,
          approve_all: approveAll,
          hand_in: handIn,
          share_comments: shareComments,
          job_ids: part.map(f => f.job_id),
          steps: Object.fromEntries(part.flatMap(f => (f.step_id ? [[f.job_id, f.step_id]] : []))),
        }))
      }
      return results
    },
    successMessage: results => {
      const done = results.filter(r => r.outcome === OutcomeAdvanced || r.outcome === OutcomeCompleted).length
      const handedIn = results.filter(r => r.outcome === OutcomeHandedIn).length
      const files = (n: number) => `${n} ${n === 1 ? 'file' : 'files'}`
      if (handedIn > 0) return `Ready to deliver: ${files(handedIn)}.`
      if (done === 0) return null
      return vendor ? `Delivered: ${files(done)}.` : `Step completed for ${files(done)}.`
    },
    errorMessage: 'Complete step failed',
    // A failed batch may follow batches that went through.
    onError: () => invalidateCompleted(),
    onSuccess: results => {
      invalidateCompleted()
      const failed = results.filter(r => !DONE.has(r.outcome))
      if (failed.length === 0) {
        setOpen(false)
        onAllDone()
        return
      }
      if (failed.length === results.length) toast.warning('No file was completed.')
      setFailures(failed)
      const failedIds = new Set(failed.map(r => r.job_id))
      setTargets(prev => prev.filter(f => failedIds.has(f.job_id)))
    },
  })

  return { completable, blockedReason, open, setOpen, openDialog, targets, failures, mutation }
}
