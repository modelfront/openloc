import { describe, it, expect } from 'vitest'

import type { ProjectTask } from '@/api'
import { buildTaskMatrix } from '@/lib/task-matrix'
import { makeJob } from '@/test/fixtures/job'
import { makeProjectTask } from '@/test/fixtures/project-task'
import { stepFitWidth } from './step-fit-width'

const STEP = { workflow_step_id: 100, step_name: 'translate', step_order: 0 }
const BASE = 190
const MAX = 360
const active = { id: 1, step_name: 'translate', step_order: 0, status: 'in_progress', is_last_step: true, is_first_step: true, is_ai_step: false, deadline: null }

const widthFor = (task: Partial<ProjectTask>) => {
  const matrix = buildTaskMatrix(
    [makeJob({ id: 1, file_id: 10, file_name: 'a.docx', target_language: 'de', word_count: 12345, workflow_step: active })],
    [makeProjectTask({ id: 1, job_id: 1, ...STEP, status: 'in_progress', ...task })],
    {},
  )
  return stepFitWidth(matrix, 100, 'client', BASE, MAX)
}

describe('stepFitWidth', () => {
  it('keeps the default for a step with no vendor answer', () => {
    expect(widthFor({ assigned_to: 7, assignee_name: 'Ann' })).toBe(BASE)
  })

  it('widens a step whose cell shows a proposed due date beside its word count', () => {
    const w = widthFor({ vendor_org_id: 3, vendor_org_name: 'Acme', vendor_answer: 'proposed', vendor_proposed_deadline: '2099-11-28T17:00:00Z' })
    expect(w).toBeGreaterThan(BASE)
    expect(w).toBeLessThanOrEqual(MAX)
  })

  it('stops at the most it may take, for a long vendor name', () => {
    expect(widthFor({ vendor_answer: 'declined', declined_by_vendor_name: 'A vendor organization with a very long name indeed' })).toBe(MAX)
  })

  it('ignores a finished task, which shows its done date', () => {
    expect(widthFor({ status: 'completed', completed_at: '2026-09-03T00:00:00Z', vendor_org_id: 3, vendor_org_name: 'Acme', vendor_answer: 'proposed', vendor_proposed_deadline: '2099-11-28T17:00:00Z' })).toBe(BASE)
  })
})
