import { describe, it, expect, afterEach, beforeEach } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { handoffSeenKey, TaskNoteChips } from './TaskNoteChips'
import { TooltipProvider } from '@/components/ui/tooltip'
import type { JobStepAssignment } from '../api'
import type { CurrentTask } from '../lib/current-task'

afterEach(cleanup)
beforeEach(() => localStorage.clear())

function step(overrides: Partial<JobStepAssignment> = {}): JobStepAssignment {
  return {
    id: 2, job_id: 1, workflow_step_id: 102, assigned_to: null, status: 'in_progress', started_at: null,
    completed_at: null, created_at: '2026-09-01T00:00:00Z', step_name: 'Review', step_order: 1,
    role_required: 'linguist', step_type: 'hybrid', ai_router_id: null, assignee_name: null, assignee_email: null,
    rejection_reason: '', handoff_note: null, deadline: null, ...overrides,
  }
}

const translation = step({ id: 1, step_order: 0, step_name: 'Translation', status: 'completed' })

function renderChips(current: JobStepAssignment, mode: CurrentTask['mode'] = 'editable') {
  render(<TooltipProvider><TaskNoteChips task={{ mode, step: current }} steps={[translation, current]} /></TooltipProvider>)
}

describe('TaskNoteChips', () => {
  it('the hand-off comment is a chip named after the step before; it opens by itself the first time', async () => {
    const current = step({ handoff_note: 'Please check terminology\nsection 2' })
    renderChips(current)
    expect(screen.getByTestId('task-handoff-chip')).toHaveTextContent('Comment from Translation')
    const note = await screen.findByTestId('task-handoff-note')
    expect(note).toHaveTextContent('Comment from the previous step')
    expect(screen.getByText(/Please check terminology/).textContent).toBe('Please check terminology\nsection 2')
  })

  it('once closed, the comment stays a chip on the next visit and opens on click', async () => {
    const current = step({ handoff_note: 'Please check terminology' })
    renderChips(current)
    await screen.findByTestId('task-handoff-note')
    await userEvent.keyboard('{Escape}')
    expect(localStorage.getItem(handoffSeenKey(current.id, 'Please check terminology'))).toBe('1')
    cleanup()
    renderChips(current)
    expect(screen.queryByTestId('task-handoff-note')).toBeNull()
    await userEvent.click(screen.getByTestId('task-handoff-chip'))
    expect(await screen.findByTestId('task-handoff-note')).toHaveTextContent('Please check terminology')
  })

  it('an automated step between only passed the comment on: the chip names the step that wrote it', () => {
    localStorage.setItem(handoffSeenKey(2, 'Check terms'), '1')
    const current = step({ step_order: 2, handoff_note: 'Check terms' })
    const ai = step({ id: 3, step_order: 1, step_name: 'Auto QE+APE', step_type: 'ai', status: 'completed' })
    render(<TooltipProvider><TaskNoteChips task={{ mode: 'editable', step: current }} steps={[translation, ai, current]} /></TooltipProvider>)
    expect(screen.getByTestId('task-handoff-chip')).toHaveTextContent('Comment from Translation')
  })

  it('a new comment on the same task opens by itself again', async () => {
    localStorage.setItem(handoffSeenKey(2, 'Old comment'), '1')
    renderChips(step({ handoff_note: 'New comment' }))
    expect(await screen.findByTestId('task-handoff-note')).toHaveTextContent('New comment')
  })

  it('a new comment while the editor stays open opens by itself too', async () => {
    const first = step({ handoff_note: 'First comment' })
    const ui = (current: JobStepAssignment) =>
      <TooltipProvider><TaskNoteChips task={{ mode: 'editable', step: current }} steps={[translation, current]} /></TooltipProvider>
    const { rerender } = render(ui(first))
    await screen.findByTestId('task-handoff-note')
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByTestId('task-handoff-note')).toBeNull()
    rerender(ui(step({ handoff_note: 'Second comment' })))
    expect(await screen.findByTestId('task-handoff-note')).toHaveTextContent('Second comment')
  })

  it('the last AI run is a chip with the counts; its popover lists why segments were skipped', async () => {
    renderChips(step({ ai_last_run: { sent: 17, skipped: [
      { reason: 'empty', type: 'untranslated', count: 23 },
      { reason: 'approved', type: 'file_import', count: 88 },
    ] } }))
    const chip = screen.getByTestId('task-ai-run-chip')
    expect(chip).toHaveTextContent('17 sent · 111 skipped')
    expect(screen.queryByTestId('task-ai-run-note')).toBeNull()
    await userEvent.click(chip)
    const note = await screen.findByTestId('task-ai-run-note')
    expect(note).toHaveTextContent('17 sent to the AI')
    expect(note).toHaveTextContent('88 approved (File import)')
    expect(note).toHaveTextContent('23 empty')
  })

  it('a run that sent nothing says so on the chip', () => {
    renderChips(step({ ai_last_run: { sent: 0, skipped: [{ reason: 'already_scored', type: 'mt', count: 3 }] } }))
    expect(screen.getByTestId('task-ai-run-chip')).toHaveTextContent('Nothing sent · 3 skipped')
  })

  it('no chips without a comment or a run, or once the task is no longer in progress', () => {
    renderChips(step())
    expect(screen.queryByTestId('task-handoff-chip')).toBeNull()
    expect(screen.queryByTestId('task-ai-run-chip')).toBeNull()
    cleanup()
    renderChips(step({ status: 'completed', handoff_note: 'Old', ai_last_run: { sent: 1, skipped: [] } }), 'read_only')
    expect(screen.queryByTestId('task-handoff-chip')).toBeNull()
    expect(screen.queryByTestId('task-ai-run-chip')).toBeNull()
  })
})
