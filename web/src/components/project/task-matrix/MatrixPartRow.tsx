// One part of a split task in the Expand view, a row under its job: the
// part's segments in the file column, and under the task's step its
// linguist, then its due date and words. A part is selected with its task,
// so the row selects nothing itself.

import { CornerDownRight } from 'lucide-react'

import { cn } from '@/lib/utils'
import { partLabel, type SplitPartRow } from '@/lib/split-part-rows'
import type { MatrixColumn } from '@/lib/task-matrix'
import { PartLinguist, partWordsLabel } from './split-part-row'
import { PartStatus } from './task-cell-parts'
import { TruncatedText } from '@/components/ui/truncated-text'

/** Two text lines: the linguist, then the due date and words. */
export const PART_ROW_HEIGHT = 44

const CELL = 'border-b border-r border-gray-200 dark:border-gray-800'

export function MatrixPartRow({ item, columns, headColumns, ariaRowIndex, languageBorder }: {
  item: SplitPartRow
  columns: readonly MatrixColumn[]
  /** The sticky language and file columns, with their offsets. */
  headColumns: readonly { id: string; left: number }[]
  ariaRowIndex: number
  /** Draws the line under the language column: the run ends here. */
  languageBorder: boolean
}) {
  return (
    <tr style={{ height: PART_ROW_HEIGHT }} aria-rowindex={ariaRowIndex} data-testid={`task-part-row-${item.key}`}>
      <td aria-hidden="true" className={cn('sticky left-0 z-10 bg-card', CELL)} />
      {headColumns.map(c => (
        <th
          key={c.id}
          scope="row"
          style={{ left: c.left }}
          className={cn(
            'sticky z-10 bg-card px-2 text-left font-normal',
            CELL,
            c.id === 'language' && !languageBorder && 'border-b-transparent dark:border-b-transparent',
          )}
        >
          {c.id === 'file' && (
            <span className="flex min-w-0 items-center gap-1.5 pl-2 text-xs text-gray-600 dark:text-gray-400">
              <CornerDownRight className="size-3.5 shrink-0 text-gray-400 dark:text-gray-500" aria-hidden="true" />
              <TruncatedText>{partLabel(item.index, item.part)}</TruncatedText>
            </span>
          )}
        </th>
      ))}
      {columns.map(col => col.stepId === item.stepId ? (
        <td key={col.stepId} className={cn('px-2.5 py-1.5 align-top text-xs', CELL)} data-testid={`task-part-cell-${item.key}`}>
          <div className="flex h-full min-w-0 flex-col justify-between gap-1">
            <PartLinguist part={item.part} className="font-medium text-gray-900 dark:text-gray-100" />
            <div className="flex min-w-0 items-center justify-between gap-2 text-gray-500 dark:text-gray-400">
              <PartStatus part={item.part} />
              <span className="shrink-0 tabular-nums">{partWordsLabel(item.part)}</span>
            </div>
          </div>
        </td>
      ) : (
        <td key={col.stepId} className={CELL} />
      ))}
      <td aria-hidden="true" />
    </tr>
  )
}
