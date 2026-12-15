// The support team's Reported issues, /platform/issues: on a server that
// offers the team's view a platform admin gets it framed there; on any other
// server they go to the same place on the issue tracker; anyone else goes to
// the projects.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'

vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return { ...actual, getAppConfig: vi.fn(), createEmbedPass: vi.fn(), createTeamEmbedPass: vi.fn(), getAppearance: vi.fn() }
})
vi.mock('next-themes', () => ({ useTheme: () => ({ resolvedTheme: 'dark' }) }))
vi.mock('@/components/issues/ReportIssueDialog', () => ({ ReportIssueDialog: () => null }))

import { ApiError, createEmbedPass, createTeamEmbedPass, getAppConfig, getAppearance, type AppConfig } from '@/api'
import { PlatformIssuesPage } from './PlatformIssuesPage'

const TRACKER = 'https://tracker.example.com'
const replace = vi.fn()

function Where() {
  return <span data-testid="path">{useLocation().pathname}</span>
}

function renderAt(path: string, isPlatformAdmin: boolean) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/platform/issues" element={<PlatformIssuesPage isPlatformAdmin={isPlatformAdmin} />} />
          <Route path="/platform/issues/:issueId" element={<PlatformIssuesPage isPlatformAdmin={isPlatformAdmin} />} />
          <Route path="/projects" element={<p>Projects</p>} />
          <Route path="/issues" element={<p>Reported issues</p>} />
        </Routes>
        <Where />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

/** Posts a message as the tracker's page in the frame. */
function fromFrame(data: unknown) {
  const frame = screen.getByTestId('issues-frame') as HTMLIFrameElement
  act(() => {
    window.dispatchEvent(new MessageEvent('message', { data, origin: TRACKER, source: frame.contentWindow }))
  })
}

let passes = 0
beforeEach(() => {
  passes = 0
  replace.mockReset()
  vi.stubGlobal('location', { ...window.location, replace })
  vi.mocked(getAppConfig).mockResolvedValue({ issues: true, tracker_url: TRACKER } as AppConfig)
  vi.mocked(getAppearance).mockResolvedValue({ light_palette: 'light', dark_palette: 'midnight', event_palette: '', event_auto: false, event_auto_off: '', custom_palettes: [] })
  vi.mocked(createEmbedPass).mockReset()
  vi.mocked(createTeamEmbedPass).mockReset().mockImplementation(async req => {
    passes++
    return { url: `${TRACKER}/embed/?i=x&view=team#/issues${req.issue_id ? `/${req.issue_id}` : ''}?pass=p${passes}`, expires_at: '' }
  })
})
afterEach(() => vi.unstubAllGlobals())

describe('PlatformIssuesPage on a server without the team’s view', () => {
  it.each([
    ['/platform/issues', 'https://tracker.example.com/issues'],
    ['/platform/issues/316', 'https://tracker.example.com/issues/316'],
  ])('sends a platform admin from %s to %s', async (from, to) => {
    renderAt(from, true)
    await waitFor(() => expect(replace).toHaveBeenCalledWith(to))
    expect(createTeamEmbedPass).not.toHaveBeenCalled()
  })

  it('sends anyone else to the projects', async () => {
    renderAt('/platform/issues/316', false)
    expect(await screen.findByText('Projects')).toBeInTheDocument()
    expect(replace).not.toHaveBeenCalled()
  })

  it('sends an admin to their own Reported issues on a server without a tracker', async () => {
    vi.mocked(getAppConfig).mockResolvedValue({ tracker_url: '' } as AppConfig)
    renderAt('/platform/issues', true)
    expect(await screen.findByText('Reported issues')).toBeInTheDocument()
    expect(replace).not.toHaveBeenCalled()
  })
})

describe('PlatformIssuesPage on a server that offers the team’s view', () => {
  beforeEach(() => {
    vi.mocked(getAppConfig).mockResolvedValue({ issues: true, issues_team: true, tracker_url: TRACKER } as AppConfig)
  })

  it('frames the team’s view of the issue in the address, with a team pass', async () => {
    renderAt('/platform/issues/316', true)
    const frame = await screen.findByTestId('issues-frame')
    expect(createTeamEmbedPass).toHaveBeenCalledWith(expect.objectContaining({ issue_id: 316, theme: 'dark' }))
    expect(frame.getAttribute('src')).toBe(`${TRACKER}/embed/?i=x&view=team#/issues/316?pass=p1`)
    expect(createEmbedPass).not.toHaveBeenCalled()
    expect(replace).not.toHaveBeenCalled()
  })

  it('keeps the address under /platform as the frame moves, without a new pass', async () => {
    renderAt('/platform/issues', true)
    await screen.findByTestId('issues-frame')
    expect(createTeamEmbedPass).toHaveBeenCalledWith(expect.objectContaining({ issue_id: undefined }))
    fromFrame({ type: 'tracker:ready' })
    fromFrame({ type: 'tracker:route', path: '/issues/7' })
    expect(screen.getByTestId('path')).toHaveTextContent(/^\/platform\/issues\/7$/)
    expect(passes).toBe(1)
    // The session ended: the new pass opens the issue the frame shows.
    fromFrame({ type: 'tracker:expired' })
    await waitFor(() => expect(passes).toBe(2))
    expect(createTeamEmbedPass).toHaveBeenLastCalledWith(expect.objectContaining({ issue_id: 7 }))
  })

  it('sends anyone else to the projects and asks for no pass', async () => {
    renderAt('/platform/issues/316', false)
    expect(await screen.findByText('Projects')).toBeInTheDocument()
    expect(createTeamEmbedPass).not.toHaveBeenCalled()
  })

  it('says how to get the view when the tracker refuses it, and frames nothing', async () => {
    vi.mocked(createTeamEmbedPass).mockRejectedValue(new ApiError(403, 'The team’s view is not available to this user on this server.',
      { error: { code: 'team_refused', message: 'x' } }))
    renderAt('/platform/issues', true)
    const notice = await screen.findByTestId('issues-team-refused')
    expect(notice).toHaveTextContent('The support team’s view is not open to your account.')
    expect(screen.getByRole('link', { name: /Sign in to the issue tracker/ })).toHaveAttribute('href', TRACKER)
    expect(screen.getByRole('link', { name: 'Reported issues' })).toHaveAttribute('href', '/issues')
    expect(screen.queryByTestId('issues-frame')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument()
  })

  it('says so, with a retry, when the pass fails for another reason', async () => {
    vi.mocked(createTeamEmbedPass).mockRejectedValue(new ApiError(503, 'The issue tracker is not reachable right now. Try again later.',
      { error: { code: 'tracker_unreachable', message: 'x' } }))
    renderAt('/platform/issues', true)
    expect(await screen.findByText(/not reachable right now/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
    expect(screen.queryByTestId('issues-team-refused')).not.toBeInTheDocument()
  })

  it('goes to the tracker itself when the server has no tracker access now', async () => {
    vi.mocked(getAppConfig).mockResolvedValue({ issues: false, issues_team: true, tracker_url: TRACKER } as AppConfig)
    renderAt('/platform/issues', true)
    await waitFor(() => expect(replace).toHaveBeenCalledWith(`${TRACKER}/issues`))
    expect(createTeamEmbedPass).not.toHaveBeenCalled()
  })
})
