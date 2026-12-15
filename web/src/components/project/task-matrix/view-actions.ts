import { queryKeys } from '@/lib/query-keys'

/** What a change to a view can make stale: the project's tasks and jobs,
 *  every Tasks list, and every read of a view. */
export const viewStaleKeys = (projectId: number | null) => [
  ...(projectId != null ? [queryKeys.jobs.byProject(projectId)] : []),
  queryKeys.job.allSteps, queryKeys.tasks.all, queryKeys.filteredView.all,
]
