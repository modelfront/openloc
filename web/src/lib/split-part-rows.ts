// The parts of a split task, drawn as rows under their job in the Tasks tab's
// step tables and in the Expand view, so a manager sees each part's linguist
// without hovering.
import type { ListProjectPartWordsRow } from '@/types/generated'
import type { ProjectTask } from '@/api'
import type { CellPart, MatrixRow } from './task-matrix'

export interface SplitPartRow {
  key: string
  /** The job row the part belongs to. */
  parent: MatrixRow
  stepId: number
  /** 0-based, in file order. */
  index: number
  part: CellPart
}

/** The part rows of a job: for each of the given steps whose cell holds one
 *  split task, its parts in file order. */
export function splitPartRows(row: MatrixRow, stepIds: readonly number[]): SplitPartRow[] {
  return stepIds.flatMap(stepId => {
    const cell = row.cells[stepId]
    if (!cell?.parts) return []
    return cell.parts.map((part, index) => ({ key: `${row.key}:${stepId}:${index}`, parent: row, stepId, index, part }))
  })
}

/** "Segments 1–4", "Segment 5" or "Segments 9 to end". */
export const partRange = (p: CellPart) =>
  p.to == null ? `Segments ${p.from} to end` : p.from === p.to ? `Segment ${p.from}` : `Segments ${p.from}–${p.to}`

/** "Part 1 · Segments 1–58"; the last part runs to the end of the file. */
export function partLabel(index: number, p: CellPart): string {
  return `Part ${index + 1} · ${partRange(p)}`
}

/** The tasks with each split task's part words filled in, in part order;
 *  a task whose words have not loaded keeps none, and its rows say "—". */
export function withPartWords(tasks: ProjectTask[], rows: readonly ListProjectPartWordsRow[] | undefined): ProjectTask[] {
  if (!rows || rows.length === 0) return tasks
  const byTask = new Map<number, Map<number, number>>()
  for (const r of rows) {
    if (!byTask.has(r.task_id)) byTask.set(r.task_id, new Map())
    byTask.get(r.task_id)!.set(r.start_position, r.words)
  }
  return tasks.map(t => {
    const words = byTask.get(t.id)
    if (!words || !t.part_starts?.every(s => words.has(s))) return t
    return { ...t, part_words: t.part_starts.map(s => words.get(s)!) }
  })
}
