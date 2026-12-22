import { useCallback } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { unconfirmTranslation, type Translation } from '@/api'
import { invalidateSegmentSaveContext } from '@/lib/query-invalidation'
import { handleTaskReopened, taskLockFailure } from '@/lib/task-edit'
import { useMutationWithToast } from './use-mutation-with-toast'

/**
 * Unconfirm on the open segment: takes its confirmation back and leaves the
 * text. `run` goes through the row's save guard and hands the answered row to
 * `syncSaved`, so the next save names the version this write left. With
 * unsaved typing it saves the draft instead: that save takes the approval
 * away and keeps the typing. The Status icon is the feedback, so success
 * shows no toast.
 */
export function useUnconfirmSegment(args: {
  fileId: number
  jobId: number
  projectId: number
  translationId: number | undefined
  /** The row's shared save guard (useInFlightGuard). */
  guardSave: <T>(fn: () => Promise<T>) => Promise<T>
  dirtyRef: { current: boolean }
  saveDraft: () => Promise<boolean>
  /** The row's post-save sync (applySegmentSaveSuccess). */
  syncSaved: (saved: Translation | undefined) => void
}) {
  const { fileId, jobId, projectId, translationId, guardSave, dirtyRef, saveDraft, syncSaved } = args
  const queryClient = useQueryClient()
  const { mutateAsync, isPending } = useMutationWithToast({
    mutationFn: (id: number) => unconfirmTranslation(fileId, id),
    successMessage: () => null,
    errorMessage: 'Unconfirm failed',
    onSuccess: ({ taskReopened }) => {
      invalidateSegmentSaveContext(queryClient, projectId, jobId)
      if (taskReopened) handleTaskReopened(queryClient, projectId, jobId)
    },
    ...taskLockFailure(queryClient, projectId, jobId),
  })

  const run = useCallback(async () => {
    if (translationId == null) return
    if (dirtyRef.current) {
      await saveDraft().catch(() => toast.error('Draft save failed'))
      return
    }
    await guardSave(async () => {
      // Typed while an earlier save ran: the next draft save takes the approval away.
      if (dirtyRef.current) return
      const { translation: saved } = await mutateAsync(translationId)
      syncSaved(saved)
    }).catch(() => {}) // the mutation's toast said why
  }, [translationId, dirtyRef, saveDraft, guardSave, mutateAsync, syncSaved])

  return { run, isPending }
}
