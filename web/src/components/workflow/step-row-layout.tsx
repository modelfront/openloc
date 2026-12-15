// The columns of a row in the step editor: grip, number, step, default
// assignee and, on a project with a choice of target languages, the languages
// the step runs for; then, on a project, the deadline column and the delete
// column. Every line that belongs to a step sits on them (its own row, the
// headings, the lines for a language's own date), so they line up.
import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

// Full literals, never assembled: the Tailwind scanner only emits classes it
// can read verbatim from the source. Fixed tracks, never `auto`: each line is
// its own grid, so a content-sized track would drift line to line.
const GRID_COLS = 'grid-cols-[1.5rem_1.5rem_minmax(12rem,1.3fr)_minmax(8rem,1fr)]'
// With the languages a step runs for as a fifth column.
const GRID_COLS_LANGS = 'grid-cols-[1.5rem_1.5rem_minmax(11rem,1.3fr)_minmax(8rem,1fr)_minmax(8.5rem,0.9fr)]'

/** A date's cell at the right of a row. w-30 (7.5rem) fits the longest chip
 *  ("Due Sep 30, 2027") and no more, or the slack shows as a gap before it. */
export const DATE_CELL = 'flex w-30 shrink-0 justify-end'

export function StepRowLine({ withLanguages, children, deadline, end, heading = false, className, id, 'data-testid': testId }: {
  /** The languages column is there. */
  withLanguages: boolean
  /** The grid's cells, in column order. */
  children: ReactNode
  /** The deadline column; `undefined` outside a project, which has none. */
  deadline?: ReactNode
  /** The delete column. */
  end?: ReactNode
  /** Column names: text, so no control height is held. */
  heading?: boolean
  className?: string
  id?: string
  'data-testid'?: string
}) {
  return (
    <div className={cn('flex gap-2', heading ? 'items-end' : 'items-start', className)} id={id} data-testid={testId}>
      <div className={cn('grid min-w-0 flex-1 gap-2', !heading && 'items-center', withLanguages ? GRID_COLS_LANGS : GRID_COLS)}>
        {children}
      </div>
      {deadline !== undefined && (
        <div className={cn('flex min-w-40 items-center justify-end', !heading && 'min-h-input')}>{deadline}</div>
      )}
      <span className={cn('flex w-7 shrink-0 items-center justify-center', !heading && 'h-input')}>{end}</span>
    </div>
  )
}
