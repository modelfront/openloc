import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { completeEditorScope, sendBackVendorTasks, type ScopeCompleteResult, type VendorTask } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { invalidateProjectStatus } from '@/lib/query-invalidation'
import { SCOPE_JOBS_PER_REQUEST, projectScopeId } from '@/lib/editor-scope'
import { chunk } from '@/lib/utils'
import { OutcomeAdvanced, OutcomeCompleted } from '@/types/scopecomplete'

/** The tasks to deliver, the comment the client gets with each (by step
 *  assignment id; none passes nothing on), and whether the vendor's open
 *  internal comment threads of their jobs are shared with the client. */
export interface VendorDeliveryRequest {
  tasks: VendorTask[]
  comments: Record<number, string>
  shareComments: boolean
}

/**
 * Delivering handed-in tasks to the client, and sending them back to whoever
 * has them. Delivery completes each task's step the way the editor's
 * Complete step does, one project and target language at a time (what one
 * Complete request takes), and closes the job after its last step. The client
 * gets only the comment given for a task, never its linguist's hand-in
 * comment. onDone runs after either finishes.
 */
export function useVendorDelivery(onDone: () => void) {
  const queryClient = useQueryClient()
  const refresh = (projectIds: number[]) => {
    queryClient.invalidateQueries({ queryKey: queryKeys.vendorWork.all })
    for (const pid of new Set(projectIds)) invalidateProjectStatus(queryClient, pid)
    onDone()
  }

  const deliver = useMutationWithToast({
    mutationFn: async ({ tasks, comments, shareComments }: VendorDeliveryRequest) => {
      const results: ScopeCompleteResult[] = []
      for (const ofScope of byScope(tasks)) {
        for (const part of chunk(ofScope, SCOPE_JOBS_PER_REQUEST)) {
          const jobs = part.map(t => t.job_id)
          results.push(...await completeEditorScope(projectScopeId(part[0].project_id, jobs), {
            comment: '',
            comments: Object.fromEntries(part.map(t => [t.job_id, (comments[t.step_assignment_id] ?? '').trim()])),
            approve_all: false,
            share_comments: shareComments,
            job_ids: jobs,
            steps: Object.fromEntries(part.map(t => [t.job_id, t.step_assignment_id])),
          }))
        }
      }
      return results
    },
    successMessage: results => {
      const n = results.filter(r => r.outcome === OutcomeAdvanced || r.outcome === OutcomeCompleted).length
      return n > 0 ? `Delivered ${n} ${n === 1 ? 'task' : 'tasks'}.` : null
    },
    errorMessage: 'Could not deliver',
    onError: (_err, { tasks }) => refresh(tasks.map(t => t.project_id)),
    onSuccess: (results, { tasks }) => {
      const failed = results.filter(r => r.outcome !== OutcomeAdvanced && r.outcome !== OutcomeCompleted)
      if (failed.length > 0) {
        toast.error(`${failed.length} ${failed.length === 1 ? 'task was' : 'tasks were'} not delivered: ${failed[0].error?.message ?? 'reload to see where they stand'}`)
      }
      refresh(tasks.map(t => t.project_id))
    },
  })

  const sendBack = useMutationWithToast({
    mutationFn: (tasks: VendorTask[]) => sendBackVendorTasks(tasks.map(t => t.step_assignment_id)),
    successMessage: r => `Sent back ${r.sent_back} ${r.sent_back === 1 ? 'task' : 'tasks'}.`,
    errorMessage: 'Could not send back',
    onSuccess: (_r, tasks) => refresh(tasks.map(t => t.project_id)),
  })

  return { deliver, sendBack }
}

/** The tasks one Complete request may carry together: those of one project
 *  and one target language, in first-seen order. */
function byScope(tasks: VendorTask[]): VendorTask[][] {
  const out = new Map<string, VendorTask[]>()
  for (const t of tasks) {
    const key = `${t.project_id}|${t.target_language}`
    out.set(key, [...(out.get(key) ?? []), t])
  }
  return [...out.values()]
}
