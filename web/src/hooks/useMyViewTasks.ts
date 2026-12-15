import { useMemo } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'

import { getFilteredView, type FilteredView, type FilteredViewTask } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { viewLockReason, viewPoll, viewWorking } from '@/lib/filtered-view'
import type { IndexRow } from '@/lib/editor-index'
import { invalidateJobsContext } from '@/lib/query-invalidation'
import { useViewsSettled } from './useViewsSettled'
import { useViewPoll } from './useViewPoll'

export interface MyViewTasks {
  /** The user writes only the rows of their own open tasks of the view (a
   *  linguist; managers write anywhere). */
  limited: boolean
  view: FilteredView | null
  /** The user's tasks of the view, open and completed, in task order. */
  mine: FilteredViewTask[]
  /** The task the editor works on: the one the Tasks card named, else the
   *  user's only open task; null when there is none to pick. */
  current: FilteredViewTask | null
  /** Several of the user's tasks are open and no card named one. */
  ambiguous: boolean
  /** Why the user may not write the row, or null when they may. */
  lockReason: (row: Pick<IndexRow, 'viewTaskId'>) => string | null
}

const NONE: MyViewTasks = { limited: false, view: null, mine: [], current: null, ambiguous: false, lockReason: () => null }

/** The filtered view tasks whose rows the multi-file editor lists, which its
 *  find and replace names: the task it was opened on, else a linguist's open
 *  tasks of the view; none for anyone else (every row). */
export function findViewTaskIds(viewTaskId: number | null, my: Pick<MyViewTasks, 'limited' | 'mine'>): number[] | undefined {
  if (viewTaskId != null) return [viewTaskId]
  if (!my.limited) return undefined
  const open = my.mine.filter(t => t.status === 'open').map(t => t.id)
  return open.length > 0 ? open : undefined
}

/** The filtered view the multi-file editor's files are joined in: the
 *  user's tasks of it (a manager may hold one too), the one to work on, and
 *  for a linguist the rows they may not write, by the view task the editor
 *  index names on each row. The server refuses those writes anyway
 *  (translation_outside_part). While the view is being created, cancelled
 *  or moving its files on it is read again, until it has. */
export function useMyViewTasks(viewId: number | null, userId: number | null, writesAnywhere: boolean, viewTaskId: number | null): MyViewTasks {
  const poll = useViewPoll()
  const { data, status } = useQuery({
    queryKey: queryKeys.filteredView.detail(viewId ?? 0, 'plain'),
    queryFn: () => getFilteredView(viewId!),
    enabled: viewId != null,
    refetchInterval: q => {
      const p = q.state.status !== 'error' && q.state.data != null ? viewPoll(q.state.data) : null
      return poll(p ? [p] : [])
    },
  })
  // Created, or cancelled and gone (the read fails): the rows changed, so
  // the editor reads its files again, and a cancelled view leaves them.
  const queryClient = useQueryClient()
  useViewsSettled(
    data && status !== 'error' && viewWorking(data) ? [data.id] : [],
    () => { if (data) invalidateJobsContext(queryClient, data.project_id, data.members.map(m => m.job_id)) },
  )
  return useMemo(() => {
    if (!data || userId == null) return NONE
    const mine = data.tasks.filter(t => t.assigned_to === userId)
    const open = mine.filter(t => t.status === 'open')
    const named = mine.find(t => t.id === viewTaskId)
    const current = named ?? (open.length === 1 ? open[0] : mine.length === 1 ? mine[0] : null)
    return {
      limited: !writesAnywhere,
      view: data,
      mine,
      current,
      ambiguous: current == null && open.length > 1,
      lockReason: writesAnywhere ? () => null : (row: Pick<IndexRow, 'viewTaskId'>) => viewLockReason(data, userId, row.viewTaskId),
    }
  }, [data, userId, writesAnywhere, viewTaskId])
}
