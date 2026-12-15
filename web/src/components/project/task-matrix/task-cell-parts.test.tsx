// The Assignee cell of a task split into parts: a chip counts the parts and
// the done ones, and its hover lists each part with its words.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

import type { MatrixCell, MatrixColumn } from '@/lib/task-matrix'
import { expectTooltip } from '@/test/tooltip'
import { TaskAssignee } from './task-cell-parts'

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

const renderCell = (c: MatrixCell) => render(
  <QueryClientProvider client={new QueryClient()}>
    <TaskAssignee cell={c} column={column} />
  </QueryClientProvider>,
)

const column: MatrixColumn = { stepId: 1, name: 'Translation', order: 0, type: 'human' }

function cell(over: Partial<MatrixCell>): MatrixCell {
  return {
    key: 'job:1|1', rowKey: 'job:1', stepId: 1, tasks: [], view: null, dimmed: false, state: 'in_progress',
    assignees: [], unassigned: 0, parts: null, deadline: null, completedAt: null, words: 0, segments: 0,
    done: 0, total: 1, errors: [], sentBack: 0, rejectionReasons: [], handoffNotes: [], ...over,
  }
}

describe('TaskAssignee — a split task', () => {
  const split = cell({
    assignees: [{ name: 'Zoe', count: 1, vendor: false }, { name: 'Bob', count: 1, vendor: false }],
    parts: [
      { from: 1, to: 20, name: 'Zoe', completed: true, deadline: null, words: 134 },
      { from: 21, to: null, name: 'Bob', completed: false, deadline: '2026-09-27T09:00:00Z', words: 1250 },
      { from: 41, to: null, name: null, completed: false, deadline: null, words: 7 },
    ].map((p, i, all) => (i < all.length - 1 ? { ...p, to: all[i + 1].from - 1 } : p)),
  })

  it('shows only the parts and the done ones, no linguist', () => {
    renderCell(split)
    expect(screen.getByTestId('task-cell-assignee')).toHaveTextContent(/^3 parts · 1 done$/)
  })

  it('lists each part on hover: segments, words, linguist, and done or its due date', async () => {
    renderCell(split)
    const chip = screen.getByTestId('task-cell-parts')
    await expectTooltip(chip, /1–20\s*134 words\s*Zoe\s*Completed/)
    await expectTooltip(chip, /21–40\s*1,250 words\s*Bob\s*Due /)
    await expectTooltip(chip, /From 41\s*7 words\s*Unassigned\s*No due date/)
  })

  it('shows a task that is not split as before', () => {
    renderCell(cell({ assignees: [{ name: 'Ann', count: 1, vendor: false }] }))
    expect(screen.getByTestId('task-cell-assignee')).toHaveTextContent('Ann')
    expect(screen.queryByTestId('task-cell-parts')).toBeNull()
  })
})
