// The Files tab as a user drives it: one row per file with its readiness, a
// click that opens the file's tasks, and file actions — Delete only for the
// roles the handler lets through.

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup, fireEvent, within, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'

import { ProjectFilesTab } from './ProjectFilesTab'
import { makeJob } from '@/test/fixtures/job'

const mockDeleteFile = vi.fn()
const mockSaveFileToTM = vi.fn()

vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return {
    ...actual,
    deleteFile: (...a: unknown[]) => mockDeleteFile(...a),
    saveFileToTM: (...a: unknown[]) => mockSaveFileToTM(...a),
    listFlarePackages: () => Promise.resolve([]),
  }
})

vi.mock('sonner', () => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() },
}))

const jobs = [
  // guide.docx: fr done, de still in review → in progress, 1 of 2 ready.
  makeJob({ id: 1, file_id: 10, file_name: 'guide.docx', target_language: 'fr', pipeline_status: 'completed' }),
  makeJob({ id: 2, file_id: 10, file_name: 'guide.docx', target_language: 'de' }),
  // api.md: done everywhere.
  makeJob({ id: 3, file_id: 20, file_name: 'api.md', target_language: 'de', pipeline_status: 'completed' }),
  // messages.properties: read as plain text with the org's Java properties configuration.
  makeJob({ id: 5, file_id: 40, file_name: 'messages.properties', file_format: 'txt', file_configuration: 'Java properties', target_language: 'de' }),
]

beforeEach(() => {
  mockDeleteFile.mockReset().mockResolvedValue(undefined)
  mockSaveFileToTM.mockReset().mockResolvedValue({
    written: 3, unchanged: 0, tm_writes: 3, no_write_tm_languages: [], skipped: { empty: 1, unconfirmed: 2, auto_approved: 0, no_write_tm: 0 },
  })
})
afterEach(cleanup)

function Where() {
  const l = useLocation()
  return <span data-testid="where">{l.pathname + l.search}</span>
}

function renderTab({ isAdmin = true, isManager = true, url = '/projects/42/files', tabJobs = jobs, readOnly = false } = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[url]}>
        <ProjectFilesTab
          projectId={42}
          jobs={tabJobs}
          isAdmin={isAdmin}
          isManager={isManager}
          uploadLocked={null}
          uploading={false}
          uploadLabel="Upload files"
          onPickFiles={() => {}}
          targetLanguages={['fr', 'de']}
          readOnly={readOnly}
        />
        <Routes><Route path="*" element={<Where />} /></Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const rowOf = (name: string) => screen.getByText(name).closest('tr')!

describe('ProjectFilesTab', () => {
  it('lists one row per file with how ready it is', () => {
    renderTab()
    expect(screen.getAllByRole('row')).toHaveLength(4) // header + 3 files
    expect(within(rowOf('guide.docx')).getByText('In progress')).toBeInTheDocument()
    expect(within(rowOf('guide.docx')).getByText('1 of 2 ready')).toBeInTheDocument()
    expect(within(rowOf('api.md')).getByText('Ready')).toBeInTheDocument()
  })

  it("names the configuration a file was read with after its format, and none for a file read without one", () => {
    renderTab()
    expect(rowOf('messages.properties')).toHaveTextContent(/TXT\s*·\s*Java properties\s*·/)
    expect(within(rowOf('api.md')).queryByTestId('file-configuration-20')).not.toBeInTheDocument()
    // A long name is cut: the full one is reachable by keyboard.
    expect(within(rowOf('messages.properties')).getByText('Java properties')).toHaveAttribute('tabindex', '0')
  })

  it('names the languages behind the count on hover', async () => {
    renderTab()
    await userEvent.hover(screen.getByTestId('file-readiness-10'))
    // Base UI opens a tooltip after its hover delay; allow for it.
    const detail = await screen.findByTestId('file-readiness-detail-10', {}, { timeout: 2000 })
    expect(detail).toHaveTextContent('Ready:fr')
    expect(detail).toHaveTextContent('In progress:de')
  })

  it('opens a file\'s tasks, filtered to that file, when its row is clicked', async () => {
    renderTab()
    await userEvent.click(screen.getByText('api.md'))
    expect(screen.getByTestId('where')).toHaveTextContent('/projects/42?file=20')
  })

  it('selecting files does not open them, and offers bulk actions', async () => {
    renderTab()
    fireEvent.click(screen.getByTestId('select-file-10'))
    fireEvent.click(screen.getByTestId('select-file-20'))
    expect(screen.getByTestId('where')).toHaveTextContent('/projects/42/files')
    expect(screen.getByTestId('file-selected-count')).toHaveTextContent('2 files selected')

    await userEvent.click(screen.getByTestId('file-bulk-delete-btn'))
    await userEvent.click(await screen.findByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(mockDeleteFile).toHaveBeenCalledTimes(2))
    expect(mockDeleteFile).toHaveBeenCalledWith(42, 10)
    expect(mockDeleteFile).toHaveBeenCalledWith(42, 20)
  })

  it('a click anywhere in the checkbox cell toggles it, and never opens the file', () => {
    renderTab()
    const box = screen.getByTestId('select-file-10')
    const cell = box.closest('td')!
    fireEvent.click(cell)
    expect(box).toBeChecked()
    expect(screen.getByTestId('where')).toHaveTextContent('/projects/42/files')
    // On the box itself it toggles once, not twice.
    fireEvent.click(box)
    expect(box).not.toBeChecked()
    expect(screen.getByTestId('where')).toHaveTextContent('/projects/42/files')
  })

  it('a click anywhere in the checkbox header selects all, then clears all', () => {
    renderTab()
    const header = screen.getByTestId('select-all-files').closest('th')!
    fireEvent.click(header)
    expect(screen.getByTestId('file-selected-count')).toHaveTextContent('3 files selected')
    fireEvent.click(header)
    expect(screen.queryByTestId('file-actions-bar')).not.toBeInTheDocument()
  })

  // Re-import acts on one task (a file in one language), so it lives on the
  // Tasks tab and in the editor, not on the file row.
  it('file rows offer no Re-import, even to admins', () => {
    renderTab()
    expect(within(rowOf('guide.docx')).queryByRole('button', { name: /re-import/i })).toBeNull()
  })

  it('shows Delete only to admins — a live project\'s files are admin-only to delete', () => {
    renderTab({ isAdmin: false })
    expect(screen.queryByTestId('delete-file-10')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('select-file-10'))
    expect(screen.queryByTestId('file-bulk-delete-btn')).not.toBeInTheDocument()
  })

  it('saves a file to the TMs for a manager in the languages ticked, and says what was saved and skipped', async () => {
    const user = userEvent.setup()
    renderTab({ isAdmin: false, isManager: true })
    await user.click(screen.getByTestId('save-file-to-tm-10'))
    expect(screen.getByTestId('save-to-tm-languages-de')).toBeChecked()
    expect(screen.getByTestId('save-to-tm-languages-fr')).toBeChecked()
    await user.click(screen.getByTestId('save-to-tm-languages-fr'))
    await user.click(screen.getByTestId('save-to-tm-include-unconfirmed'))
    await user.click(screen.getByTestId('save-to-tm-confirm'))

    expect(mockSaveFileToTM).toHaveBeenCalledWith(10, { include_unconfirmed: true, target_languages: ['de'] })
    const result = await screen.findByTestId('save-to-tm-result')
    expect(result).toHaveTextContent('Saved 3 segments to translation memory.')
    expect(screen.getByTestId('save-to-tm-skipped-unconfirmed')).toHaveTextContent('2 segments: not confirmed')
    expect(screen.getByTestId('save-to-tm-skipped-empty')).toHaveTextContent('1 segment: empty')
    expect(screen.queryByTestId('save-to-tm-skipped-auto_approved')).not.toBeInTheDocument()
  })

  it('offers Save to TM only to managers', () => {
    renderTab({ isAdmin: false, isManager: false })
    expect(screen.queryByTestId('save-file-to-tm-10')).not.toBeInTheDocument()
  })

  it('filters by readiness from the URL, and says when nothing matches', () => {
    renderTab({ url: '/projects/42/files?file_status=ready' })
    expect(screen.queryByText('guide.docx')).not.toBeInTheDocument()
    expect(screen.getByText('api.md')).toBeInTheDocument()
    cleanup()
    renderTab({ url: '/projects/42/files?file_status=failed' })
    expect(screen.getByText('No files match the current filters.')).toBeInTheDocument()
  })

  it('gives a read-only viewer no upload, and opens a file\'s languages in the editor instead of its tasks', async () => {
    renderTab({ isAdmin: false, readOnly: true })
    expect(screen.queryByRole('button', { name: 'Upload files' })).toBeNull()

    // One language: the button opens it.
    const single = within(rowOf('api.md')).getByTestId('task-row-open-3')
    expect(single).toHaveAttribute('href', '/projects/42/jobs/3/edit')
    // Several: a menu, one entry per language; one still in progress does
    // not open yet, as on the portal.
    await userEvent.click(within(rowOf('guide.docx')).getByTestId('file-open-10'))
    expect(await screen.findByTestId('file-open-10-fr')).toHaveAttribute('href', '/projects/42/jobs/1/edit')
    expect(screen.getByTestId('file-open-10-de')).toHaveAttribute('aria-disabled', 'true')

    // A language the customer who sent it reopened by editing opens too.
    cleanup()
    renderTab({ isAdmin: false, readOnly: true, tabJobs: [
      makeJob({ id: 4, file_id: 30, file_name: 'notes.txt', target_language: 'de', pipeline_status: 'in_progress', current_step: 'Task reopen complete' }),
    ] })
    expect(within(rowOf('notes.txt')).getByTestId('task-row-open-4')).toHaveAttribute('href', '/projects/42/jobs/4/edit')
    cleanup()
    renderTab({ isAdmin: false, readOnly: true })

    // A row click no longer leads to the Tasks tab.
    fireEvent.click(screen.getByText('api.md'))
    expect(screen.getByTestId('where')).toHaveTextContent('/projects/42/files')
  })
})
