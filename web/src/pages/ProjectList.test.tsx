// A failed project list must say so: "No projects yet" for a server error
// reads as "your projects are gone".
import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return {
    ...actual,
    listProjectsFilteredPage: vi.fn(),
    getMe: vi.fn().mockResolvedValue({ id: 1, role: 'owner' }),
    listLabels: vi.fn().mockResolvedValue([]),
    listLanguages: vi.fn().mockResolvedValue([]),
    listProjectCreators: vi.fn().mockResolvedValue([]),
    listWorkflows: vi.fn().mockResolvedValue([]),
    archiveProject: vi.fn(),
    unarchiveProject: vi.fn(),
    deleteProject: vi.fn().mockResolvedValue(undefined),
    listTrashedProjectsPage: vi.fn(),
    restoreProject: vi.fn(),
    deleteProjectForever: vi.fn(),
  }
})

import {
  archiveProject, deleteProject, deleteProjectForever, getMe, listTrashedProjectsPage, restoreProject, listLabels, listProjectCreators, listProjectsFilteredPage, listWorkflows, unarchiveProject,
  type Project, type UserProfile,
} from '../api'
import ProjectList from './ProjectList'
import { toast } from 'sonner'

const listMock = vi.mocked(listProjectsFilteredPage)

function Where() {
  const loc = useLocation()
  return <p data-testid="where">{loc.pathname + loc.search}</p>
}

function renderPage(url = '/projects') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[url]}>
        <ProjectList />
        <Where />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('ProjectList when the list fails to load', () => {
  it('shows the error with a Retry, not "No projects yet"', async () => {
    listMock
      .mockRejectedValueOnce(new Error('server unavailable'))
      .mockResolvedValueOnce({
        data: [{ id: 5, name: 'Brochure', status: 'in_progress', source_language: 'en', target_languages: ['de'] } as Project],
        cursor: 0,
        has_more: false,
      })

    renderPage()

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent("Couldn't load the projects: server unavailable")
    expect(screen.queryByText(/No projects yet/)).not.toBeInTheDocument()

    fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }))
    expect(await screen.findByTestId('project-row-5')).toBeInTheDocument()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

describe('ProjectList row actions', () => {
  it('keeps Duplicate, Archive and Delete in their own column, apart from the row text', async () => {
    listMock.mockResolvedValueOnce({
      data: [
        { id: 5, name: 'Brochure', status: 'in_progress', source_language: 'en', target_languages: ['de'], created_by_name: 'Ana Ruiz' } as Project,
        { id: 6, name: 'Leaflet', status: 'draft', source_language: 'en', target_languages: ['fr'] } as Project,
      ],
      cursor: 0,
      has_more: false,
    })

    renderPage()

    const actions = await screen.findByTestId('project-actions-5')
    expect(within(actions).getAllByRole('button').map(b => b.getAttribute('aria-label')))
      .toEqual(['Duplicate', 'Archive project', 'Delete'])
    // Nothing but the buttons: the dates and metadata live in the text column.
    expect(actions).toHaveTextContent(/^$/)
    expect(actions.previousElementSibling).toHaveTextContent('Brochure')
    expect(actions.previousElementSibling).toHaveTextContent(/Created.* by Ana Ruiz/)
    expect(screen.getByTestId('project-creator-5')).toHaveTextContent('Ana Ruiz')

    // A draft can't be duplicated or archived: empty slots take their place,
    // so Delete stays in the same position as on the row above.
    const draftActions = screen.getByTestId('project-actions-6')
    expect(within(draftActions).getAllByRole('button').map(b => b.getAttribute('aria-label')))
      .toEqual(['Delete'])
    expect(draftActions.children).toHaveLength(actions.children.length)
    for (const slot of [draftActions.children[0], draftActions.children[1]]) {
      expect(slot).toHaveAttribute('aria-hidden')
      expect(slot.querySelector('button')).toBeNull()
    }
  })
})

describe('ProjectList failed jobs', () => {
  it('marks a project with failed jobs, whatever its status', async () => {
    listMock.mockResolvedValueOnce({
      data: [
        { id: 7, name: 'Pasted text (3 words)', status: 'in_progress', source_language: 'en', target_languages: ['it'], failed_job_count: 1 } as Project,
        { id: 8, name: 'Brochure', status: 'in_progress', source_language: 'en', target_languages: ['de'], failed_job_count: 0 } as Project,
      ],
      cursor: 0,
      has_more: false,
    })
    renderPage()
    expect(await screen.findByTestId('project-failed-chip-7')).toHaveTextContent('1 failed')
    expect(screen.queryByTestId('project-failed-chip-8')).not.toBeInTheDocument()
  })
})

describe('ProjectList for a customer', () => {
  it('lists their requests with no New project, and asks for no customers or creators', async () => {
    vi.mocked(getMe).mockResolvedValueOnce({ id: 3, role: 'customer' } as UserProfile)
    vi.mocked(listLabels).mockClear()
    vi.mocked(listProjectCreators).mockClear()
    vi.mocked(listWorkflows).mockClear()
    listMock.mockResolvedValueOnce({
      data: [{ id: 7, name: 'Portal · note.txt', status: 'completed', created_via: 'portal', source_language: 'en', target_languages: ['fr'], created_by_name: 'Rita Customer' } as Project],
      cursor: 0,
      has_more: false,
    })
    renderPage()

    expect(await screen.findByTestId('project-row-7')).toHaveAttribute('href', '/projects/7')
    expect(screen.queryByText('New project')).not.toBeInTheDocument()
    expect(screen.queryByText('Customer:')).not.toBeInTheDocument()
    expect(screen.queryByTestId('project-actions-7')).not.toBeInTheDocument()
    expect(listLabels).not.toHaveBeenCalled()
    expect(listProjectCreators).not.toHaveBeenCalled()
    // Every row is their own: no "by <name>", and no Workflow filter.
    expect(screen.queryByTestId('project-creator-7')).not.toBeInTheDocument()
    expect(screen.queryByTestId('filter-workflow')).not.toBeInTheDocument()
    expect(listWorkflows).not.toHaveBeenCalled()
  })
})

describe('ProjectList rows', () => {
  it('marks a project made anywhere but the Projects page with its platform', async () => {
    listMock.mockResolvedValueOnce({
      data: [
        { id: 11, name: 'In app', status: 'in_progress', created_via: 'app', source_language: 'en', target_languages: ['de'] } as Project,
        { id: 12, name: 'By API', status: 'in_progress', created_via: 'api', source_language: 'en', target_languages: ['de'] } as Project,
        { id: 13, name: 'From portal', status: 'in_progress', created_via: 'portal', source_language: 'en', target_languages: ['de'] } as Project,
      ],
      cursor: 0,
      has_more: false,
    })
    renderPage()

    expect(await screen.findByTestId('project-platform-chip-12')).toHaveTextContent('API')
    expect(screen.getByTestId('project-platform-chip-13')).toHaveTextContent('Portal')
    expect(screen.queryByTestId('project-platform-chip-11')).not.toBeInTheDocument()
  })
})

// A portal draft waits on the Portal page for its languages; the New project
// form would show it with the wrong workflow and turn it into a plain project.
describe('ProjectList draft rows', () => {
  it('opens my portal draft on the Portal page and an app draft in the form', async () => {
    listMock.mockResolvedValueOnce({
      data: [
        { id: 21, name: 'a.docx', status: 'draft', created_via: 'portal', created_by: 1, source_language: 'en', target_languages: [] } as unknown as Project,
        { id: 22, name: 'Leaflet', status: 'draft', created_via: 'app', created_by: 1, source_language: 'en', target_languages: ['fr'] } as Project,
        { id: 23, name: 'Brochure', status: 'in_progress', created_via: 'portal', created_by: 1, source_language: 'en', target_languages: ['de'] } as Project,
      ],
      cursor: 0,
      has_more: false,
    })
    renderPage()

    expect(await screen.findByTestId('project-row-21')).toHaveAttribute('href', '/portal')
    expect(screen.getByTestId('project-row-22')).toHaveAttribute('href', '/projects/new?draft=22')
    expect(screen.getByTestId('project-row-23')).toHaveAttribute('href', '/projects/23')
  })

  it("does not open someone else's portal draft, which only its creator can finish", async () => {
    listMock.mockResolvedValueOnce({
      data: [
        { id: 24, name: 'b.docx', status: 'draft', created_via: 'portal', created_by: 7, created_by_name: 'Rita Requester', source_language: 'en', target_languages: [] } as unknown as Project,
      ],
      cursor: 0,
      has_more: false,
    })
    renderPage()

    const row = await screen.findByTestId('project-row-24')
    expect(row).not.toHaveAttribute('href')
    expect(row.closest('a')).toBeNull()
    // Delete still works on it.
    expect(within(screen.getByTestId('project-actions-24')).getByRole('button', { name: 'Delete' })).toBeInTheDocument()
  })
})

// Archive and Unarchive are manager-level. Archiving asks first; unarchiving
// only puts the project back, so it does not. The row is a link to the
// project, and neither click may open it.
describe('ProjectList archive', () => {
  const archiveMock = vi.mocked(archiveProject)
  const unarchiveMock = vi.mocked(unarchiveProject)
  const brochure = { id: 5, name: 'Brochure', status: 'in_progress', source_language: 'en', target_languages: ['de'] } as Project
  const archivedBrochure = { ...brochure, status: 'on_hold', archived_at: '2026-12-01T10:00:00Z' } as Project
  // Every fetch of the list, the refetch after a mutation included.
  const listOf = (...data: Project[]) => { listMock.mockResolvedValue({ data, cursor: 0, has_more: false }) }

  beforeEach(() => {
    archiveMock.mockReset().mockResolvedValue(archivedBrochure)
    unarchiveMock.mockReset().mockResolvedValue(brochure)
  })
  afterEach(() => { listMock.mockReset() })

  it('archives a project after the confirm dialog, without opening it', async () => {
    listOf(brochure)
    renderPage()

    const button = await screen.findByTestId('archive-project-5')
    expect(button).toHaveAccessibleName('Archive project')
    fireEvent.click(button)
    expect(await screen.findByText('Archive project "Brochure"?')).toBeInTheDocument()
    expect(archiveMock).not.toHaveBeenCalled()
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects$/)

    fireEvent.click(screen.getByTestId('confirm-archive-project'))
    await waitFor(() => expect(archiveMock).toHaveBeenCalledExactlyOnceWith(5))
    expect(unarchiveMock).not.toHaveBeenCalled()
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects$/)

    // Control: a click on the row itself does open the project, so the
    // location above would have shown a navigation.
    fireEvent.click(screen.getByTestId('project-row-5'))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects\/5$/)
  })

  it('unarchives an archived project at once, without a dialog or opening it', async () => {
    listOf(archivedBrochure)
    renderPage('/projects?status=archived')

    const button = await screen.findByTestId('unarchive-project-5')
    expect(button).toHaveAccessibleName('Unarchive project')
    expect(screen.queryByTestId('archive-project-5')).not.toBeInTheDocument()
    fireEvent.click(button)

    await waitFor(() => expect(unarchiveMock).toHaveBeenCalledExactlyOnceWith(5))
    expect(screen.queryByTestId('confirm-archive-project')).not.toBeInTheDocument()
    expect(archiveMock).not.toHaveBeenCalled()
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects\?status=archived$/)
  })

  it('marks an archived row Archived, beside the status it keeps', async () => {
    listOf(archivedBrochure, { id: 6, name: 'Leaflet', status: 'in_progress', source_language: 'en', target_languages: ['fr'] } as Project)
    renderPage('/projects?status=archived')

    expect(await screen.findByTestId('project-archived-chip-5')).toHaveTextContent('Archived')
    expect(within(screen.getByTestId('project-row-5')).getByText('On hold')).toBeInTheDocument()
    expect(screen.queryByTestId('project-archived-chip-6')).not.toBeInTheDocument()
  })

  it('a project manager may archive, but Delete stays owner/admin', async () => {
    vi.mocked(getMe).mockResolvedValueOnce({ id: 2, role: 'project_manager' } as UserProfile)
    listOf(brochure)
    renderPage()

    const actions = await screen.findByTestId('project-actions-5')
    expect(within(actions).getAllByRole('button').map(b => b.getAttribute('aria-label')))
      .toEqual(['Duplicate', 'Archive project'])
  })

  it('a customer gets no Archive', async () => {
    vi.mocked(getMe).mockResolvedValueOnce({ id: 3, role: 'customer' } as UserProfile)
    listOf(brochure)
    renderPage()

    expect(await screen.findByTestId('project-row-5')).toBeInTheDocument()
    expect(screen.queryByTestId('archive-project-5')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /archive/i })).not.toBeInTheDocument()
  })

  it('the empty Archived list says how a project gets there', async () => {
    listOf()
    renderPage('/projects?status=archived')

    expect(await screen.findByText('No archived projects. Archive a project from its row to keep it out of the list.')).toBeInTheDocument()
    expect(listMock).toHaveBeenCalledWith({ status: 'archived' }, 0, expect.any(Number))
  })

  it('Archived plus another filter that matches nothing reads as a filter miss', async () => {
    listOf()
    renderPage('/projects?status=archived&q=zzz')

    expect(await screen.findByText(/No projects match the current filters/)).toBeInTheDocument()
  })
})

describe('ProjectList Trash', () => {
  const trashMock = vi.mocked(listTrashedProjectsPage)
  beforeEach(() => { vi.clearAllMocks() })

  it('lists deleted projects with the day they go for good, and restores one', async () => {
    trashMock.mockResolvedValueOnce({
      data: [{
        id: 9, name: 'Old brochure', status: 'completed', source_language: 'en', target_languages: ['de'],
        deleted_at: '2026-12-01T10:00:00Z', purge_after: '2026-12-31T10:00:00Z',
      }],
      cursor: 0,
      has_more: false,
    }).mockResolvedValue({ data: [], cursor: 0, has_more: false })
    vi.mocked(restoreProject).mockResolvedValueOnce({ id: 9 } as Project)

    renderPage('/projects?status=trash&q=old')

    const row = await screen.findByTestId('trash-row-9')
    expect(row).toHaveTextContent('Old brochure')
    expect(row).toHaveTextContent('Completed')
    expect(screen.getByTestId('trash-purge-9')).toHaveTextContent(/Deleted for good on/)
    expect(trashMock).toHaveBeenCalledWith('old', 0, 50)
    expect(listMock).not.toHaveBeenCalled()
    // Trash is narrowed by name only.
    expect(screen.queryByTestId('filter-deadline')).not.toBeInTheDocument()

    fireEvent.click(within(row).getByRole('button', { name: 'Restore' }))
    await waitFor(() => expect(restoreProject).toHaveBeenCalledWith(9, expect.anything()))
    // The list loads again, without the restored project.
    expect(await screen.findByText('No deleted projects match this search.')).toBeInTheDocument()
    expect(screen.queryByTestId('trash-row-9')).not.toBeInTheDocument()
    expect(toast.success).toHaveBeenCalledWith('Project restored')
  })

  it('deletes a project in Trash forever after a confirm', async () => {
    trashMock.mockResolvedValueOnce({
      data: [{
        id: 9, name: 'Old brochure', status: 'completed', source_language: 'en', target_languages: ['de'],
        deleted_at: '2026-12-01T10:00:00Z', purge_after: '2026-12-31T10:00:00Z',
      }],
      cursor: 0,
      has_more: false,
    }).mockResolvedValue({ data: [], cursor: 0, has_more: false })
    vi.mocked(deleteProjectForever).mockResolvedValueOnce(undefined)

    renderPage('/projects?status=trash')

    const row = await screen.findByTestId('trash-row-9')
    fireEvent.click(within(row).getByRole('button', { name: 'Delete Old brochure forever' }))
    expect(await screen.findByText('Delete project "Old brochure" forever?')).toBeInTheDocument()
    expect(deleteProjectForever).not.toHaveBeenCalled()
    fireEvent.click(screen.getByTestId('confirm-delete-forever'))
    await waitFor(() => expect(deleteProjectForever).toHaveBeenCalledWith(9, expect.anything()))
    expect(await screen.findByText('Trash is empty.')).toBeInTheDocument()
    expect(toast.success).toHaveBeenCalledWith('Project deleted for good')
  })

  it('offers Trash to owners and admins only', async () => {
    listMock.mockResolvedValue({
      data: [{ id: 5, name: 'Brochure', status: 'in_progress', source_language: 'en', target_languages: ['de'] } as Project],
      cursor: 0,
      has_more: false,
    })
    vi.mocked(getMe).mockResolvedValueOnce({ id: 2, role: 'project_manager' } as UserProfile)
    renderPage('/projects?status=trash')

    // A project manager on a Trash link is taken to the Active list, without
    // a Trash option, so the other filters work again.
    expect(await screen.findByTestId('project-row-5')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects$/))
    expect(listMock).toHaveBeenCalledWith({}, 0, 50)
    expect(trashMock).not.toHaveBeenCalled()
    expect(screen.getByTestId('filter-status')).toHaveTextContent('Active')
    fireEvent.click(screen.getByTestId('filter-status'))
    expect(screen.queryByTestId('filter-status-trash')).not.toBeInTheDocument()
  })

  it('says a deleted project goes to Trash, and a draft does not', async () => {
    listMock.mockResolvedValue({
      data: [
        { id: 5, name: 'Brochure', status: 'in_progress', source_language: 'en', target_languages: ['de'] } as Project,
        { id: 6, name: 'Leaflet', status: 'draft', source_language: 'en', target_languages: ['fr'] } as Project,
      ],
      cursor: 0,
      has_more: false,
    })
    renderPage()

    const live = await screen.findByTestId('project-row-5')
    fireEvent.click(within(live).getByRole('button', { name: 'Delete' }))
    expect(await screen.findByText(/It goes to Trash/)).toBeInTheDocument()
    fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Project moved to Trash'))
    expect(deleteProject).toHaveBeenCalledWith(5)

    fireEvent.click(within(screen.getByTestId('project-row-6')).getByRole('button', { name: 'Delete' }))
    expect(await screen.findByText(/also delete all its files/)).toBeInTheDocument()
    fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Project deleted'))
    expect(deleteProject).toHaveBeenCalledWith(6)
  })
})
