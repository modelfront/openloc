// A task joined in a filtered view has no linguist of its own: a step table
// leaves its Assignee empty (step-view-groups), and the Expand view shows the
// view's chip, whose menu lists the view's tasks and offers no action.
import { createContext, useContext, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChevronDown } from 'lucide-react'

import { getFilteredView } from '@/api'
import type { CellView } from '@/lib/task-matrix'
import { queryKeys } from '@/lib/query-keys'
import { count } from '@/lib/plural'
import { viewBusy, viewBusyLabel, viewTaskLabel } from '@/lib/filtered-view'
import { DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuLabel, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import { partDueLabel } from './split-part-row'
import { ViewChipButton } from './view-chip'

/** The project whose filtered views the viewer manages (a manager on the
 *  project's Tasks tab), or null: they tick a view's tasks and act on them. */
export const ViewManagerContext = createContext<number | null>(null)

/** True inside a step table on the Tasks tab, where a view's files are
 *  grouped under one row and a joined file's Assignee stays empty. */
export const StepTableContext = createContext(false)

/** How far the view is, after its name on the joined task's chip. */
function viewDetail(view: CellView): string {
  if (viewBusy(view.state)) return viewBusyLabel(view.state)
  if (view.state === 'failed') return 'failed'
  return `${view.done}/${count(view.names.length, 'task')} done`
}

/** A joined task's Assignee: nothing in a step table, the view's menu in
 *  the Expand view. */
export function FilteredViewAssignee({ view }: { view: CellView }) {
  return useContext(StepTableContext) ? null : <FilteredViewMenu view={view} />
}

/** The "View 1 · 1/3 tasks done" chip with a menu of the view's tasks. */
function FilteredViewMenu({ view }: { view: CellView }) {
  const [menuOpen, setMenuOpen] = useState(false)
  const people = [...new Set(view.names.map(n => n ?? 'Unassigned'))]
  const tasksQ = useQuery({
    queryKey: queryKeys.filteredView.detail(view.id, 'plain'),
    queryFn: () => getFilteredView(view.id),
    enabled: menuOpen,
  })
  return (
    // The cell under the chip selects itself on a click or on Enter; a press
    // on the chip or in its menu stays here.
    <span
      className="inline-flex min-w-0 max-w-full"
      onClick={e => e.stopPropagation()}
      onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') e.stopPropagation() }}
    >
      <DropdownMenu open={menuOpen} onOpenChange={setMenuOpen}>
        <DropdownMenuTrigger render={
          <ViewChipButton
            number={view.number}
            detail={viewDetail(view)}
            className={cn('min-w-0 max-w-full', viewBusy(view.state) && 'animate-pulse')}
            tooltip={view.failure ?? undefined}
            data-testid="task-cell-view"
            data-state={view.state}
          />
        }>
          <ChevronDown aria-hidden="true" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" data-testid="task-cell-view-menu">
          <DropdownMenuGroup>
            <DropdownMenuLabel>
              {view.state === 'failed'
                ? `The view could not be created: ${view.failure ?? ''}`
                : `In a view with ${count(view.names.length, 'task')}: ${people.join(', ')}`}
            </DropdownMenuLabel>
          </DropdownMenuGroup>
          <DropdownMenuGroup>
            {(tasksQ.data?.tasks ?? []).map(t => (
              <DropdownMenuLabel key={t.id} className="font-normal">
                <span className="flex w-full items-center gap-2" data-testid={`task-cell-view-task-${t.id}`}>
                  <span className="font-medium">{viewTaskLabel(t)}</span>
                  <span className={t.assignee_name ? undefined : 'italic'}>{t.assignee_name ?? 'Unassigned'}</span>
                  <span className="ml-auto text-muted-foreground">
                    {t.status === 'completed' ? 'Completed' : `Open · ${partDueLabel({ completed: false, deadline: t.deadline })}`}
                  </span>
                </span>
              </DropdownMenuLabel>
            ))}
          </DropdownMenuGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </span>
  )
}
