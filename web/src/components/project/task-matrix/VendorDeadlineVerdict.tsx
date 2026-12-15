// The client's verdict on the deadlines its vendors proposed: Approve deadline
// (it becomes the task's deadline and the vendor starts) and Reject deadline
// (the deadline stays and the vendor answers again). For the client's
// managers, in two places: beside the other task actions for the picked
// tasks, and in the menu of a task's "Proposed due: <date>" chip
// (ProposedDeadlineChip).

import { createContext } from 'react'
import { useQueryClient } from '@tanstack/react-query'

import { answerVendorDeadlines, type ProjectTask } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { invalidateJobsContext } from '@/lib/query-invalidation'
import { mapChunks } from '@/lib/segment-bulk'
import { proposedTasks } from '@/lib/vendor-answer'
import { VENDOR_TASKS_PER_REQUEST } from '@/lib/vendor-task'
import { Button } from '@/components/ui/button'
import { SelectionBarDivider } from '@/components/list/SelectionBar'

/** The project whose proposed deadlines the viewer may answer; null where
 *  the viewer may not (a vendor's own view). */
export const DeadlineVerdictContext = createContext<number | null>(null)

/** Approves or rejects the proposed deadlines of the given tasks. */
export function useDeadlineVerdict(projectId: number, onDone?: () => void) {
  const queryClient = useQueryClient()
  // A selection of more than one request's worth may fail after an earlier
  // part landed: refresh after a failure too.
  const refresh = (tasks: ProjectTask[]) => {
    invalidateJobsContext(queryClient, projectId, tasks.map(t => t.job_id))
    onDone?.()
  }
  return useMutationWithToast({
    mutationFn: async ({ tasks, approve }: { tasks: ProjectTask[]; approve: boolean }) => {
      await mapChunks(tasks.map(t => t.id), part => answerVendorDeadlines(part, approve), VENDOR_TASKS_PER_REQUEST)
      return approve
    },
    successMessage: approve => approve ? 'Deadline approved. The vendor can start.' : 'Deadline rejected. The vendor answers again.',
    errorMessage: 'Could not answer the proposal',
    onSuccess: (_, { tasks }) => refresh(tasks),
    onError: (_, { tasks }) => refresh(tasks),
  })
}

interface Props {
  projectId: number
  /** The picked tasks; only those with a proposal are answered. */
  tasks: ProjectTask[]
  onDone: () => void
}

/** The selection bar's Approve deadline and Reject deadline. */
export function VendorDeadlineVerdict({ projectId, tasks, onDone }: Props) {
  const verdict = useDeadlineVerdict(projectId, onDone)
  const proposed = proposedTasks(tasks)
  if (proposed.length === 0) return null
  const busy = (approve: boolean) => verdict.isPending && verdict.variables?.approve === approve
  return (
    <>
      <SelectionBarDivider />
      <Button variant="outline" size="xs" loading={busy(true)} disabled={verdict.isPending} onClick={() => verdict.mutate({ tasks: proposed, approve: true })} data-testid="bulk-approve-deadline">
        Approve deadline
      </Button>
      <Button variant="outline" size="xs" loading={busy(false)} disabled={verdict.isPending} onClick={() => verdict.mutate({ tasks: proposed, approve: false })} data-testid="bulk-reject-deadline">
        Reject deadline
      </Button>
    </>
  )
}
