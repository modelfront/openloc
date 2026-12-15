import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import {
  advanceJobStep,
  completeEditorScope,
  completeJob,
  confirmAllTranslations,
  rejectJobStep,
  type JobStepAssignment,
  type RejectStepInput,
} from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { projectScopeId } from '@/lib/editor-scope'
import { OutcomeAdvanced, OutcomeCompleted, OutcomeHandedIn } from '@/types/scopecomplete'
import { useVendorCompletion } from '@/hooks/useVendorCompletion'
import { invalidateJobContext, invalidateProjectStatus, invalidateTMContext } from '@/lib/query-invalidation'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { handleTaskLocked, handleTaskReopened, isTaskLockedError } from '@/lib/task-edit'
import { blockedSegmentNumbers, type ApproveBlocked } from '@/lib/step-completion'
import type { SegmentBulkResult } from '@/lib/segment-bulk'
import { segmentNumber, type IndexLookup, type IndexRow } from '@/lib/editor-index'

interface Options {
  jid: number
  pid: number
  jobSteps: JobStepAssignment[] | undefined
  indexLookup: IndexLookup
  rows: IndexRow[]
  /** A customer goes back to their request on the Portal page. */
  isCustomer: boolean
}

/** What completing the step did: the advance's answer, or a vendor's. */
interface Completed {
  status: 'advanced' | 'workflow_completed' | 'job_completed' | 'handed_in'
  next_step_id?: number
}

interface CompleteVars {
  comment: string
  /** A vendor's manager hands the step in instead of delivering it. */
  handIn: boolean
  /** A vendor's delivery shares its open internal comment threads of the job. */
  shareComments?: boolean
}

/**
 * Completing and rejecting the editor's workflow step: the Complete step and
 * Reject dialogs' open state and the mutations behind them.
 *
 * A vendor organization's member completes through the editor's complete
 * route, which completes the step and, after the last one, the job in one
 * request: their access to the job ends with the step, so a second request
 * to complete the job would be refused.
 */
export function useStepCompletion({ jid, pid, jobSteps, indexLookup, rows, isCustomer }: Options) {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const leave = () => {
    if (isCustomer) {
      queryClient.invalidateQueries({ queryKey: queryKeys.portal.requests })
      navigate(`/portal?request=${pid}`)
    } else {
      navigate(`/projects/${pid}`)
    }
  }
  // A step the viewer's vendor already handed in carries its hand-in time
  // and its linguist's comment.
  const current = jobSteps?.find(s => s.status === 'in_progress')
  const vendor = useVendorCompletion(!!current?.vendor_ready_at, current?.vendor_ready_note)

  const [completeDialogOpen, setCompleteDialogOpen] = useState(false)
  // Segments "Approve all and complete" could not approve; the step stays
  // open until they are approved.
  const [approveBlocked, setApproveBlocked] = useState<ApproveBlocked | null>(null)
  const [rejectDialogOpen, setRejectDialogOpen] = useState(false)

  const completeMut = useMutationWithToast({
    mutationFn: () => completeJob(jid),
    successMessage: data => (data.tm_saved_count > 0
      ? `Job completed. Saved ${data.tm_saved_count} segment(s) to TM.`
      : 'Job completed'),
    errorMessage: 'Complete failed',
    onSuccess: (data) => {
      invalidateJobContext(queryClient, pid, jid)
      // This job may have been the project's last unfinished one, in which
      // case the backend just auto-completed the project.
      invalidateProjectStatus(queryClient, pid)
      if (data.tm_saved_count > 0) invalidateTMContext(queryClient)
    },
  })

  const advanceMut = useMutationWithToast({
    mutationFn: ({ comment, handIn, shareComments }: CompleteVars): Promise<Completed> => vendor
      ? completeForVendor(pid, jid, jobSteps, { comment, handIn, shareComments })
      : advanceJobStep(jid, comment).then(d => ({ ...d, status: d.status as Completed['status'] })),
    // The final advance's toast comes from completeMut.
    successMessage: (data) => {
      if (data.status === 'workflow_completed') return null
      if (data.status === 'job_completed') return 'Delivered. The job is complete.'
      if (data.status === 'handed_in') {
        return vendor?.manager ? 'Marked ready to deliver.' : 'Handed in. Your organization delivers it next.'
      }
      // A vendor's completion that was not a hand-in delivered the task.
      if (vendor) return `Delivered to ${vendor.clientName}.`
      // The next step's assignee name for the toast message
      const nextStep = jobSteps?.find(s => s.id === data.next_step_id)
      const assigneeMsg = nextStep?.assignee_name ? ` Assigned to ${nextStep.assignee_name}.` : ''
      return `Step completed — advanced to ${nextStep?.step_name ?? 'next step'}.${assigneeMsg}`
    },
    // The dialog stays open on failure, keeping the typed comment.
    errorMessage: 'Advance failed',
    onSuccess: (data) => {
      invalidateJobContext(queryClient, pid, jid)
      queryClient.invalidateQueries({ queryKey: queryKeys.projects.all })
      setCompleteDialogOpen(false)
      if (vendor) {
        queryClient.invalidateQueries({ queryKey: queryKeys.vendorWork.all })
        if (data.status === 'job_completed') invalidateProjectStatus(queryClient, pid)
        // A linguist's hand-in ends their access to the job.
        navigate(vendor.manager ? `/projects/${pid}` : '/tasks')
        return
      }
      if (data.status === 'workflow_completed') {
        // The final advance chains into /complete — that call is what closes
        // the job (status='completed', approved segments saved to TM). It's the
        // editor's only completion path. completeMut owns the toast (success
        // and error); this callback only leaves the editor, and only on
        // success — on failure the user stays put and can retry.
        completeMut.mutate(undefined, {
          onSuccess: leave,
        })
        return
      }
      leave()
    },
  })

  // "Approve all and complete": approve every translated segment, then complete
  // the step — unless a QA error, a change made meanwhile or someone else
  // editing it kept a segment unapproved, in which case the dialog stays open
  // and lists them.
  // The variable is the hand-off note the advance sends once all is approved.
  const approveAllMut = useMutation<SegmentBulkResult, Error, CompleteVars>({
    mutationFn: () => confirmAllTranslations(jid),
    onSuccess: (res, vars) => {
      invalidateJobContext(queryClient, pid, jid)
      if (res.task_reopened) handleTaskReopened(queryClient, pid, jid)
      const blocked = blockedSegmentNumbers(res.skipped, id => indexLookup.byTranslation.get(id), idx => segmentNumber(rows[idx]))
      if (blocked) {
        setApproveBlocked(blocked)
        return
      }
      advanceMut.mutate(vars)
    },
    onError: (err: Error) => {
      if (isTaskLockedError(err)) {
        handleTaskLocked(queryClient, pid, jid, err)
        setCompleteDialogOpen(false)
        return
      }
      toast.error(`Approve all failed: ${err.message}`)
    },
  })

  const rejectMut = useMutationWithToast({
    mutationFn: (input: RejectStepInput) => rejectJobStep(jid, input),
    successMessage: (data) => {
      const to = jobSteps?.find(s => s.id === data.reopened_step_id)?.step_name ?? 'an earlier step'
      return `Sent back to ${to}.${data.rerun_ai ? ' The AI runs again.' : ''}`
    },
    // The dialog stays open on failure, keeping the typed reason.
    errorMessage: 'Reject failed',
    invalidateKeys: [queryKeys.job.steps(jid), queryKeys.job.detail(jid)],
    onSuccess: () => {
      // The reopened step gets its own statuses back, so the segments change.
      invalidateJobContext(queryClient, pid, jid)
      setRejectDialogOpen(false)
    },
  })

  return {
    vendor,
    completeDialogOpen,
    setCompleteDialogOpen,
    approveBlocked,
    setApproveBlocked,
    rejectDialogOpen,
    setRejectDialogOpen,
    advanceMut,
    approveAllMut,
    rejectMut,
  }
}

export type StepCompletion = ReturnType<typeof useStepCompletion>

/**
 * Completes the step of one job for a vendor's member, as the multi-file
 * editor does, and reads the one result: a hand-in, an advance, or the job
 * completed. A refusal throws its message.
 */
async function completeForVendor(pid: number, jid: number, jobSteps: JobStepAssignment[] | undefined, { comment, handIn, shareComments }: CompleteVars): Promise<Completed> {
  const current = jobSteps?.find(s => s.status === 'in_progress')
  const [res] = await completeEditorScope(projectScopeId(pid, [jid]), {
    comment,
    approve_all: false,
    job_ids: [jid],
    steps: current ? { [jid]: current.id } : undefined,
    hand_in: handIn,
    share_comments: shareComments,
  })
  switch (res?.outcome) {
    case OutcomeHandedIn: return { status: 'handed_in' }
    case OutcomeAdvanced: return { status: 'advanced', next_step_id: res.next_step_id }
    case OutcomeCompleted: return { status: 'job_completed' }
    default: throw new Error(res?.error?.message ?? 'The step was not completed.')
  }
}
