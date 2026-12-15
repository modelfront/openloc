// Update from file on a task: the trigger opens the file picker, the picked
// file is read in a dry run, the preview shows what changes and asks what the
// file needs, and Import applies it. A progress toast covers each request.

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup, fireEvent, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { toast } from 'sonner'
import { ApiError } from '@/api'
import type { ReimportResult } from '@/api/files'
import { ImportFileAction } from './ImportFileAction'

const mockReimport = vi.fn()
const mockReimportViewTask = vi.fn()
vi.mock('@/api/files', () => ({
  reimportFile: (...args: unknown[]) => mockReimport(...args),
  reimportViewTask: (...args: unknown[]) => mockReimportViewTask(...args),
}))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn(), loading: vi.fn(), dismiss: vi.fn() } }))

const result = (over: Partial<ReimportResult> = {}): ReimportResult => ({
  format: 'xliff', updated: 0, status_changed: 0, locked: 0, unlocked: 0, locks_not_applied: 0,
  skipped_locked: 0, skipped_held: 0, skipped_approved: 0, skipped_unlock: 0, approved_overwritten: 0, untouched_no_change: 0,
  extra_in_upload: 0, missing_from_upload: 0, rejected: 0, comments: 0, force_required: false, applied: false,
  changes: [], snapshot: 'snap-1', ...over,
})
const change = { key: 'u1', number: '3.1', source: 'Hello', old_text: 'Bonjour', new_text: 'Salut', old_status: 'needs_review', new_status: 'needs_review' }
const xliff = () => new File(['<xliff/>'], 'demo_de.xlf', { type: 'application/xml' })
const docx = () => new File(['PK'], 'demo_de_review.docx')

function renderAction() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const invalidate = vi.spyOn(qc, 'invalidateQueries')
  render(
    <QueryClientProvider client={qc}>
      <ImportFileAction projectId={7} job={{ id: 9, file_id: 42, target_language: 'de' }}>
        {(pick, pending) => <button onClick={pick}>{pending ? 'Reading…' : 'Update from file'}</button>}
      </ImportFileAction>
    </QueryClientProvider>,
  )
  const pickFile = (file: File) =>
    fireEvent.change(screen.getByTestId('import-file-input'), { target: { files: [file] } })
  return { invalidate, pickFile }
}

beforeEach(() => vi.clearAllMocks())
afterEach(cleanup)

describe('ImportFileAction', () => {
  it('the trigger opens the file picker', async () => {
    renderAction()
    const click = vi.spyOn(screen.getByTestId('import-file-input'), 'click')
    await userEvent.setup().click(screen.getByRole('button', { name: 'Update from file' }))
    expect(click).toHaveBeenCalled()
  })

  it('previews the file in a dry run, then imports it on Import and refreshes the task', async () => {
    mockReimport
      .mockResolvedValueOnce(result({ updated: 1, changes: [change] }))
      .mockResolvedValueOnce(result({ updated: 1, applied: true }))
    const { invalidate, pickFile } = renderAction()

    pickFile(xliff())

    const dialog = await screen.findByTestId('import-preview')
    expect(mockReimport).toHaveBeenCalledWith(42, expect.any(File), { lang: 'de', dryRun: true, force: true })
    expect(within(dialog).getByText('Update from XLIFF')).toBeInTheDocument()
    expect(within(dialog).getByTestId('import-preview-summary')).toHaveTextContent('1 segment changed')
    expect(within(dialog).getAllByTestId('import-preview-row')).toHaveLength(1)
    // The row carries the editor's number, here the piece of a split.
    expect(within(dialog).getByTestId('import-preview-row')).toHaveTextContent('3.1')
    // The change reads as track changes: the old word struck, the new one added.
    const cell = within(dialog).getByTestId('import-preview-change')
    const struck = cell.querySelector('.line-through')
    expect(struck).toHaveTextContent('Bonjour')
    expect(struck).not.toHaveTextContent('Salut')
    expect(cell).toHaveTextContent('Salut')
    expect(within(dialog).queryByTestId('import-preview-status')).toBeNull()
    expect(toast.success).not.toHaveBeenCalled()

    await userEvent.setup().click(within(dialog).getByTestId('import-preview-apply'))

    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Import applied: 1 segment updated.'))
    expect(mockReimport).toHaveBeenLastCalledWith(42, expect.any(File), {
      lang: 'de', force: false, keepLocks: true, confirmChanged: false, reviewer: '', ifSnapshot: 'snap-1',
    })
    const keys = invalidate.mock.calls.map(c => (c[0] as { queryKey: unknown[] }).queryKey)
    expect(keys).toContainEqual(['job-translations', 9])
    await waitFor(() => expect(screen.queryByTestId('import-preview')).toBeNull())
  })

  it('asks a review file for the status and the reviewer, and sends both', async () => {
    mockReimport
      .mockResolvedValueOnce(result({ format: 'review_docx', updated: 1, comments: 2, changes: [change], suggested_reviewer: 'Anna' }))
      .mockResolvedValueOnce(result({ format: 'review_docx', updated: 1, comments: 2, applied: true }))
    const { pickFile } = renderAction()

    pickFile(docx())

    const dialog = await screen.findByTestId('import-preview')
    expect(within(dialog).getByText('Update from review file')).toBeInTheDocument()
    expect(within(dialog).getByTestId('import-preview-summary')).toHaveTextContent('2 comments added')
    expect(within(dialog).getByTestId('import-preview-reviewer')).toHaveValue('Anna')
    expect(within(dialog).getByRole('row', { name: /Hello/ })).toHaveTextContent('Draft')

    const user = userEvent.setup()
    await user.click(within(dialog).getByRole('radio', { name: /Confirmed/ }))
    expect(within(dialog).getByRole('row', { name: /Hello/ })).toHaveTextContent('Draft → Confirmed')
    await user.click(within(dialog).getByTestId('import-preview-apply'))

    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Import applied: 1 segment updated, 2 comments added.'))
    expect(mockReimport).toHaveBeenLastCalledWith(42, expect.any(File), {
      lang: 'de', force: false, keepLocks: true, confirmChanged: true, reviewer: 'Anna', ifSnapshot: 'snap-1',
    })
  })

  it('lists the rows a review file cannot import, with the reason', async () => {
    mockReimport.mockResolvedValueOnce(result({
      format: 'review_docx', updated: 1, changes: [change], rejected: 3,
      rejected_rows: [
        { key: 'u4', number: '4.1', reason: 'tags' }, { number: '9', reason: 'unknown_row' },
        // The row's # cell held no segment number.
        { number: '', reason: 'unknown_row' },
      ],
    }))
    const { pickFile } = renderAction()

    pickFile(docx())

    const alert = await screen.findByTestId('import-preview-rejected')
    expect(alert).toHaveTextContent('3 rows not imported')
    expect(alert).toHaveTextContent('Row 4.1: a tag is missing, extra or out of order')
    expect(alert).toHaveTextContent('Row 9: the row matches no segment')
    expect(alert).toHaveTextContent('A row: the row matches no segment')
  })

  it('explains a changed source by whether the row kept its segment ID', async () => {
    mockReimport.mockResolvedValueOnce(result({
      format: 'review_xlsx', updated: 1, changes: [change], rejected: 2,
      rejected_rows: [
        // Excel: the row kept its key, but its source moved (a sort of some columns).
        { key: 'u2', number: '2', reason: 'source_changed' },
        { number: '7', reason: 'source_changed' },
      ],
    }))
    const { pickFile } = renderAction()

    pickFile(new File(['PK'], 'demo_de_review.xlsx'))

    const alert = await screen.findByTestId('import-preview-rejected')
    expect(alert).toHaveTextContent('Row 2: its source text no longer matches its segment; sort or filter the whole table, never single columns')
    expect(alert).toHaveTextContent('Row 7: the row has no segment ID and its source text changed since the export')
  })

  it('lets an XLIFF that unlocks segments keep them locked', async () => {
    mockReimport
      .mockResolvedValueOnce(result({ status_changed: 2, unlocked: 2 }))
      .mockResolvedValueOnce(result({ applied: true, skipped_locked: 2 }))
    const { pickFile } = renderAction()

    pickFile(xliff())
    const dialog = await screen.findByTestId('import-preview')
    expect(within(dialog).getByTestId('import-preview-summary')).toHaveTextContent('2 unlocked')
    const user = userEvent.setup()
    await user.click(within(dialog).getByTestId('import-preview-keep-locks'))
    expect(within(dialog).getByTestId('import-preview-summary')).not.toHaveTextContent('unlocked')
    await user.click(within(dialog).getByTestId('import-preview-apply'))

    await waitFor(() => expect(mockReimport).toHaveBeenCalledTimes(2))
    expect(mockReimport).toHaveBeenLastCalledWith(42, expect.any(File), {
      lang: 'de', force: false, keepLocks: true, confirmChanged: false, reviewer: '', ifSnapshot: 'snap-1',
    })
  })

  it('names the segments it leaves alone, and warns after the import about held ones', async () => {
    mockReimport
      .mockResolvedValueOnce(result({ updated: 1, changes: [change], skipped_locked: 1, skipped_held: 1 }))
      .mockResolvedValueOnce(result({ updated: 1, applied: true, skipped_held: 1 }))
    const { pickFile } = renderAction()

    pickFile(xliff())
    const dialog = await screen.findByTestId('import-preview')
    expect(within(dialog).getByTestId('import-preview-skipped')).toHaveTextContent(
      'Not changed: 1 locked segment, 1 segment someone has open in the editor.')
    await userEvent.setup().click(within(dialog).getByTestId('import-preview-apply'))

    await waitFor(() => expect(toast.warning).toHaveBeenCalledWith('1 segment was skipped because someone else is editing it.'))
  })

  it('cannot import a file that changes nothing', async () => {
    mockReimport.mockResolvedValueOnce(result({ untouched_no_change: 3 }))
    const { pickFile } = renderAction()

    pickFile(xliff())

    const apply = await screen.findByTestId('import-preview-apply')
    expect(apply).toHaveAttribute('aria-disabled', 'true')
  })

  it('imports nothing when the preview is cancelled', async () => {
    mockReimport.mockResolvedValueOnce(result({ updated: 1, changes: [change] }))
    const { pickFile } = renderAction()

    pickFile(xliff())
    const dialog = await screen.findByTestId('import-preview')
    await userEvent.setup().click(within(dialog).getByRole('button', { name: 'Cancel' }))

    await waitFor(() => expect(screen.queryByTestId('import-preview')).toBeNull())
    expect(mockReimport).toHaveBeenCalledTimes(1)
  })

  it('refuses a file that is neither XLIFF nor a review file without calling the server', () => {
    const { pickFile } = renderAction()
    pickFile(new File(['{}'], 'demo.json', { type: 'application/json' }))
    expect(toast.error).toHaveBeenCalledWith('Pick an XLIFF file (.xliff, .xlf, .sdlxliff, .mxliff, .mqxliff) or a review file (.docx, .xlsx)')
    expect(mockReimport).not.toHaveBeenCalled()
  })

  it('takes an Excel review file as a review file', async () => {
    mockReimport.mockResolvedValueOnce(result({ format: 'review_xlsx', updated: 1, changes: [change], suggested_reviewer: 'Anna' }))
    const { pickFile } = renderAction()

    pickFile(new File(['PK'], 'demo_de_review.xlsx'))

    const dialog = await screen.findByTestId('import-preview')
    expect(within(dialog).getByText('Update from review file')).toBeInTheDocument()
    expect(within(dialog).getByTestId('import-preview-reviewer')).toHaveValue('Anna')
    expect(mockReimport).toHaveBeenCalledWith(42, expect.any(File), expect.objectContaining({ lang: 'de' }))
  })

  it("shows the server's reason when the file cannot be read", async () => {
    mockReimport.mockRejectedValueOnce(new ApiError(400, 'this review file belongs to another task'))
    const { pickFile } = renderAction()

    pickFile(docx())

    await waitFor(() => expect(toast.error).toHaveBeenCalledWith('Import failed: this review file belongs to another task'))
    expect(toast.dismiss).toHaveBeenCalledWith('file-update-9')
  })

  it('shows a progress toast naming the file, then the language, until each request answers', async () => {
    let answerPreview!: (r: ReimportResult) => void
    let answerApply!: (r: ReimportResult) => void
    mockReimport
      .mockReturnValueOnce(new Promise(resolve => { answerPreview = resolve }))
      .mockReturnValueOnce(new Promise(resolve => { answerApply = resolve }))
    const { pickFile } = renderAction()

    pickFile(xliff())
    expect(toast.loading).toHaveBeenLastCalledWith('Reading demo_de.xlf…', { id: 'file-update-9' })
    expect(await screen.findByRole('button', { name: 'Reading…' })).toBeInTheDocument()
    expect(toast.dismiss).not.toHaveBeenCalled()

    answerPreview(result({ updated: 1, changes: [change] }))
    const dialog = await screen.findByTestId('import-preview')
    expect(toast.dismiss).toHaveBeenCalledWith('file-update-9')

    await userEvent.setup().click(within(dialog).getByTestId('import-preview-apply'))
    expect(toast.loading).toHaveBeenLastCalledWith('Updating de from demo_de.xlf…', { id: 'file-update-9' })
    answerApply(result({ updated: 1, applied: true }))
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Import applied: 1 segment updated.'))
    expect(toast.dismiss).toHaveBeenCalledTimes(2)
  })

  it("warns in the preview about the XLIFF's segments that are not in the task", async () => {
    mockReimport.mockResolvedValueOnce(result({ updated: 3, extra_in_upload: 2, changes: [change] }))
    const { pickFile } = renderAction()

    pickFile(xliff())

    const extra = await screen.findByTestId('import-preview-extra')
    expect(extra).toHaveTextContent('2 segments in the file not in this task')
    expect(extra).toHaveTextContent('They will not be imported. Download the XLIFF again after splitting or joining segments.')
  })

  // Only what the preview showed is forced: the overwrite of an approved
  // segment it listed, the unlock it counted and the user accepted.
  it('forces the overwrites and unlocks the preview showed', async () => {
    mockReimport
      .mockResolvedValueOnce(result({ updated: 1, changes: [change], approved_overwritten: 1, unlocked: 2 }))
      .mockResolvedValueOnce(result({ updated: 1, unlocked: 2, applied: true }))
    const { pickFile } = renderAction()

    pickFile(xliff())
    const dialog = await screen.findByTestId('import-preview')
    await userEvent.setup().click(within(dialog).getByTestId('import-preview-apply'))

    await waitFor(() => expect(mockReimport).toHaveBeenCalledTimes(2))
    expect(mockReimport).toHaveBeenLastCalledWith(42, expect.any(File), {
      lang: 'de', force: true, keepLocks: false, confirmChanged: false, reviewer: '', ifSnapshot: 'snap-1',
    })
  })

  // Someone approved or locked a segment while the preview was open: the
  // import refuses to overwrite it unseen, and the preview is read again.
  it('reads the preview again when the task changed after it', async () => {
    mockReimport
      .mockResolvedValueOnce(result({ updated: 1, changes: [change] }))
      .mockResolvedValueOnce(result({ force_required: true, skipped_approved: 1, applied: false }))
      .mockResolvedValueOnce(result({ updated: 1, approved_overwritten: 1, changes: [change] }))
    const { pickFile } = renderAction()

    pickFile(xliff())
    await userEvent.setup().click(within(await screen.findByTestId('import-preview')).getByTestId('import-preview-apply'))

    await waitFor(() => expect(mockReimport).toHaveBeenCalledTimes(3))
    expect(mockReimport).toHaveBeenLastCalledWith(42, expect.any(File), { lang: 'de', dryRun: true, force: true })
    expect(toast.info).toHaveBeenCalledWith('The task changed since the preview. Check the new preview before importing.')
    expect(toast.success).not.toHaveBeenCalled()
    await waitFor(() => expect(screen.getByTestId('import-preview-summary')).toHaveTextContent('1 confirmed segment overwritten'))
  })

  // While the import runs, the dialog cannot be closed and Cancel is off.
  it('stays open while the import runs', async () => {
    let answer!: (r: ReimportResult) => void
    mockReimport
      .mockResolvedValueOnce(result({ updated: 1, changes: [change] }))
      .mockReturnValueOnce(new Promise(resolve => { answer = resolve }))
    const { pickFile } = renderAction()

    pickFile(xliff())
    const dialog = await screen.findByTestId('import-preview')
    const user = userEvent.setup()
    await user.click(within(dialog).getByTestId('import-preview-apply'))

    await waitFor(() => expect(within(dialog).getByRole('button', { name: 'Cancel' })).toBeDisabled())
    await user.keyboard('{Escape}')
    expect(screen.getByTestId('import-preview')).toBeInTheDocument()

    answer(result({ updated: 1, applied: true }))
    await waitFor(() => expect(screen.queryByTestId('import-preview')).toBeNull())
  })

  it("updates a view task through the task's own import, from its XLIFF only", async () => {
    mockReimportViewTask
      .mockResolvedValueOnce(result({ updated: 1, extra_in_upload: 35, changes: [change] }))
      .mockResolvedValueOnce(result({ updated: 1, applied: true }))
    const onApplied = vi.fn()
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <ImportFileAction projectId={7} job={null} viewTask={{ viewId: 5, taskId: 51, targetLanguage: 'de', onApplied }}>
          {pick => <button onClick={pick}>Update from file</button>}
        </ImportFileAction>
      </QueryClientProvider>,
    )
    const input = screen.getByTestId('import-file-input')
    expect(input).toHaveAttribute('accept', expect.not.stringContaining('.docx'))
    fireEvent.change(input, { target: { files: [docx()] } })
    expect(toast.error).toHaveBeenCalledWith(expect.stringContaining('downloaded from this task'))
    expect(mockReimportViewTask).not.toHaveBeenCalled()

    fireEvent.change(input, { target: { files: [xliff()] } })
    const dialog = await screen.findByTestId('import-preview')
    expect(mockReimportViewTask).toHaveBeenCalledWith(5, 51, expect.any(File), { dryRun: true, force: true })
    expect(within(dialog).getByTestId('import-preview-extra')).toHaveTextContent('Only the segments of this view task change.')
    await userEvent.setup().click(within(dialog).getByTestId('import-preview-apply'))
    await waitFor(() => expect(onApplied).toHaveBeenCalled())
    expect(mockReimport).not.toHaveBeenCalled()
  })
})
