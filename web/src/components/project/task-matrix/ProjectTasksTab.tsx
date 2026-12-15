// Project page → Tasks tab: the project's tasks (TaskMatrixView) with the
// bulk actions bar on the picks.
//
// Access: managers, like the rest of the project page (the route and GET
// /api/projects/{id}/tasks are both manager-gated).

import { useEffect, useMemo } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'

import { listProjectPartWords, listProjectTasks, type Job } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { withPartWords } from '@/lib/split-part-rows'
import { taskRowViewPoll, type ViewPoll } from '@/lib/filtered-view'
import { useViewsSettled } from '@/hooks/useViewsSettled'
import { useViewPoll } from '@/hooks/useViewPoll'
import { BulkJobActionsBar } from '@/components/project/BulkJobActionsBar'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { TaskMatrixView } from './TaskMatrixView'
import type { MatrixTask } from '@/lib/task-matrix'
import type { StepTarget } from '@/components/project/bulk-job-actions-eligibility'
import { DeadlineVerdictContext, VendorDeadlineVerdict } from './VendorDeadlineVerdict'
import { ViewManagerContext } from './task-cell-view'
import { viewStaleKeys } from './view-actions'

interface Props {
  projectId: number
  jobs: Job[]
  /** When the jobs list last loaded; the tasks refetch whenever it moves. */
  jobsUpdatedAt: number
  isManager: boolean
}

export function ProjectTasksTab({ projectId, jobs, jobsUpdatedAt, isManager }: Props) {
  const poll = useViewPoll()
  const tasksQuery = useQuery({
    queryKey: queryKeys.jobs.tasks(projectId),
    queryFn: () => listProjectTasks(projectId),
    // A filtered view being created, cancelled or moving its files on
    // changes in the background: read the tasks again until it has.
    refetchInterval: q => poll((q.state.data ?? []).map(taskRowViewPoll).filter((p): p is ViewPoll => p != null)),
  })
  const { data: tasks, refetch, isFetching, dataUpdatedAt, errorUpdatedAt } = tasksQuery

  // A view done being created, cancelled or moving its files on has changed
  // its jobs, its tasks and the Views list: read them all again.
  const queryClient = useQueryClient()
  useViewsSettled(
    (tasks ?? []).flatMap(t => taskRowViewPoll(t)?.id ?? []),
    () => { for (const queryKey of viewStaleKeys(projectId)) void queryClient.invalidateQueries({ queryKey }) },
  )

  // Step states move with the pipeline — an AI step completes itself, a
  // failure lands on the job — and it is the jobs list that polls while a
  // pipeline runs. So the tasks are kept no older than the jobs.
  useEffect(() => {
    if (jobsUpdatedAt > Math.max(dataUpdatedAt, errorUpdatedAt) && !isFetching) void refetch()
  }, [jobsUpdatedAt, dataUpdatedAt, errorUpdatedAt, isFetching, refetch])

  // Each part's words, for the part rows: a request of their own, so the
  // refetches above never sum the split files again. The key names every
  // split and its borders, so a split changed elsewhere (another manager)
  // loads them again when the tasks show it.
  const splits = (tasks ?? []).filter(t => (t.part_starts?.length ?? 0) > 0)
    .map(t => `${t.id}:${t.part_starts!.join(',')}`).join(';')
  const partWordsQuery = useQuery({
    queryKey: queryKeys.jobs.partWords(projectId, splits),
    queryFn: () => listProjectPartWords(projectId),
    enabled: splits !== '',
  })
  const shownTasks = useMemo(() => withPartWords(tasks ?? [], partWordsQuery.data), [tasks, partWordsQuery.data])

  if (tasksQuery.isLoading) return <LoadingPlaceholder />
  if (tasksQuery.error && !tasks) return <LoadFailed what="tasks" error={tasksQuery.error} onRetry={() => void refetch()} />

  return (
    <DeadlineVerdictContext.Provider value={isManager ? projectId : null}>
      <ViewManagerContext.Provider value={isManager ? projectId : null}>
        <TaskMatrixView
          projectId={projectId}
          jobs={jobs}
          tasks={shownTasks}
          noJobsMessage="No files yet. Upload files on the Files tab to create tasks."
          renderBar={(picked, clear) => (
            <BulkJobActionsBar
              projectId={projectId}
              selectedJobs={[...new Map(picked.map(t => [t.job.id, t.job])).values()]}
              stepTargets={picked.map(toStepTarget)}
              isManager={isManager}
              onClear={clear}
              extraActions={<VendorDeadlineVerdict projectId={projectId} tasks={picked.map(t => t.task)} onDone={clear} />}
            />
          )}
        />
      </ViewManagerContext.Provider>
    </DeadlineVerdictContext.Provider>
  )
}

/** A picked matrix cell as a target of the bar's step actions. */
function toStepTarget({ task, job, state }: MatrixTask): StepTarget {
  return {
    job, state, assignmentId: task.id, status: task.status, stepType: task.step_type,
    stepName: task.step_name, deadline: task.deadline,
    assignedTo: task.assigned_to, vendorOrgId: task.vendor_org_id ?? null,
    holderName: task.vendor_org_name ?? task.assignee_name,
    split: (task.part_assignee_ids?.length ?? 0) > 0,
    workflowStepId: task.workflow_step_id,
    viewId: task.task_view_id ? task.task_view_id : null,
    viewDone: !!task.task_view_moved_on,
  }
}
