import { describe, expect, it } from 'vitest'

import type { FilteredView, FilteredViewTask } from '@/api/filtered-views'
import { draftProblem, filteredViewBlockedReason, oneSelectionKind, rangeOverlaps, viewLockReason, viewNumbers, viewTaskLabel, wholeViews, type DraftViewTask, type ViewCandidate } from './filtered-view'

const candidate = (over: Partial<ViewCandidate> = {}): ViewCandidate => ({
  status: 'in_progress', stepType: 'human', workflowStepId: 1, targetLanguage: 'de', vendorOrgId: null, split: false, viewId: null, ...over,
})

describe('filteredViewBlockedReason', () => {
  it('accepts open human tasks of one step and language', () => {
    expect(filteredViewBlockedReason([candidate(), candidate()])).toBeNull()
  })
  it.each([
    ['another step', candidate({ workflowStepId: 2 }), 'one workflow step'],
    ['another language', candidate({ targetLanguage: 'fr' }), 'one target language'],
    ['an automated step', candidate({ stepType: 'ai' }), 'automated step'],
    ['a completed task', candidate({ status: 'completed' }), 'completed task'],
    ['a vendor task', candidate({ vendorOrgId: 4 }), 'vendor'],
    ['a task in a view', candidate({ viewId: 3 }), 'already in a view'],
    ['a split task', candidate({ split: true }), 'split into parts'],
  ])('refuses %s', (_name, second, text) => {
    expect(filteredViewBlockedReason([candidate(), second])).toContain(text)
  })
  it('refuses an empty selection', () => {
    expect(filteredViewBlockedReason([])).toContain('Select 1 to')
  })
})

describe('viewTaskLabel', () => {
  it('names each kind', () => {
    expect(viewTaskLabel({ kind: 'repetitions', min_match: null, max_match: null })).toBe('Repetitions')
    expect(viewTaskLabel({ kind: 'tm_match', min_match: 99, max_match: 101 })).toBe('TM match 99–101 %')
    expect(viewTaskLabel({ kind: 'tm_match', min_match: 100, max_match: 100 })).toBe('TM match 100 %')
    expect(viewTaskLabel({ kind: 'rest', min_match: null, max_match: null })).toBe('Not captured')
  })
})

describe('draftProblem', () => {
  const reps = { kind: 'repetitions' as const, min: null, max: null, assignedTo: null, deadline: null }
  it('needs a task', () => expect(draftProblem([])).toContain('Add a task'))
  it('checks TM ranges', () => {
    expect(draftProblem([{ ...reps, kind: 'tm_match', min: 50, max: 40 }])).toContain('Task 1')
    expect(draftProblem([{ ...reps, kind: 'tm_match', min: 0, max: 102 }])).toContain('Task 1')
    expect(draftProblem([{ ...reps, kind: 'tm_match', min: 0, max: 101 }])).toBeNull()
  })
  it('names the first task the preview finds empty', () => {
    expect(draftProblem([reps, reps], { tasks: [{ segments: 1, words: 1 }, { segments: 0, words: 0 }], rest: { segments: 0, words: 0 } }))
      .toContain('Task 2 has no segments')
  })
})

describe('viewLockReason', () => {
  const task = (id: number, kind: FilteredViewTask['kind'], who: number, name: string, status: FilteredViewTask['status']): FilteredViewTask => ({
    id, order: id, kind, min_match: kind === 'tm_match' ? 99 : null, max_match: kind === 'tm_match' ? 101 : null,
    assigned_to: who, assignee_name: name, deadline: null, status, completed_at: null,
  })
  const view: FilteredView = {
    id: 1, project_id: 1, target_language: 'de', workflow_step_id: 1, step_name: 'Translate', state: 'ready', failure_reason: null, done_at: null, created_at: '',
    members: [],
    tasks: [task(5, 'repetitions', 7, 'Ann', 'open'), task(6, 'tm_match', 8, 'Bob', 'open'), task(7, 'rest', 7, 'Ann', 'completed')],
  }
  it("lets the user write the rows of their open task", () => {
    expect(viewLockReason(view, 7, 5)).toBeNull()
  })
  it('names nobody on a row of another task, as a split task does', () => {
    expect(viewLockReason(view, 7, 6)).toBe("This segment isn't in your task of the view.")
    expect(viewLockReason(view, 7, 99)).toBe("This segment isn't in your task of the view.")
    expect(viewLockReason({ ...view, tasks: [{ ...view.tasks[1], assigned_to: null, assignee_name: null }] }, 7, 6))
      .toBe("This segment isn't in your task of the view.")
  })
  it('closes a completed task to its own linguist', () => {
    expect(viewLockReason(view, 7, 7)).toContain('You completed your task')
    expect(viewLockReason(view, 8, 7)).toBe("This segment isn't in your task of the view.")
  })
  it('leaves a row outside a ready view alone, and locks every row of a view that is not ready, saying why', () => {
    expect(viewLockReason(view, 7, undefined)).toBeNull()
    for (const row of [5, undefined]) {
      expect(viewLockReason({ ...view, state: 'creating' }, 7, row)).toBe('The view is being created. Its rows take edits once it is ready.')
      expect(viewLockReason({ ...view, state: 'cancelling' }, 7, row)).toBe('The view is being cancelled. Its rows take edits once it is gone.')
      expect(viewLockReason({ ...view, state: 'failed' }, 7, row)).toBe('The view could not be created. A manager can cancel it.')
    }
  })
})

describe('rangeOverlaps', () => {
  const tm = (min: number | null, max: number | null): DraftViewTask => ({ kind: 'tm_match', min, max, assignedTo: null, deadline: null })
  const rep: DraftViewTask = { kind: 'repetitions', min: null, max: null, assignedTo: null, deadline: null }

  it('warns on a later task whose range shares percents with an earlier one, naming them', () => {
    expect(rangeOverlaps([rep, tm(95, 101), tm(90, 99), tm(75, 89)])).toEqual([
      null,
      null,
      'Overlaps task 2 (95–99 %): those segments go to task 2.',
      null,
    ])
  })

  it('names one shared percent alone, and only the first earlier task it overlaps', () => {
    expect(rangeOverlaps([tm(100, 101), tm(90, 100), tm(80, 100)])).toEqual([
      null,
      'Overlaps task 1 (100 %): those segments go to task 1.',
      'Overlaps task 1 (100 %): those segments go to task 1.',
    ])
  })

  it('says nothing for touching ranges, repetitions or a range not filled in', () => {
    expect(rangeOverlaps([tm(95, 101), tm(85, 94), rep, tm(null, 99)])).toEqual([null, null, null, null])
  })
})

describe('oneSelectionKind', () => {
  // Tasks 1 and 2 are joined in a filtered view; 3 and 4 are not.
  const inView = (id: number) => id === 1 || id === 2
  const set = (...ids: number[]) => new Set(ids)

  it('drops the normal tasks when a view\'s tasks are ticked, and the reverse', () => {
    expect([...oneSelectionKind(set(3, 4), set(3, 4, 1, 2), inView)].sort()).toEqual([1, 2])
    expect([...oneSelectionKind(set(1, 2), set(1, 2, 3), inView)].sort()).toEqual([3])
  })

  it('keeps a selection of one kind as it is, and lets a removal through', () => {
    expect([...oneSelectionKind(set(3), set(3, 4), inView)].sort()).toEqual([3, 4])
    expect([...oneSelectionKind(set(1, 2, 3), set(1, 3), inView)].sort()).toEqual([1, 3])
  })

  it('keeps the normal tasks when one tick adds both kinds', () => {
    expect([...oneSelectionKind(set(), set(1, 3), inView)].sort()).toEqual([3])
  })
})

describe('viewNumbers', () => {
  it('numbers a step\'s views in the order they were made, whatever order they come in', () => {
    expect([...viewNumbers([12, 5, 9, 5])]).toEqual([[5, 1], [9, 2], [12, 3]])
  })
})

describe('wholeViews', () => {
  // View 5 joins tasks 1, 2 and 3; view 6 joins task 4; task 9 is in none.
  const views = new Map([[1, 5], [2, 5], [3, 5], [4, 6]])
  const joined = (viewId: number) => [...views].filter(([, v]) => v === viewId).map(([id]) => id)
  const pick = (prev: number[], next: number[]) =>
    [...wholeViews(new Set(prev), new Set(next), id => views.get(id), joined)].sort()

  it('ticks every task of a view when one of them is ticked', () => {
    expect(pick([], [2])).toEqual([1, 2, 3])
    expect(pick([9], [9, 4])).toEqual([4, 9])
  })

  it('unticks every task of a view when one of them is unticked', () => {
    expect(pick([1, 2, 3, 4], [1, 3, 4])).toEqual([4])
  })

  it('leaves tasks in no view as they are', () => {
    expect(pick([], [9])).toEqual([9])
  })
})
