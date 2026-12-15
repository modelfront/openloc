// A step table's rows on Tasks when the step has a filtered view: the joined
// files of each view together under one group row (one box that selects
// them all, unless the view is being cancelled, the "View 1" chip, how many
// files, and Show views, which switches the step to its Views list), then
// the files in no view under the "Other tasks" chip. Views come by number
// (the order they were made); the order inside a group is the table's own.
import type { ReactNode } from 'react'
import type { DataTableGroupBy } from '@/components/ui/data-table'
import { TextLink } from '@/components/ui/text-link'
import { Hint } from '@/components/ui/tooltip'
import { Chip, chipTextClass } from '@/components/ui/chip'
import { count } from '@/lib/plural'
import { viewBusy, viewBusyLabel } from '@/lib/filtered-view'
import type { CellView } from '@/lib/task-matrix'
import { ViewChip } from './view-chip'

const OTHER = 'files'

/** The rows ordered by group, and the table's groupBy. `viewOf` is the view
 *  a row's task is joined in, if any. */
export function viewGroups<T>(
  items: readonly T[],
  viewOf: (item: T) => CellView | null,
  isFile: (item: T) => boolean,
  /** Shows the step's Views list, pointing at this view. */
  showViews: (viewId: number) => void,
  /** The box that selects a view's files, given its rows. */
  selectBox: (rows: T[]) => ReactNode,
): { items: T[]; groupBy: DataTableGroupBy<T> } {
  const key = (item: T) => {
    const v = viewOf(item)
    return v == null ? OTHER : `view-${v.id}`
  }
  // Views by their number on the step, the other files last.
  const views = new Map(items.flatMap(i => {
    const v = viewOf(i)
    return v ? [[v.id, v.number] as const] : []
  }))
  const order = [...[...views].sort((a, b) => a[1] - b[1]).map(([id]) => `view-${id}`), OTHER]
  const grouped = order.flatMap(k => items.filter(i => key(i) === k))
  return {
    items: grouped,
    groupBy: {
      key,
      header: (k, rows) => {
        const files = rows.filter(isFile).length
        if (k === OTHER) return <Chip data-testid="other-tasks-chip">Other tasks</Chip>
        const view = viewOf(rows[0])
        return (
          <span className="flex items-center gap-3 text-xs">
            {view?.state !== 'cancelling' && selectBox(rows)}
            {view && <ViewChip number={view.number} />}
            <span className="text-muted-foreground">{count(files, 'file')}</span>
            {view && viewBusy(view.state) && <span className="animate-pulse text-muted-foreground">{viewBusyLabel(view.state)}</span>}
            {view?.state === 'failed' && (
              <Hint label={view.failure ?? undefined}>
                <span className={chipTextClass('red')} tabIndex={0}>failed</span>
              </Hint>
            )}
            {view && <TextLink onClick={() => showViews(view.id)}>Show views</TextLink>}
          </span>
        )
      },
    },
  }
}
