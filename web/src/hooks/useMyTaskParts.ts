import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'

import { listTaskParts, type Job, type TaskPart } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { partLockReason } from '@/lib/task-parts'

export interface MyTaskParts {
  /** The job's task in progress is split and the user writes only inside
   *  their own open parts (a linguist; managers and customers write anywhere). */
  limited: boolean
  /** The user's parts of the task, open and completed, in file order. */
  mine: TaskPart[]
  /** Every part of the task is completed while the task is still in
   *  progress: the step's advance failed and can be tried again. */
  allCompleted: boolean
  /** Why the user may not write the row at this segment position, or null
   *  when they may. */
  lockReason: (position: number) => string | null
}

const NONE: MyTaskParts = { limited: false, mine: [], allCompleted: false, lockReason: () => null }

/** The parts of the job's task in progress that hold the user, for the
 *  editor: rows outside the user's open parts are read-only for them. The
 *  server refuses those writes anyway (translation_outside_part). */
export function useMyTaskParts(job: Job | undefined, userId: number | null, writesAnywhere: boolean): MyTaskParts {
  const taskId = job?.workflow_step?.status === 'in_progress' ? job.workflow_step.id : null
  const { data } = useQuery({
    queryKey: queryKeys.job.parts(job?.id ?? 0, taskId ?? 0),
    queryFn: () => listTaskParts(job!.id, taskId!),
    enabled: !!job && taskId != null && !writesAnywhere,
  })
  return useMemo(() => {
    if (!data || data.length === 0 || writesAnywhere || userId == null) return NONE
    return {
      limited: true,
      mine: data.filter(p => p.assigned_to === userId),
      allCompleted: data.every(p => p.status === 'completed'),
      lockReason: (position: number) => partLockReason(data, userId, position),
    }
  }, [data, userId, writesAnywhere])
}
