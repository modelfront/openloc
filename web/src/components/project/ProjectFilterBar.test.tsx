import { describe, it, expect, vi } from 'vitest'
import { render, screen, waitFor, fireEvent } from '@testing-library/react'
import { useEffect } from 'react'
import { MemoryRouter, Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  listLabels: () => Promise.resolve([
    { id: 1, name: 'Customer', system: true, system_key: 'customer', in_use: true, values: [{ id: 11, value: 'Acme', in_use: true, project_count: 1 }] },
    { id: 2, name: 'Domain', system: true, system_key: 'domain', in_use: true, values: [{ id: 21, value: 'Legal', in_use: true, project_count: 1 }] },
    { id: 3, name: 'Region', system: false, in_use: true, values: [{ id: 31, value: 'EMEA', in_use: true, project_count: 1 }, { id: 32, value: 'APAC', in_use: true, project_count: 1 }] },
  ]),
  listLanguages: () => Promise.resolve([{ code: 'en', name: 'English' }, { code: 'fr', name: 'French' }]),
  listProjectCreators: vi.fn((q: string) => Promise.resolve(
    q === 'example' ? [{ id: 3, name: 'Bob' }] : [{ id: 2, name: 'Ana Ruiz' }],
  )),
  listWorkflows: () => Promise.resolve([{ id: 7, name: 'Review', steps: [] }]),
}))

import { listProjectCreators } from '../../api'
import { ProjectFilterBar } from './ProjectFilterBar'

// Another component leaves the page in the same render, the way a guided tour
// started from ?tour= does.
function LeaveAtOnce() {
  const navigate = useNavigate()
  useEffect(() => { navigate('/ai/prompts') }, [navigate])
  return null
}

function Where() {
  const loc = useLocation()
  return <p data-testid="where">{loc.pathname + loc.search}</p>
}

describe('ProjectFilterBar', () => {
  it('does not write the URL on mount, so it never pulls the page back', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/projects?tour=tour-ai-prompts']}>
          <Routes>
            <Route path="/projects" element={<><LeaveAtOnce /><ProjectFilterBar myUserId={1} /></>} />
            <Route path="/ai/prompts" element={<Where />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await waitFor(() => expect(screen.getByTestId('where')).toBeInTheDocument())
    // Past the search debounce.
    await new Promise(r => setTimeout(r, 400))
    expect(screen.getByTestId('where')).toHaveTextContent('/ai/prompts')
  })

  it('Clear filters clears the search too, and it stays cleared', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/projects?q=acme&status=draft']}>
          <Routes>
            <Route path="/projects" element={<><ProjectFilterBar myUserId={1} /><Where /></>} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(screen.getByTestId('project-search')).toHaveValue('acme')

    fireEvent.click(screen.getByTestId('filter-clear-all'))
    // Past the search debounce.
    await new Promise(r => setTimeout(r, 400))

    expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects$/)
    expect(screen.getByTestId('project-search')).toHaveValue('')
  })

  it('Deadline takes several bands, keeps them in filter order, and All clears them', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/projects']}>
          <Routes>
            <Route path="/projects" element={<><ProjectFilterBar myUserId={1} /><Where /></>} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByTestId('filter-deadline'))
    fireEvent.click(await screen.findByTestId('filter-deadline-approaching'))
    // The popover stays open for the next pick.
    fireEvent.click(screen.getByTestId('filter-deadline-overdue'))
    expect(screen.getByTestId('where')).toHaveTextContent('/projects?deadline=overdue%2Capproaching')
    expect(screen.getByTestId('filter-deadline')).toHaveTextContent('Overdue, Due within 24h')
    expect(screen.getByTestId('filter-deadline-overdue')).toHaveAttribute('aria-pressed', 'true')

    // Unticking one keeps the other.
    fireEvent.click(screen.getByTestId('filter-deadline-overdue'))
    expect(screen.getByTestId('where')).toHaveTextContent('/projects?deadline=approaching')
    expect(screen.getByTestId('filter-deadline-overdue')).toHaveAttribute('aria-pressed', 'false')

    fireEvent.click(screen.getByTestId('filter-deadline-all'))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects$/)
    expect(screen.getByTestId('filter-deadline')).toHaveTextContent('Deadline:All')
  })

  // Status, Deadline, Workflow and Created by are always on the bar; the
  // rest wait behind the filter icon and show a chip only while set.
  it('a filter picked from the icon shows as a chip before the icon, and its × takes it off', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/projects']}>
          <Routes>
            <Route path="/projects" element={<><ProjectFilterBar myUserId={1} /><Where /></>} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    const bar = screen.getByTestId('project-filter-bar')
    const order = () => [...bar.children].map(c => c.getAttribute('data-testid') ?? c.querySelector('[data-testid]')?.getAttribute('data-testid'))
    expect(order()).toEqual(['project-search', 'filter-status', 'filter-deadline', 'filter-workflow', 'filter-created-by', 'project-filter-menu'])

    fireEvent.click(screen.getByTestId('project-filter-menu'))
    expect(screen.getByTestId('project-filter-menu-option-customer')).toBeInTheDocument()
    fireEvent.click(screen.getByTestId('project-filter-menu-option-source'))
    fireEvent.click(await screen.findByRole('button', { name: /French/ }))

    expect(screen.getByTestId('where')).toHaveTextContent('/projects?source=fr')
    expect(screen.getByTestId('filter-source')).toHaveTextContent('Source language:FR')
    expect(order()).toEqual([
      'project-search', 'filter-status', 'filter-deadline', 'filter-workflow', 'filter-created-by', 'filter-source', 'project-filter-menu', 'filter-clear-all',
    ])

    fireEvent.click(screen.getByTestId('filter-source-remove'))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects$/)
    expect(screen.queryByTestId('filter-source')).not.toBeInTheDocument()
  })

  it('searches inside a list from data, not inside Status or Deadline', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/projects']}>
          <Routes>
            <Route path="/projects" element={<ProjectFilterBar myUserId={1} />} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByTestId('filter-status'))
    expect(await screen.findByText('In progress')).toBeInTheDocument()
    expect(screen.queryByTestId('filter-status-search')).not.toBeInTheDocument()

    fireEvent.click(screen.getByTestId('filter-deadline'))
    expect(await screen.findByTestId('filter-deadline-overdue')).toBeInTheDocument()
    expect(screen.queryByTestId('filter-deadline-search')).not.toBeInTheDocument()

    fireEvent.click(screen.getByTestId('filter-created-by'))
    expect(await screen.findByTestId('filter-created-by-search')).toBeInTheDocument()

    // The icon's menu searches the picked filter's options too.
    fireEvent.click(screen.getByTestId('project-filter-menu'))
    fireEvent.click(screen.getByTestId('project-filter-menu-option-target'))
    const box = await screen.findByTestId('project-filter-menu-search')
    fireEvent.change(box, { target: { value: 'eng' } })
    expect(screen.getByRole('button', { name: /English/ })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /French/ })).not.toBeInTheDocument()
  })

  function renderBar(url = '/projects') {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={[url]}>
          <Routes>
            <Route path="/projects" element={<><ProjectFilterBar myUserId={1} /><Where /></>} />
          </Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
  }

  // No status is Active, every project not archived: the chip must not say
  // "All" while the archived projects are left out.
  it('Status reads Active by default; Archived and Active switch the list', async () => {
    renderBar()
    expect(screen.getByTestId('filter-status')).toHaveTextContent('Status:Active')

    fireEvent.click(screen.getByTestId('filter-status'))
    const archivedOption = await screen.findByTestId('filter-status-archived')
    expect(archivedOption).toHaveTextContent('Archived')
    // The Status list is one style: Archived draws as many icons as a status.
    expect(archivedOption.querySelectorAll('svg')).toHaveLength(
      screen.getByTestId('filter-status-on_hold').querySelectorAll('svg').length,
    )
    fireEvent.click(archivedOption)
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects\?status=archived$/)
    expect(screen.getByTestId('filter-status')).toHaveTextContent('Status:Archived')

    fireEvent.click(screen.getByTestId('filter-status'))
    fireEvent.click(await screen.findByTestId('filter-status-active'))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects$/)
    expect(screen.getByTestId('filter-status')).toHaveTextContent('Status:Active')
  })

  it('Workflow picks a kind or one workflow, never both', async () => {
    renderBar()
    fireEvent.click(screen.getByTestId('filter-workflow'))
    fireEvent.click(await screen.findByTestId('filter-workflow-ai'))
    expect(screen.getByTestId('where')).toHaveTextContent('/projects?workflow=ai')
    expect(screen.getByTestId('filter-workflow')).toHaveTextContent('Workflow:Raw MT/AI')

    fireEvent.click(screen.getByTestId('filter-workflow'))
    fireEvent.click(await screen.findByRole('button', { name: 'Review' }))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects\?workflow_id=7$/)
    expect(screen.getByTestId('filter-workflow')).toHaveTextContent('Workflow:Review')
  })

  // Team and Customers wear the icons they have everywhere else.
  it('Created by shows Team with the people icon and Customers with the user group icon', async () => {
    renderBar('/projects')
    fireEvent.click(screen.getByTestId('filter-created-by'))
    expect((await screen.findByTestId('filter-created-by-team')).querySelector('svg.lucide-users')).not.toBeNull()
    expect(screen.getByTestId('filter-created-by-customers').querySelector('svg.lucide-user-group')).not.toBeNull()
  })

  it('Created by picks a group or a person, never both', async () => {
    renderBar('/projects?created_by=2')
    fireEvent.click(screen.getByTestId('filter-created-by'))
    fireEvent.click(await screen.findByTestId('filter-created-by-customers'))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects\?creator=customers$/)
    expect(screen.getByTestId('filter-created-by')).toHaveTextContent('Created by:Customers')

    fireEvent.click(screen.getByTestId('filter-created-by'))
    fireEvent.click(await screen.findByRole('button', { name: 'Ana Ruiz' }))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects\?created_by=2$/)
  })

  it('Created by searches the creators on the server and shows what it returns', async () => {
    vi.mocked(listProjectCreators).mockClear()
    renderBar('/projects?created_by=2')
    await waitFor(() => expect(listProjectCreators).toHaveBeenCalledWith('', 2))
    fireEvent.click(screen.getByTestId('filter-created-by'))
    // The server matched Bob on his email, which the option does not show.
    fireEvent.change(await screen.findByTestId('filter-created-by-search'), { target: { value: 'example' } })
    await waitFor(() => expect(listProjectCreators).toHaveBeenCalledWith('example', 2))
    expect(await screen.findByRole('button', { name: 'Bob' })).toBeInTheDocument()
  })

  it('offers the extra filters in the New project order, with Platform last', async () => {
    renderBar()
    fireEvent.click(screen.getByTestId('project-filter-menu'))
    // The labels arrive after the first render.
    await screen.findByTestId('project-filter-menu-option-label-3')
    const keys = screen.getAllByTestId(/^project-filter-menu-option-/).map(o => o.getAttribute('data-testid')!.replace('project-filter-menu-option-', ''))
    expect(keys).toEqual(['source', 'target', 'customer', 'label-2', 'label-3', 'platform'])

    fireEvent.click(screen.getByTestId('project-filter-menu-option-platform'))
    fireEvent.click(await screen.findByTestId('filter-platform-mcp'))
    expect(screen.getByTestId('where')).toHaveTextContent('/projects?created_via=mcp')
    expect(screen.getByTestId('filter-platform')).toHaveTextContent('Platform:MCP')
    expect(screen.getByTestId('filter-platform').querySelector('svg')).not.toBeNull()
  })

  it('label filters share one param: a pick replaces its own label only', async () => {
    renderBar('/projects?labels=21,31')
    expect(await screen.findByTestId('filter-label-2')).toHaveTextContent('Domain:Legal')
    expect(screen.getByTestId('filter-label-3')).toHaveTextContent('Region:EMEA')
    // Two chips, two in the count.
    expect(screen.getByTestId('filter-clear-all')).toHaveTextContent('(2)')

    fireEvent.click(screen.getByTestId('filter-label-3'))
    fireEvent.click(await screen.findByRole('button', { name: 'APAC' }))
    expect(screen.getByTestId('where')).toHaveTextContent('/projects?labels=21%2C32')

    fireEvent.click(screen.getByTestId('filter-label-2-remove'))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\/projects\?labels=32$/)
  })

  it('Clear filters counts the label chips shown', async () => {
    // Two values of one label: one chip.
    renderBar('/projects?labels=31,32')
    expect(await screen.findByTestId('filter-label-3')).toBeInTheDocument()
    expect(screen.getByTestId('filter-clear-all')).toHaveTextContent('(1)')
  })

  it('Clear filters stays on the bar for a label id no label has', async () => {
    renderBar('/projects?labels=999')
    // The labels have loaded once the menu lists them.
    fireEvent.click(screen.getByTestId('project-filter-menu'))
    await screen.findByTestId('project-filter-menu-option-label-3')
    expect(screen.getByTestId('filter-clear-all')).toHaveTextContent('(1)')
  })
})
