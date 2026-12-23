// A customer's project page: their own portal request, read-only. Their
// shell says they are a customer, so the page never waits for `me`. The
// server answers only the routes a customer may read (the fetch stub below
// mirrors that), so every tab must render from those alone: no org-wide list,
// no control that writes, no link to a manager page.
import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { onlineManager, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import ProjectDetail from './ProjectDetail'
import { REQUESTER_PROJECT_TABS } from '@/lib/customer-project-tabs'
import { queryKeys } from '@/lib/query-keys'
import { expectTooltip } from '@/test/tooltip'

const project = {
  id: 42, name: 'Portal · note.txt', status: 'completed', source_language: 'en', target_languages: ['de'],
  created_via: 'portal', template_id: 8,
}

const settings = {
  project: {
    ...project, fuzzy_threshold: 0.75, mt_on_upload: true, tm_on_upload: true, auto_complete: true,
    qa_profile_id: 7, mt_router_id: 11, mt_router_name: 'Portal router', workflow_id: 3, workflow_name: 'Review flow',
    workflow_edited: false, segmentation_profile_id: 1, segmentation_profile_name: 'Sentences', filter_profiles: [],
    linguist_terms: 'off', tm_lookup_order: 'priority', sublanguage_penalty_pct: 1, near_exact_penalty_pct: 1,
    reverse_penalty_pct: 5,
  },
  tm_assignments: [{ id: 1, settings_profile_id: 1, tm_id: 5, mode: 'read', priority: 0, penalty_pct: 0 }],
  tm_profile: null,
  term_assignments: [{ id: 2, project_id: 42, term_base_id: 6, source_language: 'en', target_language: 'de', mode: 'read', priority: 0 }],
  workflow_steps: [{
    id: 9, name: 'Review', step_order: 1, role_required: 'linguist', default_assignee: 3, step_type: 'human',
    step_definition_id: 1, ai_router_id: null, default_vendor_tenant_id: null, settings_profile_id: 1, created_at: '',
    deadline: null, language_deadlines: [], locked: false, reached_jobs: 0,
  }],
  names: {
    tms: { 5: 'Client TM' }, term_bases: { 6: 'Client terms' }, qa_profiles: { 7: 'Strict QA' }, templates: { 8: 'Raw MT' },
    users: { 3: 'Pat Manager', 4: 'Robin Reviewer' }, ai_routers: {}, vendors: {},
  },
}

const analysis = {
  id: 1, name: 'First run', status: 'completed', tenant_id: 1, project_id: 42, source_language: 'en', job_ids: [1],
  created_at: '2026-10-01T10:00:00Z', completed_at: '2026-10-01T10:01:00Z', settings_snapshot: '', is_auto: false, deleted_at: '',
}

// One breakdown row; the bands it leaves out count as zero.
const breakdown = { id: 1, analysis_id: 1, job_id: 1, target_language: 'de', job_name_snapshot: 'note.txt · de' }

const event = {
  id: 1, event_type: 'file.renamed', actor: { id: 2, name: 'Pat Manager', email: '' }, file_id: null, job_id: null,
  details: { file_name: 'note.txt', old_name: 'a.txt' }, created_at: '2026-10-01T10:00:00Z',
}

// A step's assignee moves from user 3 to user 4: the Changes cell names them
// from the settings' names, never from the org's member list.
const stepsEvent = {
  id: 2, event_type: 'project.workflow_steps_set', actor: { id: 2, name: 'Pat Manager', email: '' }, file_id: null,
  job_id: null, created_at: '2026-10-01T11:00:00Z',
  details: {
    before: [{ name: 'Review', role_required: 'linguist', default_assignee: 3 }],
    after: [{ name: 'Review', role_required: 'linguist', default_assignee: 4 }],
  },
}

// What the server lets a customer read here; anything else is 403.
const OPEN: [RegExp, unknown][] = [
  [/^\/auth\/me$/, { data: { id: 1, role: 'customer' } }],
  [/^\/languages$/, { data: [] }],
  [/^\/projects\/42$/, { data: project }],
  [/^\/projects\/42\/jobs(\?.*)?$/, { data: [] }],
  [/^\/projects\/42\/settings$/, { data: settings }],
  [/^\/projects\/42\/analyses$/, { data: [analysis] }],
  [/^\/analyses\/1$/, { data: { analysis, breakdowns: [breakdown] } }],
  [/^\/projects\/42\/events(\?.*)?$/, { data: [stepsEvent, event], cursor: 2, has_more: false }],
]

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })

/** Answer every request by its path without `/api`. */
function stubApi(answer: (path: string, init?: RequestInit) => Response) {
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => answer(String(url).replace(/^\/api/, ''), init)))
}

let calls: string[] = []

beforeEach(() => {
  calls = []
  stubApi(path => {
    calls.push(path)
    const hit = OPEN.find(([re]) => re.test(path))
    return hit ? json(hit[1]) : json({ error: { code: 'requester_restricted', message: 'no' } }, 403)
  })
})
afterEach(() => { vi.unstubAllGlobals() })

function Where() {
  return <span data-testid="where">{useLocation().pathname}</span>
}

const newClient = () => new QueryClient({ defaultOptions: { queries: { retry: false } } })

function renderAt(path: string, { customer = true, qc = newClient() } = {}) {
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/projects/new" element={null} />
          <Route path="/projects/:projectId" element={<ProjectDetail customer={customer} />} />
          {REQUESTER_PROJECT_TABS.map(tab => (
            <Route key={tab} path={`/projects/:projectId/${tab}`} element={<ProjectDetail customer={customer} />} />
          ))}
        </Routes>
        <Routes><Route path="*" element={<Where />} /></Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

/** Every request went to a route the server opens to a customer. */
function expectOnlyOpenReads() {
  const closed = calls.filter(p => !OPEN.some(([re]) => re.test(p)))
  expect(closed).toEqual([])
}

/** No link leaves the request for a manager page. */
function expectNoManagerLinks(panel: HTMLElement) {
  for (const a of within(panel).queryAllByRole('link')) {
    expect(a.getAttribute('href')).not.toMatch(/^\/(ai|mt|memories|terminology|qa-profiles|workflows|settings|templates|file-configurations)/)
  }
}

describe('ProjectDetail for a customer', () => {
  it('opens on Files, offers the read-only tabs but not Tasks, and no upload', async () => {
    renderAt('/projects/42')

    expect(await screen.findByTestId('project-files')).toBeInTheDocument()
    expect(screen.getByTestId('where')).toHaveTextContent('/projects/42/files')
    const tabs = screen.getAllByRole('link').map(l => l.textContent)
    expect(tabs).toEqual(expect.arrayContaining(['Files', 'Analyses', 'Workflow', 'Settings', 'History']))
    expect(tabs).not.toContain('Tasks')
    expect(screen.queryByRole('button', { name: 'Upload files' })).not.toBeInTheDocument()
    expect(screen.queryByTestId('project-metadata-strip')).not.toBeInTheDocument()
    expectOnlyOpenReads()
  })

  it('Analyses: lists and opens them, with no New analysis and no delete', async () => {
    renderAt('/projects/42/analyses')

    const row = await screen.findByTestId('analysis-row-1')
    expect(screen.getByTestId('where')).toHaveTextContent('/projects/42/analyses')
    expect(screen.queryByRole('button', { name: /New analysis/ })).not.toBeInTheDocument()
    expect(within(row).queryByRole('button', { name: /Delete/ })).not.toBeInTheDocument()
    expect(within(row).getByTestId('analysis-export-1')).toBeEnabled()

    fireEvent.click(within(row).getByText('First run'))
    const detail = await screen.findByTestId('analysis-detail-1')
    expect(await within(detail).findByText('note.txt · de')).toBeInTheDocument()
    expect(calls).toContain('/analyses/1')
    expectOnlyOpenReads()
  })

  it('Workflow: the steps and their assignee by name, with no picker or step editing', async () => {
    renderAt('/projects/42/workflow')

    expect(await screen.findByText('→ Pat Manager')).toBeInTheDocument()
    const panel = screen.getByTestId('project-panel')
    expect(within(panel).getByText('Portal router')).toBeInTheDocument()
    expect(within(panel).getByTestId('use-workflow-select')).toBeDisabled()
    expect(within(panel).queryByRole('button', { name: /Edit steps/ })).not.toBeInTheDocument()
    expect(within(panel).queryByTestId('workflow-open')).not.toBeInTheDocument()
    expectNoManagerLinks(panel)
    expectOnlyOpenReads()
  })

  it('Settings: names from the settings, every control disabled, nothing to save or open', async () => {
    renderAt('/projects/42/settings')

    expect(await screen.findByText('Client TM')).toBeInTheDocument()
    const panel = screen.getByTestId('project-panel')
    expect(within(panel).getByText('Client terms')).toBeInTheDocument()
    expect(within(panel).getByTestId('based-on-template')).toHaveTextContent('Raw MT')
    expect(within(panel).getByTestId('qa-profile-select')).toHaveTextContent('Strict QA')
    expect(within(panel).getByTestId('mt-router-select')).toHaveTextContent('Portal router')
    expect(within(panel).getByTestId('segmentation-profile-select')).toHaveTextContent('Sentences')
    for (const id of ['qa-profile-select', 'mt-router-select', 'segmentation-profile-select', 'tm-profile-select']) {
      expect(within(panel).getByTestId(id)).toBeDisabled()
    }
    for (const box of within(panel).queryAllByRole('checkbox')) expect(box).toBeDisabled()
    expect(within(panel).queryByTestId('resource-select')).not.toBeInTheDocument()
    expect(within(panel).queryByRole('button', { name: /Remove|Delete|Save as TM profile|Detach/ })).not.toBeInTheDocument()
    for (const id of ['mt-router-open', 'qa-profile-open', 'segmentation-profile-open', 'tm-profile-open']) {
      expect(within(panel).queryByTestId(id)).not.toBeInTheDocument()
    }
    expectNoManagerLinks(panel)
    expectOnlyOpenReads()
  })

  it('History: actors by name, with no User filter', async () => {
    renderAt('/projects/42/history')

    expect(await screen.findByTestId('project-history-list')).toBeInTheDocument()
    expect(screen.getAllByText('Pat Manager').length).toBeGreaterThan(0)
    expect(screen.getByTestId('history-filter-type')).toBeInTheDocument()
    expect(screen.queryByTestId('history-filter-user')).not.toBeInTheDocument()
    const changes = await screen.findByText('Robin Reviewer')
    expect(changes.closest('[data-testid="event-changes"]')).toHaveTextContent('assignee Pat Manager→Robin Reviewer')
    expect(calls.filter(p => p.startsWith('/members'))).toEqual([])
    expectOnlyOpenReads()
  })
})

// The org's own page for an archived project: read-only for everyone until a
// manager unarchives it, and the banner says so first. The stub answers the
// reads a member's page makes, and an unarchive clears archived_at the way
// the server does.
describe('ProjectDetail for an archived project', () => {
  const ARCHIVED_AT = '2026-12-01T10:00:00Z'
  let current: Record<string, unknown>
  let role: string
  let posts: string[]

  beforeEach(() => {
    current = { ...project, name: 'Brochure', status: 'in_progress', created_via: 'app', archived_at: ARCHIVED_AT }
    role = 'owner'
    posts = []
    stubApi((path, init) => {
      if (init?.method === 'POST') {
        posts.push(path)
        if (path === '/projects/42/unarchive') {
          current = { ...current, archived_at: null }
          return json({ data: current })
        }
        return json({ error: { message: 'unexpected write' } }, 500)
      }
      if (path === '/auth/me') return json({ data: { id: 1, role } })
      if (path === '/projects/42') return json({ data: current })
      if (path === '/projects/42/settings') return json({ data: settings })
      return json({ data: [] })
    })
  })

  it('a manager sees the banner, read-only details and a locked upload; Unarchive gives the project back', async () => {
    renderAt('/projects/42/files', { customer: false })

    const banner = await screen.findByTestId('project-archived-banner')
    expect(banner).toHaveTextContent('This project is archived')
    expect(await screen.findByTestId('project-deadline-readonly')).toBeInTheDocument()
    expect(screen.queryByTestId('project-deadline-edit')).not.toBeInTheDocument()

    const upload = await screen.findByRole('button', { name: 'Upload files' })
    expect(upload).toHaveAttribute('aria-disabled', 'true')
    await expectTooltip(upload, 'Project is archived — unarchive it to upload files')

    fireEvent.click(within(banner).getByTestId('unarchive-project'))
    await waitFor(() => expect(posts).toEqual(['/projects/42/unarchive']))
    // The project refetches unarchived: the banner goes and editing comes back.
    await waitFor(() => expect(screen.queryByTestId('project-archived-banner')).not.toBeInTheDocument())
    expect(await screen.findByTestId('project-deadline-edit')).toBeInTheDocument()
  })

  it('anyone else sees the banner with no Unarchive', async () => {
    role = 'linguist'
    renderAt('/projects/42/files', { customer: false })

    const banner = await screen.findByTestId('project-archived-banner')
    expect(banner).toHaveTextContent('This project is archived')
    // The read-only deadline shows once the role has loaded.
    await screen.findByTestId('project-deadline-readonly')
    expect(screen.queryByTestId('unarchive-project')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /unarchive/i })).not.toBeInTheDocument()
  })

  it('a project not archived has no banner, and a manager edits it', async () => {
    current = { ...current, archived_at: null }
    renderAt('/projects/42/files', { customer: false })

    expect(await screen.findByTestId('project-deadline-edit')).toBeInTheDocument()
    expect(screen.queryByTestId('project-archived-banner')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Upload files' })).not.toHaveAttribute('aria-disabled', 'true')
  })
})

// A draft belongs to the New project form. Only the server's current answer
// may send a visitor there: a cached copy can predate the publish.
describe('ProjectDetail for a draft', () => {
  const draft = { ...project, status: 'draft', created_via: 'app' }

  afterEach(() => { onlineManager.setOnline(true) })

  function openWithCachedDraft(projectAnswer: Response) {
    stubApi(path => {
      if (path === '/auth/me') return json({ data: { id: 1, role: 'owner' } })
      if (path === '/projects/42') return projectAnswer.clone()
      if (path === '/projects/42/settings') return json({ data: settings })
      return json({ data: [] })
    })
    const qc = newClient()
    qc.setQueryData(queryKeys.projects.detail(42), draft)
    renderAt('/projects/42', { customer: false, qc })
    return qc
  }

  it('stays on the project when the cached copy is a draft but the project is published', async () => {
    openWithCachedDraft(json({ data: { ...draft, status: 'in_progress' } }))

    expect(await screen.findByTestId('project-status-badge-in_progress')).toBeInTheDocument()
    expect(screen.getByTestId('where')).toHaveTextContent('/projects/42')
  })

  it('stays on the project when the server cannot confirm the cached draft', async () => {
    const qc = openWithCachedDraft(json({ error: { message: 'down' } }, 500))

    await waitFor(() => expect(qc.getQueryState(queryKeys.projects.detail(42))?.status).toBe('error'))
    // Let the page render the failure, which is when it could still redirect.
    await act(async () => {})
    expect(screen.getByTestId('where')).toHaveTextContent('/projects/42')
  })

  it('stays on the project while offline, with only the cached draft to go by', async () => {
    onlineManager.setOnline(false)
    const qc = openWithCachedDraft(json({ data: draft }))

    await waitFor(() => expect(qc.getQueryState(queryKeys.projects.detail(42))?.fetchStatus).toBe('paused'))
    await act(async () => {})
    expect(screen.getByTestId('where')).toHaveTextContent('/projects/42')
  })

  it('goes to the New project form when the project is still a draft', async () => {
    openWithCachedDraft(json({ data: draft }))

    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('/projects/new'))
  })
})
