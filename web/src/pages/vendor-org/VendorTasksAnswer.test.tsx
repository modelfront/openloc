// The vendor's Tasks page for tasks that wait for its answer: the "To answer"
// tab, the chip, no editor link, and Accept / Decline / Propose deadline.

import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { UserProfile, VendorTask } from '../../api'
import { renderAtRoute } from '@/test/router'
import { formatDayMonth } from '@/lib/datetime-format'

// The calendar is not what these tests are about: a plain field stands in.
vi.mock('@/components/ui/deadline-picker', () => ({
  DeadlinePicker: ({ onChange, 'data-testid': testId }: { onChange: (v: string | null) => void; 'data-testid'?: string }) => (
    <button type="button" data-testid={testId} onClick={() => onChange('2099-01-02T17:00:00.000Z')}>pick</button>
  ),
}))

const me = vi.fn()
const listTasks = vi.fn()
const accept = vi.fn()
const decline = vi.fn()
const propose = vi.fn()
vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  getMe: () => me(),
  getVendorReadyCount: () => Promise.resolve(0),
  getVendorAnswerCount: () => Promise.resolve(1),
  listVendorTasks: (...a: unknown[]) => listTasks(...a),
  acceptVendorTasks: (...a: unknown[]) => accept(...a),
  declineVendorTasks: (...a: unknown[]) => decline(...a),
  proposeVendorDeadline: (...a: unknown[]) => propose(...a),
}))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

import VendorTasksPage from './VendorTasksPage'

const waiting = (over: Partial<VendorTask> = {}): VendorTask => ({
  step_assignment_id: 5, step_status: 'in_progress', deadline: null, is_current: true,
  job_id: 9, target_language: 'de', word_count: 100, translated_count: 0, total_count: 10,
  file_id: 3, file_name: 'guide.docx', project_id: 2, project_name: 'Handbook', source_language: 'en',
  step_name: 'Translation', is_last_step: false, assigned_to: null, assignee_name: '',
  vendor_ready_at: null, ready_by_name: '', vendor_ready_note: null,
  vendor_returned_at: null, vendor_returned_from: null, returned_from_name: '', vendor_return_reason: null, vendor_return_note: null,
  vendor_answer: 'waiting', vendor_proposed_deadline: null, vendor_sent_at: '2026-11-18T09:00:00Z', ...over,
})

const manager = { id: 1, role: 'project_manager', tenant_kind: 'vendor', tenant_name: 'Vendor One', client_org_name: 'Client Org' } as UserProfile

beforeEach(() => {
  me.mockReset().mockResolvedValue(manager)
  listTasks.mockReset().mockResolvedValue({ data: [waiting()], cursor: '', has_more: false })
  accept.mockReset().mockResolvedValue({ answered: 1 })
  decline.mockReset().mockResolvedValue({ answered: 1 })
  propose.mockReset().mockResolvedValue({ answered: 1 })
})

const open = () => renderAtRoute(<VendorTasksPage />, { url: '/tasks/answer', path: '/tasks/answer' })

describe('VendorTasksPage, tasks to answer', () => {
  it('lists the tasks waiting for an answer, with the count on the tab and no editor link', async () => {
    open()
    expect(await screen.findByTestId('vendor-task-answer-5')).toHaveTextContent('Waiting for your answer')
    expect(listTasks).toHaveBeenCalledWith('answer', '')
    expect(await screen.findByRole('link', { name: 'To answer (1)' })).toBeInTheDocument()
    // Nobody opens a task the vendor has not accepted.
    expect(screen.queryByTestId('vendor-task-open-5')).toBeNull()
  })

  it('accepts a task', async () => {
    open()
    await userEvent.click(await screen.findByTestId('vendor-task-5-accept'))
    await waitFor(() => expect(accept).toHaveBeenCalledWith([5]))
  })

  it('declines only with a reason', async () => {
    open()
    await userEvent.click(await screen.findByTestId('vendor-task-5-decline'))
    expect(await screen.findByTestId('vendor-decline-confirm')).toHaveAttribute('aria-disabled', 'true')
    await userEvent.type(screen.getByTestId('vendor-decline-reason'), 'No reviewer this week')
    await userEvent.click(screen.getByTestId('vendor-decline-confirm'))
    await waitFor(() => expect(decline).toHaveBeenCalledWith([5], 'No reviewer this week'))
  })

  it('titles the Assign window Accept and assign for a task waiting for the answer', async () => {
    open()
    await userEvent.click(await screen.findByTestId('vendor-task-assign-5'))
    expect(await screen.findByRole('heading', { name: 'Accept and assign task' })).toBeInTheDocument()
  })

  it('has no Set due date in the bar: Assign sets the date', async () => {
    open()
    await userEvent.click(await screen.findByTestId('vendor-task-select-5'))
    expect(screen.getByTestId('vendor-tasks-assign')).toBeInTheDocument()
    expect(screen.queryByTestId('vendor-tasks-due-date')).toBeNull()
  })

  it('declines on Enter in the one-line reason, not before a reason is typed', async () => {
    open()
    await userEvent.click(await screen.findByTestId('vendor-task-5-decline'))
    const reason = await screen.findByTestId('vendor-decline-reason')
    expect(reason.tagName).toBe('INPUT')
    await userEvent.type(reason, '   {Enter}')
    expect(decline).not.toHaveBeenCalled()
    await userEvent.type(reason, 'No reviewer{Enter}')
    await waitFor(() => expect(decline).toHaveBeenCalledWith([5], 'No reviewer'))
  })

  it.each([
    ['while it is composing', { isComposing: true }],
    ['that ends its composition (Safari)', { isComposing: false, keyCode: 229 }],
  ])('does not decline on Enter for an input method %s', async (_name, state) => {
    open()
    await userEvent.click(await screen.findByTestId('vendor-task-5-decline'))
    const reason = await screen.findByTestId('vendor-decline-reason')
    fireEvent.change(reason, { target: { value: 'レビュー担当' } })
    fireEvent.keyDown(reason, { key: 'Enter', ...state })
    // The plain Enter after it declines once: the composing one did not.
    fireEvent.keyDown(reason, { key: 'Enter' })
    await waitFor(() => expect(decline).toHaveBeenCalledWith([5], 'レビュー担当'))
    expect(decline).toHaveBeenCalledTimes(1)
  })

  it('proposes a deadline for several ticked tasks at once', async () => {
    listTasks.mockResolvedValue({ data: [waiting(), waiting({ step_assignment_id: 6, job_id: 10 })], cursor: '', has_more: false })
    open()
    await userEvent.click(await screen.findByTestId('vendor-task-select-5'))
    await userEvent.click(screen.getByTestId('vendor-task-select-6'))
    await userEvent.click(screen.getByTestId('vendor-tasks-propose'))
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('Propose a deadline for 2 tasks')).toBeInTheDocument()
    await userEvent.click(within(dialog).getByTestId('vendor-propose-deadline'))
    await userEvent.click(within(dialog).getByTestId('vendor-propose-confirm'))
    await waitFor(() => expect(propose).toHaveBeenCalledWith([5, 6], '2099-01-02T17:00:00.000Z'))
  })

  it('keeps Assign away from a task whose proposed deadline waits for the client', async () => {
    listTasks.mockResolvedValue({ data: [waiting({ vendor_answer: 'proposed', vendor_proposed_deadline: '2099-01-02T17:00:00Z' })], cursor: '', has_more: false })
    open()
    expect(await screen.findByTestId('vendor-task-answer-5')).toHaveTextContent(`Proposed due: ${formatDayMonth('2099-01-02T17:00:00Z')}`)
    expect(screen.queryByTestId('vendor-task-assign-5')).toBeNull()
    await userEvent.click(screen.getByTestId('vendor-task-select-5'))
    expect(screen.getByTestId('vendor-tasks-assign')).toHaveAttribute('aria-disabled', 'true')
  })
})
