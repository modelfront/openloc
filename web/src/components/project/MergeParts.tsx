// Merge a split task's parts back into one task, from the selection bar or
// the Split task dialog. The translations stay; the parts' linguists and due
// dates go, and the task is unassigned.
import { setTaskParts } from '../../api'
import { queryKeys } from '@/lib/query-keys'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import ConfirmDialog from '@/components/ConfirmDialog'

export function useMergeParts({ projectId, jobId, taskId, onMerged }: {
  projectId: number
  jobId: number
  taskId: number
  onMerged?: () => void
}) {
  return useMutationWithToast({
    mutationFn: () => setTaskParts(jobId, taskId, []),
    successMessage: 'Parts merged',
    errorMessage: 'Could not merge the parts',
    invalidateKeys: [
      queryKeys.job.steps(jobId),
      queryKeys.jobs.tasks(projectId),
      queryKeys.job.detail(jobId),
      queryKeys.job.parts(jobId, taskId),
      queryKeys.job.translations(jobId),
    ],
    onSuccess: () => onMerged?.(),
  })
}

export function MergePartsConfirm({ open, onOpenChange, onConfirm }: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onConfirm: () => void
}) {
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={onOpenChange}
      title="Merge the parts?"
      description="The task becomes one task again, with no linguist. The parts' linguists and due dates are dropped; the translations stay."
      actionLabel="Merge"
      onConfirm={() => { onOpenChange(false); onConfirm() }}
      testId="split-merge-confirm"
    />
  )
}
