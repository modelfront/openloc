// What a part of a split task shows, shared by its row in the step tables,
// its row in the Expand view and the parts chip's hover.

import { formatDayMonth } from '@/lib/datetime-format'
import { count } from '@/lib/plural'
import type { CellPart } from '@/lib/task-matrix'
import { TruncatedText } from '@/components/ui/truncated-text'

/** "703 words", or "—" when the task list did not carry them. */
export const partWordsLabel = (p: CellPart) => (p.words == null ? '—' : count(p.words, 'word'))

/** "703" under a Words header, as the task's own row shows it; "—" when not loaded. */
export const partWordsNumber = (p: CellPart) => (p.words == null ? '—' : p.words.toLocaleString())

/** Completed, its due date, or "No due date": a part, or any task that has
 *  a due date and may be completed. */
export const partDueLabel = (p: Pick<CellPart, 'completed' | 'deadline'>) =>
  p.completed ? 'Completed' : p.deadline ? `Due ${formatDayMonth(p.deadline)}` : 'No due date'

/** The part's linguist, or "Unassigned" in italics; a long name is cut, its
 *  full text in a tooltip. */
export function PartLinguist({ part, className }: { part: CellPart; className?: string }) {
  return (
    <span className="flex min-w-0" data-testid="task-part-linguist">
      <TruncatedText className={part.name ? className : `${className ?? ''} text-gray-400 italic dark:text-gray-500`}>
        {part.name ?? 'Unassigned'}
      </TruncatedText>
    </span>
  )
}
