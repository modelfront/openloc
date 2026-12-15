import { deadlineChipProps, type DeadlineBand } from '../../lib/deadline'
import { cn } from '@/lib/utils'
import { chipTextClass } from '@/components/ui/chip'
import { Hint } from '@/components/ui/tooltip'

// Overdue and due within 24 hours take their chip colour; every other
// deadline is grey, like the rest of the row.
const COLOURED_BANDS: ReadonlySet<DeadlineBand> = new Set(['overdue', 'approaching'])

/** The deadline as plain text, in the same style as the row's Step and Assignee. */
export function DeadlineText({ deadline }: { deadline: string | null }) {
  const d = deadlineChipProps(deadline, { exact: true })
  return (
    <Hint label={d.tooltip}>
      <span
        className={cn('shrink-0 text-xs', COLOURED_BANDS.has(d['data-band']) ? chipTextClass(d.color) : 'text-gray-500')}
        data-band={d['data-band']}
        data-testid={d['data-testid']}
      >
        {d.children}
      </span>
    </Hint>
  )
}
