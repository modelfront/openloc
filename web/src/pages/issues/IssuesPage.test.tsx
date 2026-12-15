// Reported issues: the tracker's own pages in a frame, opened with a pass the
// server asks for. The page passes the theme, follows the frame's messages
// (ready, report, route, expired), and says so when the tracker is off or
// does not answer.
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import userEvent from '@testing-library/user-event'

vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return { ...actual, getAppConfig: vi.fn(), createEmbedPass: vi.fn(), getAppearance: vi.fn() }
})
vi.mock('next-themes', () => ({ useTheme: () => ({ resolvedTheme: 'dark' }) }))
vi.mock('@/components/issues/ReportIssueDialog', () => ({
  ReportIssueDialog: ({ open }: { open: boolean }) => (open ? <p>Report form</p> : null),
}))

import { createEmbedPass, getAppConfig, getAppearance, type AppConfig } from '@/api'
import IssuesPage from './IssuesPage'

const TRACKER = 'https://tracker.example.com'
const CONFIG = { issues: true, tracker_url: TRACKER } as AppConfig

function Where() {
  const navigate = useNavigate()
  return <><span data-testid="path">{useLocation().pathname}</span><button onClick={() => navigate(-1)}>Back</button></>
}

function renderAt(path: string) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/issues" element={<IssuesPage />} />
          <Route path="/issues/:issueId" element={<IssuesPage />} />
        </Routes>
        <Where />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

/** Posts a message as the tracker's page in the frame. */
function fromFrame(data: unknown, origin = TRACKER) {
  const frame = screen.getByTestId('issues-frame') as HTMLIFrameElement
  act(() => {
    window.dispatchEvent(new MessageEvent('message', { data, origin, source: frame.contentWindow }))
  })
}

let passes = 0
beforeEach(() => {
  passes = 0
  vi.mocked(getAppConfig).mockResolvedValue(CONFIG)
  vi.mocked(getAppearance).mockResolvedValue({ light_palette: 'light', dark_palette: 'midnight', event_palette: '', event_auto: false, event_auto_off: '', custom_palettes: [] })
  vi.mocked(createEmbedPass).mockReset().mockImplementation(async req => {
    passes++
    return { url: `${TRACKER}/embed/?i=x&theme=${req.theme}#/issues${req.issue_id ? `/${req.issue_id}` : ''}?pass=p${passes}`, expires_at: '' }
  })
})

describe('IssuesPage', () => {
  it('opens the issue in the address with a pass, in the app’s theme, and shows it once ready', async () => {
    renderAt('/issues/12')
    const frame = await screen.findByTestId('issues-frame')
    expect(createEmbedPass).toHaveBeenCalledWith(expect.objectContaining({ issue_id: 12, theme: 'dark' }))
    expect(frame.getAttribute('src')).toBe(`${TRACKER}/embed/?i=x&theme=dark#/issues/12?pass=p1`)
    expect(frame.getAttribute('sandbox')).not.toContain('allow-top-navigation')
    // No CSS in the test DOM: the hidden state is its class.
    expect(frame).toHaveClass('hidden')
    fromFrame({ type: 'tracker:ready' })
    expect(frame).not.toHaveClass('hidden')
  })

  it('follows the frame’s route in the address without a new pass, and Back opens the list anew', async () => {
    renderAt('/issues')
    await screen.findByTestId('issues-frame')
    fromFrame({ type: 'tracker:ready' })
    fromFrame({ type: 'tracker:route', path: '/issues/7' })
    expect(screen.getByTestId('path')).toHaveTextContent('/issues/7')
    expect(passes).toBe(1)
    // Back to the list: the frame shows issue 7, so it opens the list anew.
    await userEvent.click(screen.getByText('Back'))
    await waitFor(() => expect(passes).toBe(2))
    expect(createEmbedPass).toHaveBeenLastCalledWith(expect.objectContaining({ issue_id: undefined }))
  })

  it('ignores messages from another origin, and routes outside the issue pages', async () => {
    renderAt('/issues')
    await screen.findByTestId('issues-frame')
    fromFrame({ type: 'tracker:route', path: '/issues/7' }, 'https://evil.example.com')
    fromFrame({ type: 'tracker:route', path: '/settings' })
    fromFrame({ type: 'tracker:report' }, 'https://evil.example.com')
    expect(screen.getByTestId('path')).toHaveTextContent(/^\/issues$/)
    expect(screen.queryByText('Report form')).not.toBeInTheDocument()
  })

  it('opens the app’s own report form when the frame asks', async () => {
    renderAt('/issues')
    await screen.findByTestId('issues-frame')
    fromFrame({ type: 'tracker:report' })
    expect(screen.getByText('Report form')).toBeInTheDocument()
  })

  it('asks for a new pass when the frame’s session expired', async () => {
    renderAt('/issues')
    await screen.findByTestId('issues-frame')
    fromFrame({ type: 'tracker:expired' })
    await waitFor(() => expect(passes).toBe(2))
    expect(screen.getByTestId('issues-frame').getAttribute('src')).toContain('pass=p2')
  })

  it('frames nothing but the tracker’s own origin', async () => {
    vi.mocked(createEmbedPass).mockResolvedValue({ url: 'https://evil.example.com/embed/#/issues?pass=x', expires_at: '' })
    renderAt('/issues')
    expect(await screen.findByText(/not the issue tracker’s own/)).toBeInTheDocument()
    expect(screen.queryByTestId('issues-frame')).not.toBeInTheDocument()
  })

  it('opens a new pass on the issue the frame shows, not the first one', async () => {
    renderAt('/issues')
    await screen.findByTestId('issues-frame')
    fromFrame({ type: 'tracker:ready' })
    fromFrame({ type: 'tracker:route', path: '/issues/7' })
    fromFrame({ type: 'tracker:expired' })
    await waitFor(() => expect(passes).toBe(2))
    expect(createEmbedPass).toHaveBeenLastCalledWith(expect.objectContaining({ issue_id: 7 }))
  })

  it('says so when the server cannot open the pages, with a retry', async () => {
    vi.mocked(createEmbedPass).mockRejectedValue(new Error('The issue tracker is not reachable right now. Try again later.'))
    renderAt('/issues')
    expect(await screen.findByText(/not reachable right now/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
    expect(screen.queryByTestId('issues-frame')).not.toBeInTheDocument()
  })

  it('says the pages are unavailable when the server has no tracker access, and asks for no pass', async () => {
    vi.mocked(getAppConfig).mockResolvedValue({ ...CONFIG, issues: false })
    renderAt('/issues')
    expect(await screen.findByText(/not available on this server/)).toBeInTheDocument()
    expect(createEmbedPass).not.toHaveBeenCalled()
  })
})
