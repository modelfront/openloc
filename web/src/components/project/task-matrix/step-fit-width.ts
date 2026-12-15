// A step column's default width in the task matrix: wide enough for its
// longest vendor answer chip ("Proposed due: Nov 28", "Declined by <vendor>")
// beside the cell's word count, so the chip's text is never cut. Never
// narrower than the plain default, never wider than `max`; a width the user
// dragged wins over it (TaskMatrix).

import type { TaskMatrix } from '@/lib/task-matrix'
import { canvasTextMeasure } from '@/lib/text-width'
import { leadingAnswerChip, type AnswerViewer } from '@/lib/vendor-answer'

// A small chip's text is 10px medium; the word count is 12px.
const chipText = canvasTextMeasure(500, 10, 5.5)
const countText = canvasTextMeasure(400, 12, 6.5)
// The cell's padding (px-2.5 each side), the chip's own (px-1 each side),
// the gap to the word count, and the cell's border and state stripe.
const CELL_CHROME = 20 + 8 + 8 + 4

// The word count's digits are tabular, all one width: measure its shape
// ("0,000 words"), so the measurer caches a few shapes, not every count.
const countShape = (words: number) => `${words.toLocaleString().replace(/\d/g, '0')} words`

export function stepFitWidth(matrix: TaskMatrix, stepId: number, viewer: AnswerViewer, base: number, max: number): number {
  let width = base
  for (const row of matrix.rows) {
    const cell = row.cells[stepId]
    // A finished task shows its done date, never an answer.
    if (!cell || cell.state === 'completed' || cell.state === 'handed_in') continue
    const answer = leadingAnswerChip(cell.tasks.map(t => t.task), viewer)
    if (!answer) continue
    const need = Math.ceil(chipText(answer.chip.label) + countText(countShape(cell.words))) + CELL_CHROME
    if (need > width) width = need
  }
  return Math.min(max, width)
}
