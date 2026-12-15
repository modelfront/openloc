import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import type { UserProfile, VendorTask } from '../../api'
import { renderAtRoute } from '@/test/router'

vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

const me = vi.fn()
const listTasks = vi.fn()
const candidates = vi.fn()
const assign = vi.fn()
const complete = vi.fn()
const sendBack = vi.fn()
const setDue = vi.fn()
const internalThreads = vi.fn()
const returnedCount = vi.fn()
vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  getMe: () => me(),
  getVendorReadyCount: () => Promise.resolve(2),
  getVendorReturnedCount: () => returnedCount(),
  completeEditorScope: (...a: unknown[]) => complete(...a),
  sendBackVendorTasks: (...a: unknown[]) => sendBack(...a),
  listVendorTasks: (...a: unknown[]) => listTasks(...a),
  listAssignCandidates: (...a: unknown[]) => candidates(...a),
  assignVendorTasks: (...a: unknown[]) => assign(...a),
  setVendorTaskDueDate: (...a: unknown[]) => setDue(...a),
  getVendorInternalThreads: (...a: unknown[]) => internalThreads(...a),
}))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

import VendorTasksPage from './VendorTasksPage'
import { pickDeadline, PICKER_FLOW_TIMEOUT } from '@/test/deadline-picker'

const task = (over: Partial<VendorTask> = {}): VendorTask => ({
  step_assignment_id: 5, step_status: 'in_progress', deadline: null, is_current: true,
  job_id: 9, target_language: 'de', word_count: 100, translated_count: 0, total_count: 10,
  file_id: 3, file_name: 'guide.docx', project_id: 2, project_name: 'Handbook', source_language: 'en',
  step_name: 'Translation', is_last_step: false, assigned_to: null, assignee_name: '',
  vendor_ready_at: null, ready_by_name: '', vendor_ready_note: null,
  vendor_returned_at: null, vendor_returned_from: null, returned_from_name: '', vendor_return_reason: null, vendor_return_note: null,
  vendor_answer: 'accepted', vendor_proposed_deadline: null, vendor_sent_at: null, ...over,
})

const profile = (role: string) => ({ id: 1, role, tenant_kind: 'vendor', tenant_name: 'Vendor One', client_org_name: 'Client Org' }) as UserProfile

beforeEach(() => {
  listTasks.mockReset().mockResolvedValue({ data: [task()], cursor: '', has_more: false })
  candidates.mockReset().mockResolvedValue([
    { id: 7, name: 'Lina', email: 'lina@vendor.test', role: 'linguist', qualified: true, reasons: [] },
  ])
  assign.mockReset().mockResolvedValue({ assigned: 1, user_id: 7 })
  complete.mockReset()
  sendBack.mockReset().mockResolvedValue({ sent_back: 1 })
  setDue.mockReset().mockResolvedValue({ updated: 1, due_date: null })
  internalThreads.mockReset().mockResolvedValue([])
  returnedCount.mockReset().mockResolvedValue(0)
})

const ready = (over: Partial<VendorTask> = {}) => task({
  assigned_to: 7, assignee_name: 'Lina', vendor_ready_at: '2026-11-11T10:00:00Z', ready_by_name: 'Lina',
  vendor_ready_note: 'Watch the brand names', ...over,
})

describe('VendorTasksPage', () => {
  it('lists members in the server order: how each fits the task, and whoever is refused greyed out with why', async () => {
    // Best match first, as the server sends them; by name it would be Lina, Pia, Tom, Zoe.
    candidates.mockResolvedValue([
      { id: 6, name: 'Zoe', email: 'zoe@vendor.test', role: 'linguist', qualified: true, reasons: [], match: ['en→de match', 'no active jobs'] },
      { id: 7, name: 'Lina', email: 'lina@vendor.test', role: 'linguist', qualified: true, reasons: [], match: ['en→de match', '2 active jobs'] },
      { id: 9, name: 'Pia', email: 'pia@vendor.test', role: 'project_manager', qualified: true, reasons: [], match: ['no language pairs set', 'no active jobs'] },
      { id: 8, name: 'Tom', email: 'tom@vendor.test', role: 'linguist', qualified: false,
        reasons: [{ code: 'step', text: 'Review is not among the allowed steps' }], match: ['en→de match', 'no active jobs'] },
    ])
    me.mockResolvedValue(profile('project_manager'))
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/queue', path: '/tasks/queue' })
    await userEvent.click(await screen.findByTestId('vendor-task-assign-5'))
    const picker = await screen.findByTestId('assign-person')
    const option = (id: string) => within(picker).getByRole('option', { name: new RegExp(id) }) as HTMLOptionElement
    expect(option('Tom').disabled).toBe(true)
    expect(option('Lina').disabled).toBe(false)
    expect(option('Tom').dataset.chip).toBe('Linguist')
    expect(option('Tom').dataset.description).toBe('Review is not among the allowed steps')
    expect(option('Pia').dataset.chip).toBe('Project manager')
    expect(option('Pia').dataset.description).toBe('no language pairs set · no active jobs')
    expect(option('Lina').dataset.description).toBe('en→de match · 2 active jobs')
    const people = within(picker).getAllByRole('option').map(o => (o as HTMLOptionElement).value).filter(v => v !== '')
    expect(people).toEqual(['6', '7', '9', '8'])
  })

  it('lets a manager see the queue and give a task to a member', async () => {
    me.mockResolvedValue(profile('project_manager'))
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/queue', path: '/tasks/queue' })
    expect(await screen.findByTestId('vendor-task-5')).toBeInTheDocument()
    expect(listTasks).toHaveBeenCalledWith('queued', '')
    // Nobody has it yet: Assign, and no assignee line beside it.
    expect(screen.queryByTestId('vendor-task-assignee-5')).toBeNull()
    expect(within(screen.getByTestId('vendor-task-5')).queryByText('Unassigned')).toBeNull()
    // A manager opens any current task of the vendor, given to nobody yet.
    expect(screen.getByTestId('vendor-task-open-5')).toHaveAttribute('href', '/projects/2/jobs/9/edit')

    await userEvent.click(screen.getByTestId('vendor-task-assign-5'))
    await userEvent.selectOptions(await screen.findByTestId('assign-person'), '7')
    await userEvent.click(screen.getByTestId('assign-confirm'))
    // The due date field was not touched: the task keeps its date.
    await waitFor(() => expect(assign).toHaveBeenCalledWith([5], 7, undefined, undefined))
    expect(candidates).toHaveBeenCalledWith([5])
  })

  it("shows an assigned task's person instead of Assign", async () => {
    me.mockResolvedValue(profile('project_manager'))
    listTasks.mockResolvedValue({ data: [task({ assigned_to: 7, assignee_name: 'Lina' })], cursor: '', has_more: false })
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/all', path: '/tasks/all' })
    expect(await screen.findByTestId('vendor-task-assignee-5')).toHaveTextContent('Lina')
    expect(screen.queryByTestId('vendor-task-assign-5')).toBeNull()
  })

  it('gives several ticked tasks to one person the server says fits them all', async () => {
    me.mockResolvedValue(profile('project_manager'))
    listTasks.mockResolvedValue({
      data: [task(), task({ step_assignment_id: 6, job_id: 10, target_language: 'fr' })], cursor: '', has_more: false,
    })
    // The server lists the people who fit both tasks: Lina.
    candidates.mockResolvedValue([{ id: 7, name: 'Lina', email: 'lina@vendor.test', role: 'linguist', qualified: true, reasons: [] }])
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/queue', path: '/tasks/queue' })
    await userEvent.click(await screen.findByTestId('vendor-task-select-5'))
    await userEvent.click(screen.getByTestId('vendor-task-select-6'))
    await userEvent.click(screen.getByTestId('vendor-tasks-assign'))
    expect(await screen.findByText('Assign 2 tasks')).toBeInTheDocument()
    expect(candidates).toHaveBeenCalledWith([5, 6])
    const picker = await screen.findByTestId('assign-person')
    await waitFor(() => expect(picker.querySelector('option[value="7"]')).not.toBeNull())
    await userEvent.selectOptions(picker, '7')
    await userEvent.click(screen.getByTestId('assign-confirm'))
    await waitFor(() => expect(assign).toHaveBeenCalledWith([5, 6], 7, undefined, undefined))
  })

  it('shows a linguist their own tasks only, with no Assign and no other views', async () => {
    me.mockResolvedValue(profile('linguist'))
    listTasks.mockResolvedValue({ data: [task({ assigned_to: 1, assignee_name: 'Me' })], cursor: '', has_more: false })
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/queue', path: '/tasks/queue' })
    expect(await screen.findByTestId('vendor-task-5')).toBeInTheDocument()
    expect(listTasks).toHaveBeenCalledWith('mine', '')
    expect(screen.queryByTestId('vendor-task-assign-5')).toBeNull()
    expect(screen.queryByTestId('vendor-task-select-5')).toBeNull()
    expect(screen.queryByText('Unassigned')).toBeNull()
    // Their current task opens in the editor.
    expect(screen.getByTestId('vendor-task-open-5')).toHaveAttribute('href', '/projects/2/jobs/9/edit')
  })

  it("does not open a linguist's view of a task given to someone else", async () => {
    me.mockResolvedValue(profile('linguist'))
    listTasks.mockResolvedValue({ data: [task({ assigned_to: 7, assignee_name: 'Lina' })], cursor: '', has_more: false })
    renderAtRoute(<VendorTasksPage />, { url: '/tasks', path: '/tasks' })
    expect(await screen.findByTestId('vendor-task-5')).toBeInTheDocument()
    expect(screen.queryByTestId('vendor-task-open-5')).toBeNull()
  })

  it('says so in an empty list, under a header with no subtitle', async () => {
    me.mockResolvedValue(profile('linguist'))
    listTasks.mockResolvedValue({ data: [], cursor: '', has_more: false })
    renderAtRoute(<VendorTasksPage />, { url: '/tasks', path: '/tasks' })
    expect(await screen.findByText(/No tasks for you yet/)).toBeInTheDocument()
    expect(screen.queryByText(/sends Vendor One/)).toBeNull()
  })

  it('lists the tasks ready to deliver and delivers them with a comment each, one request per project and language', async () => {
    me.mockResolvedValue(profile('admin'))
    listTasks.mockResolvedValue({
      data: [
        ready(),
        ready({ step_assignment_id: 6, job_id: 10, file_name: 'appendix.docx', vendor_ready_note: null }),
        ready({ step_assignment_id: 7, job_id: 11, target_language: 'fr' }),
        ready({ step_assignment_id: 8, job_id: 12, project_id: 4, file_name: 'terms.docx', is_last_step: true }),
      ],
      cursor: '', has_more: false,
    })
    complete.mockImplementation((_id: unknown, body: { job_ids: number[] }) =>
      Promise.resolve(body.job_ids.map(job_id => ({ job_id, outcome: 'advanced' }))))
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/ready', path: '/tasks/ready' })
    expect(await screen.findByTestId('vendor-task-5')).toHaveTextContent('Ready to deliver')
    expect(listTasks).toHaveBeenCalledWith('ready', '')
    expect(screen.getByTestId('vendor-task-handed-in-5')).toHaveTextContent('Completed by Lina')
    expect(await screen.findByRole('link', { name: 'Ready to deliver (2)' })).toBeInTheDocument()

    for (const id of [5, 6, 7, 8]) await userEvent.click(screen.getByTestId(`vendor-task-select-${id}`))
    await userEvent.click(screen.getByTestId('vendor-tasks-deliver'))
    // Nothing goes to the client before the dialog is confirmed.
    expect(await screen.findByText('Deliver 4 tasks')).toBeInTheDocument()
    expect(complete).not.toHaveBeenCalled()
    // The linguist's comment is a draft; a task without one starts empty, and
    // a job's last step takes no comment.
    const edited = screen.getByTestId('deliver-comment-5')
    expect(edited).toHaveValue('Watch the brand names')
    expect(screen.getByTestId('deliver-comment-6')).toHaveValue('')
    expect(screen.getByTestId('deliver-comment-7')).toHaveValue('Watch the brand names')
    expect(screen.queryByTestId('deliver-comment-8')).toBeNull()
    await userEvent.clear(edited)
    await userEvent.type(edited, 'Checked against your style guide')
    await userEvent.click(screen.getByTestId('deliver-confirm'))

    await waitFor(() => expect(complete).toHaveBeenCalledTimes(3))
    expect(complete).toHaveBeenCalledWith('2:9,10', {
      comment: '', comments: { 9: 'Checked against your style guide', 10: '' },
      approve_all: false, share_comments: false, job_ids: [9, 10], steps: { 9: 5, 10: 6 },
    })
    expect(complete).toHaveBeenCalledWith('2:11', {
      comment: '', comments: { 11: 'Watch the brand names' }, approve_all: false, share_comments: false, job_ids: [11], steps: { 11: 7 },
    })
    expect(complete).toHaveBeenCalledWith('4:12', {
      comment: '', comments: { 12: '' }, approve_all: false, share_comments: false, job_ids: [12], steps: { 12: 8 },
    })
    await waitFor(() => expect(screen.queryByText('Deliver 4 tasks')).toBeNull())
  })

  it("shares the vendor's internal comment threads with a delivery only when ticked", async () => {
    me.mockResolvedValue(profile('admin'))
    listTasks.mockResolvedValue({ data: [ready(), ready({ step_assignment_id: 6, job_id: 10 })], cursor: '', has_more: false })
    internalThreads.mockResolvedValue([{ job_id: 9, open_threads: 2 }, { job_id: 10, open_threads: 1 }])
    complete.mockImplementation((_id: unknown, body: { job_ids: number[] }) =>
      Promise.resolve(body.job_ids.map(job_id => ({ job_id, outcome: 'advanced' }))))
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/ready', path: '/tasks/ready' })
    for (const id of [5, 6]) await userEvent.click(await screen.findByTestId(`vendor-task-select-${id}`))
    await userEvent.click(screen.getByTestId('vendor-tasks-deliver'))

    const share = await screen.findByLabelText(/Share 3 internal comment threads with Client Org/)
    expect(internalThreads).toHaveBeenCalledWith([9, 10])
    expect(share).not.toBeChecked()
    await userEvent.click(share)
    await userEvent.click(screen.getByTestId('deliver-confirm'))
    await waitFor(() => expect(complete).toHaveBeenCalledTimes(1))
    expect(complete.mock.calls[0][1]).toMatchObject({ share_comments: true, job_ids: [9, 10] })
  })

  it('offers no share choice when the tasks have no internal comment thread', async () => {
    me.mockResolvedValue(profile('admin'))
    listTasks.mockResolvedValue({ data: [ready()], cursor: '', has_more: false })
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/ready', path: '/tasks/ready' })
    await userEvent.click(await screen.findByTestId('vendor-task-deliver-5'))
    expect(await screen.findByText('Deliver task')).toBeInTheDocument()
    await waitFor(() => expect(internalThreads).toHaveBeenCalledWith([9]))
    expect(screen.queryByTestId('share-comments')).toBeNull()
  })

  it('delivers nothing when the Deliver dialog is cancelled', async () => {
    me.mockResolvedValue(profile('project_manager'))
    listTasks.mockResolvedValue({ data: [ready()], cursor: '', has_more: false })
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/ready', path: '/tasks/ready' })
    await userEvent.click(await screen.findByTestId('vendor-task-deliver-5'))
    expect(await screen.findByText('Deliver task')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByText('Deliver task')).toBeNull())
    expect(complete).not.toHaveBeenCalled()
  })

  it("lists the tasks the client sent back and passes one on with the manager's own comment", async () => {
    me.mockResolvedValue(profile('admin'))
    returnedCount.mockResolvedValue(1)
    listTasks.mockResolvedValue({
      data: [task({
        vendor_returned_at: '2026-11-20T10:00:00Z', vendor_returned_from: 7, returned_from_name: 'Lina',
        vendor_return_reason: 'The tone is too formal',
      })],
      cursor: '', has_more: false,
    })
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/sent-back', path: '/tasks/sent-back' })
    const row = await screen.findByTestId('vendor-task-5')
    expect(listTasks).toHaveBeenCalledWith('returned', '')
    expect(row).toHaveTextContent('Sent back')
    expect(screen.getByTestId('vendor-task-sent-back-5')).toHaveTextContent('Was with Lina')
    expect(await screen.findByRole('link', { name: 'Sent back by client (1)' })).toBeInTheDocument()

    // Pass on: the member who had it is picked, and the client's reason is
    // the draft of the comment they read.
    const passOn = screen.getByTestId('vendor-task-assign-5')
    expect(passOn).toHaveTextContent('Pass on')
    await userEvent.click(passOn)
    expect(await screen.findByText('Pass on task')).toBeInTheDocument()
    const picker = await screen.findByTestId('assign-person')
    await waitFor(() => expect(picker).toHaveValue('7'))
    const note = screen.getByTestId('assign-note')
    expect(note).toHaveValue('The tone is too formal')
    expect(screen.getByTestId('assign-note-hint')).toHaveTextContent('They read only this comment')
    await userEvent.clear(note)
    await userEvent.type(note, 'Please make the greeting warmer')
    await userEvent.click(screen.getByTestId('assign-confirm'))
    await waitFor(() => expect(assign).toHaveBeenCalledWith([5], 7, undefined, 'Please make the greeting warmer'))
  })

  const pia = { id: 9, name: 'Pia', email: 'pia@vendor.test', role: 'project_manager', qualified: true, reasons: [] }
  it.each([
    ['is no longer among the candidates', [pia]],
    ['is listed but may not take it', [
      { id: 7, name: 'Lina', email: 'lina@vendor.test', role: 'linguist', qualified: false, reasons: [{ code: 'step', text: 'Review is not among the allowed steps' }] },
      pia,
    ]],
  ])('picks nobody for a task sent back when the member who had it %s', async (_case, people) => {
    me.mockResolvedValue(profile('admin'))
    candidates.mockResolvedValue(people)
    listTasks.mockResolvedValue({
      data: [task({ vendor_returned_at: '2026-11-20T10:00:00Z', vendor_returned_from: 7, returned_from_name: 'Lina', vendor_return_reason: 'Too formal' })],
      cursor: '', has_more: false,
    })
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/sent-back', path: '/tasks/sent-back' })
    await userEvent.click(await screen.findByTestId('vendor-task-assign-5'))
    const picker = await screen.findByTestId('assign-person')
    await waitFor(() => expect(candidates).toHaveBeenCalledWith([5]))
    // The candidates are in: Lina cannot take the task, so nobody is picked.
    await userEvent.click(picker)
    expect(await screen.findByText('Pia')).toBeInTheDocument()
    expect(picker).toHaveValue('')
    expect(screen.getByTestId('assign-confirm')).toBeDisabled()
  })

  it('shows a linguist the comment passed on with a task that was sent back, and nothing of the reason', async () => {
    me.mockResolvedValue(profile('linguist'))
    listTasks.mockResolvedValue({
      data: [task({ assigned_to: 1, assignee_name: 'Me', vendor_returned_at: '2026-11-20T10:00:00Z', vendor_return_note: 'Please make the greeting warmer' })],
      cursor: '', has_more: false,
    })
    renderAtRoute(<VendorTasksPage />, { url: '/tasks', path: '/tasks' })
    expect(await screen.findByTestId('vendor-task-5')).toHaveTextContent('Sent back')
    const mark = screen.getByTestId('vendor-task-sent-back-5')
    expect(within(mark).getByLabelText('Comment passed on')).toBeInTheDocument()
    expect(within(mark).queryByLabelText('Why it was sent back')).toBeNull()
    expect(mark).not.toHaveTextContent('Was with')
  })

  it("keeps the comment a sent-back task already has when it goes to someone else", async () => {
    me.mockResolvedValue(profile('admin'))
    // Sent back by the vendor's own reviewer: no reason for the managers, the
    // colleague's words are the task's comment.
    listTasks.mockResolvedValue({
      data: [task({ assigned_to: 7, assignee_name: 'Lina', vendor_returned_at: '2026-11-20T10:00:00Z', vendor_return_note: 'Two numbers differ' })],
      cursor: '', has_more: false,
    })
    candidates.mockResolvedValue([
      { id: 7, name: 'Lina', email: 'lina@vendor.test', role: 'linguist', qualified: true, reasons: [] },
      { id: 8, name: 'Omar', email: 'omar@vendor.test', role: 'linguist', qualified: true, reasons: [] },
    ])
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/all', path: '/tasks/all' })
    await userEvent.click(await screen.findByTestId('vendor-task-select-5'))
    await userEvent.click(screen.getByTestId('vendor-tasks-assign'))
    expect(await screen.findByTestId('assign-note')).toHaveValue('Two numbers differ')
    const picker = screen.getByTestId('assign-person')
    await waitFor(() => expect(picker.querySelector('option[value="8"]')).not.toBeNull())
    await userEvent.selectOptions(picker, '8')
    await userEvent.click(screen.getByTestId('assign-confirm'))
    await waitFor(() => expect(assign).toHaveBeenCalledWith([5], 8, undefined, 'Two numbers differ'))
  })

  it('sends no comment when sent-back tasks with different reasons are passed on with the box left empty', async () => {
    me.mockResolvedValue(profile('admin'))
    listTasks.mockResolvedValue({
      data: [
        task({ vendor_returned_at: '2026-11-20T10:00:00Z', vendor_returned_from: 7, vendor_return_reason: 'Too formal' }),
        task({ step_assignment_id: 6, job_id: 10, vendor_returned_at: '2026-11-20T10:00:00Z', vendor_returned_from: 7, vendor_return_reason: 'Wrong terms' }),
      ],
      cursor: '', has_more: false,
    })
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/sent-back', path: '/tasks/sent-back' })
    for (const id of [5, 6]) await userEvent.click(await screen.findByTestId(`vendor-task-select-${id}`))
    await userEvent.click(screen.getByTestId('vendor-tasks-assign'))
    expect(await screen.findByText('Pass on 2 tasks')).toBeInTheDocument()
    expect(screen.getByTestId('assign-note')).toHaveValue('')
    const picker = screen.getByTestId('assign-person')
    await waitFor(() => expect(picker).toHaveValue('7'))
    await userEvent.click(screen.getByTestId('assign-confirm'))
    // Each task keeps what it has: an empty box that nobody touched clears nothing.
    await waitFor(() => expect(assign).toHaveBeenCalledWith([5, 6], 7, undefined, undefined))
  })

  it('offers no comment box when the tasks to assign were not sent back', async () => {
    me.mockResolvedValue(profile('project_manager'))
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/queue', path: '/tasks/queue' })
    await userEvent.click(await screen.findByTestId('vendor-task-assign-5'))
    expect(await screen.findByText('Assign task')).toBeInTheDocument()
    expect(screen.queryByTestId('assign-note')).toBeNull()
  })

  it('sends a handed-in task back to its linguist', async () => {
    me.mockResolvedValue(profile('project_manager'))
    listTasks.mockResolvedValue({ data: [ready()], cursor: '', has_more: false })
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/ready', path: '/tasks/ready' })
    await userEvent.click(await screen.findByTestId('vendor-task-send-back-5'))
    await waitFor(() => expect(sendBack).toHaveBeenCalledWith([5]))
    expect(complete).not.toHaveBeenCalled()
  })

  it('offers Deliver and Send back only on tasks that were handed in', async () => {
    me.mockResolvedValue(profile('admin'))
    listTasks.mockResolvedValue({ data: [task(), ready({ step_assignment_id: 6, job_id: 10 })], cursor: '', has_more: false })
    renderAtRoute(<VendorTasksPage />, { url: '/tasks/all', path: '/tasks/all' })
    expect(await screen.findByTestId('vendor-task-deliver-6')).toBeInTheDocument()
    expect(screen.queryByTestId('vendor-task-deliver-5')).toBeNull()
    await userEvent.click(screen.getByTestId('vendor-task-select-5'))
    await userEvent.click(screen.getByTestId('vendor-task-select-6'))
    expect(screen.queryByTestId('vendor-tasks-deliver')).toBeNull()
  })

  describe("the vendor's own due date", () => {
    const clientDue = '2030-03-10T12:00:00Z'
    // An empty picker opens on today's month. Today is March 2030 here, so a
    // pick does not page the calendar month by month: each page re-renders
    // the panel, and years of them outrun the test's time under load.
    beforeEach(() => {
      vi.useFakeTimers({ toFake: ['Date'] })
      vi.setSystemTime(new Date('2030-03-01T09:00:00Z'))
    })
    afterEach(() => { vi.useRealTimers() })

    it('goes with the assignment, never after the client deadline', async () => {
      me.mockResolvedValue(profile('admin'))
      listTasks.mockResolvedValue({ data: [task({ deadline: clientDue })], cursor: '', has_more: false })
      renderAtRoute(<VendorTasksPage />, { url: '/tasks/queue', path: '/tasks/queue' })
      await userEvent.click(await screen.findByTestId('vendor-task-assign-5'))
      await userEvent.selectOptions(await screen.findByTestId('assign-person'), '7')

      pickDeadline('vendor-due-date', '2030-03-12', '09:00')
      expect(screen.getByText(/After the client's deadline/)).toBeInTheDocument()
      expect(screen.getByTestId('assign-confirm')).toBeDisabled()

      pickDeadline('vendor-due-date', '2030-03-08', '09:00')
      expect(screen.queryByText(/After the client's deadline/)).toBeNull()
      await userEvent.click(screen.getByTestId('assign-confirm'))
      await waitFor(() => expect(assign).toHaveBeenCalledWith([5], 7, expect.stringMatching(/^2030-03-08/), undefined))
    }, PICKER_FLOW_TIMEOUT)

    it('changes alone with Set due date, or goes back to the client deadline', async () => {
      me.mockResolvedValue(profile('project_manager'))
      listTasks.mockResolvedValue({
        data: [task({ deadline: clientDue }), task({ step_assignment_id: 6, job_id: 10, deadline: '2030-03-09T12:00:00Z' })],
        cursor: '', has_more: false,
      })
      renderAtRoute(<VendorTasksPage />, { url: '/tasks/all', path: '/tasks/all' })
      await userEvent.click(await screen.findByTestId('vendor-task-select-5'))
      await userEvent.click(screen.getByTestId('vendor-task-select-6'))
      await userEvent.click(screen.getByTestId('vendor-tasks-due-date'))
      expect(await screen.findByText('Due date for 2 tasks')).toBeInTheDocument()
      // The earliest client deadline of the two is the limit.
      pickDeadline('vendor-due-date', '2030-03-09', '18:00')
      expect(screen.getByTestId('vendor-due-date-save')).toBeDisabled()
      pickDeadline('vendor-due-date', '2030-03-07', '09:00')
      await userEvent.click(screen.getByTestId('vendor-due-date-save'))
      await waitFor(() => expect(setDue).toHaveBeenCalledWith([5, 6], expect.stringMatching(/^2030-03-07/)))
    }, PICKER_FLOW_TIMEOUT)

    it('clears to the client deadline', async () => {
      me.mockResolvedValue(profile('project_manager'))
      listTasks.mockResolvedValue({ data: [task({ deadline: clientDue, vendor_deadline: '2030-03-08T12:00:00Z' })], cursor: '', has_more: false })
      renderAtRoute(<VendorTasksPage />, { url: '/tasks/all', path: '/tasks/all' })
      await userEvent.click(await screen.findByTestId('vendor-task-select-5'))
      await userEvent.click(screen.getByTestId('vendor-tasks-due-date'))
      await userEvent.click(await screen.findByTestId('vendor-due-date-use-client'))
      await waitFor(() => expect(setDue).toHaveBeenCalledWith([5], null))
    })

    it('clears in the Assign dialog too', async () => {
      me.mockResolvedValue(profile('admin'))
      listTasks.mockResolvedValue({
        data: [task({ deadline: clientDue, vendor_deadline: '2030-03-08T12:00:00Z', assigned_to: 7, assignee_name: 'Lina' })],
        cursor: '', has_more: false,
      })
      renderAtRoute(<VendorTasksPage />, { url: '/tasks/all', path: '/tasks/all' })
      // A task someone has is given again from the selection bar.
      await userEvent.click(await screen.findByTestId('vendor-task-select-5'))
      await userEvent.click(screen.getByTestId('vendor-tasks-assign'))
      await screen.findByTestId('assign-person')
      await userEvent.click(screen.getByTestId('vendor-due-date-clear'))
      // Same person, new date: the dialog still saves.
      await userEvent.click(screen.getByTestId('assign-confirm'))
      await waitFor(() => expect(assign).toHaveBeenCalledWith([5], 7, null, undefined))
    })

    it("shows a manager the date their people work to and the client's", async () => {
      me.mockResolvedValue(profile('project_manager'))
      listTasks.mockResolvedValue({ data: [task({ deadline: clientDue, vendor_deadline: '2030-03-08T12:00:00Z' })], cursor: '', has_more: false })
      renderAtRoute(<VendorTasksPage />, { url: '/tasks/all', path: '/tasks/all' })
      const row = await screen.findByTestId('vendor-task-5')
      expect(row.querySelector('[data-testid="deadline-pill"]')?.textContent).toMatch(/Mar 8/)
      expect(screen.getByTestId('vendor-task-client-due-5')).toHaveTextContent(/Client due .*Mar 10/)
    })

    it('shows a linguist one date, the one the server gives them', async () => {
      me.mockResolvedValue(profile('linguist'))
      listTasks.mockResolvedValue({ data: [task({ deadline: '2030-03-08T12:00:00Z', assigned_to: 1 })], cursor: '', has_more: false })
      renderAtRoute(<VendorTasksPage />, { url: '/tasks', path: '/tasks' })
      const row = await screen.findByTestId('vendor-task-5')
      expect(row.querySelector('[data-testid="deadline-pill"]')?.textContent).toMatch(/Mar 8/)
      expect(screen.queryByTestId('vendor-task-client-due-5')).toBeNull()
    })
  })
})
