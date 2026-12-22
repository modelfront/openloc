import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'

import { applyJobMT, runJobAIStep, applyJobTM, rerunJob, skipJobAIStep, stopJob, type UserProfile } from '../api'
import { mergeApplyResponses, type ApplyPhaseResponse } from '../api/analytics'
import { useMutationWithToast } from './use-mutation-with-toast'
import { invalidateJobContext } from '../lib/query-invalidation'
import { queryKeys } from '../lib/query-keys'
import { mapChunks, warnHeldSkipped } from '../lib/segment-bulk'
import { handleTaskReopened, taskLockFailure } from '../lib/task-edit'
import { skippedText, type AIRunSummary } from '../lib/ai-run-summary'

// Owner of the phase-apply mutations (Apply TM / Apply MT / re-run QE+APE
// AI step), the Re-run of a failed job's automation, and the cooperative Stop
// of a running pipeline, for the CAT editor. It owns the success-toast
// wording, error-toast prefixing, and cache-invalidation surface, so every
// caller gets the same behavior for the same backend call.
//
// A synchronous apply resolves with `stopped: true` when the run was stopped
// mid-way; the segments translated before the stop are kept.
const STOPPED_MSG = 'Stopped — translated segments are kept'
const WAITING_MSG = "Today's allowance of the plan is used — the rest runs by itself tomorrow (UTC)"
const TEST_ORG_WAITING_MSG = "The test organization's words of this month are used — the rest runs by itself next month (UTC)"

/** "AI step complete: 17 sent, 112 skipped" — the history and the task say why. */
export function aiStepDoneMessage(summary?: AIRunSummary): string {
  if (!summary) return 'AI step complete'
  const skipped = summary.skipped.reduce((n, s) => n + s.count, 0)
  return `AI step complete: ${summary.sent.toLocaleString()} sent, ${skipped.toLocaleString()} skipped`
}

/** "Nothing sent: 88 approved (File import), 23 empty" — why a run sent nothing. */
export function aiStepEmptyMessage(summary?: AIRunSummary): string {
  const why = summary ? skippedText(summary.skipped) : ''
  return why ? `Nothing sent: ${why}` : 'No segments to score'
}

export function useJobPipelineActions(jobId: number, projectId: number) {
  const queryClient = useQueryClient()

  // A stopped run, a waiting one and an empty one get an info notice instead of the success
  // toast, so `successMessage` returns null for them.
  const afterApply = (data: ApplyPhaseResponse, emptyMsg: string) => {
    invalidateJobContext(queryClient, projectId, jobId)
    if (data?.task_reopened) handleTaskReopened(queryClient, projectId, jobId)
    if (data?.stopped) toast.info(STOPPED_MSG)
    else if (data?.waiting) toast.info(queryClient.getQueryData<UserProfile>(queryKeys.auth.me)?.test_of != null ? TEST_ORG_WAITING_MSG : WAITING_MSG)
    else if (data?.skip_reason === 'no_segments') toast.info(emptyMsg)
    warnHeldSkipped(data?.held)
  }
  const applied = (data: ApplyPhaseResponse, successMsg: string) =>
    data?.stopped || data?.waiting || data?.skip_reason === 'no_segments' ? null : successMsg

  // Errors show the backend message verbatim. Backend 4xx responses carry
  // user-facing text ("No MT engine configured for en → de — add one
  // in project settings"); a "TM/MT/Predict failed:" prefix would just
  // duplicate the action noun. The red toast color + the button the user
  // clicked supply the "which action failed" context. A task-lock refusal
  // reloads the task, so the editor shows why it is locked, and has its own
  // toast.
  const failure = taskLockFailure(queryClient, projectId, jobId)
  // A selection runs in chunks one after another, so a failure can come after
  // earlier chunks were written: reload the job before handling the error.
  const applyFailure = {
    errorToast: failure.errorToast,
    onError: (err: Error) => {
      invalidateJobContext(queryClient, projectId, jobId)
      failure.onError(err)
    },
  }

  // A run happens inside its request, so the editor polls the job while one is
  // open (useJobDetail).
  const runRequest = queryKeys.job.runRequest(jobId)

  // The variable is the segment selection (translation ids); none = the whole job.
  const onSelection = (apply: typeof applyJobTM) => async (ids: number[] | void): Promise<ApplyPhaseResponse> => {
    if (!ids) return apply(jobId)
    // A part with nothing to translate ran nothing, so it counted nothing.
    return mergeApplyResponses(await mapChunks(ids, part => apply(jobId, part), undefined, { counts: r => r.skip_reason !== 'no_segments' }))
  }
  const applyTM = useMutationWithToast<ApplyPhaseResponse, number[] | void>({
    mutationKey: runRequest,
    mutationFn: onSelection(applyJobTM),
    successMessage: (data, ids) => applied(data, ids ? 'TM lookup complete on the selection' : 'TM lookup complete'),
    onSuccess: (data, ids) => afterApply(data, ids ? 'Nothing in the selection to TM-match' : 'No segments to TM-match'),
    ...applyFailure,
  })
  const applyMT = useMutationWithToast<ApplyPhaseResponse, number[] | void>({
    mutationKey: runRequest,
    mutationFn: onSelection(applyJobMT),
    successMessage: (data, ids) => applied(data, ids ? 'MT applied to the selection' : 'MT applied'),
    onSuccess: (data, ids) => afterApply(data, ids ? 'Nothing in the selection to translate' : 'No segments to translate'),
    ...applyFailure,
  })
  const runAIStep = useMutationWithToast({
    mutationKey: runRequest,
    mutationFn: () => runJobAIStep(jobId),
    successMessage: data => applied(data, aiStepDoneMessage(data.summary)),
    onSuccess: data => afterApply(data, aiStepEmptyMessage(data.summary)),
    ...failure,
  })

  // Stop is cooperative: the backend answers 202 right away and the run lands
  // at the next chunk boundary, so the job keeps polling as in_progress with
  // `stop_requested_at` set until then. Deliberately NOT folded into
  // isAnyApplying — Stop is the one action meant to be live while a run is.
  const stop = useMutationWithToast({
    mutationFn: () => stopJob(jobId),
    // An info notice, not a success: the run is still going.
    successMessage: () => null,
    onSuccess: () => {
      invalidateJobContext(queryClient, projectId, jobId)
      toast.info('Stopping — the current chunk finishes first; translated segments are kept')
    },
    ...failure,
  })

  // Re-run is asynchronous: the job goes back to queued, and the editor's
  // pipeline polling picks the run up from there.
  const rerun = useMutationWithToast({
    mutationFn: () => rerunJob(jobId),
    successMessage: 'Re-run queued',
    onSuccess: () => invalidateJobContext(queryClient, projectId, jobId),
    ...failure,
  })

  // Skip clears the AI-step error; the refetched job turns the task editable.
  const skipAIStep = useMutationWithToast({
    mutationFn: () => skipJobAIStep(jobId),
    successMessage: 'AI step skipped — the step is open for editing',
    onSuccess: () => invalidateJobContext(queryClient, projectId, jobId),
    ...failure,
  })

  return {
    applyTM,
    applyMT,
    runAIStep,
    rerun,
    skipAIStep,
    stop,
    isAnyApplying: applyTM.isPending || applyMT.isPending || runAIStep.isPending,
  }
}
