// The Resources panel tells "the project has no TM" apart from "no match for
// this segment", from the job's `resources` flags.
//
// Anti-tautology: each case runs the same empty segment twice, once with the
// resource set up and once without, and asserts the two lines differ. Stored MT
// stays on offer without an engine.
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import EditorSidebar from './EditorSidebar'
import type { JobResources, TermLookupResult } from '../api'

const mockGetTMMatches = vi.fn()
const mockGetMTPreview = vi.fn()
const mockGetJob = vi.fn()
vi.mock('../api', () => ({
  getTMMatches: (...args: unknown[]) => mockGetTMMatches(...args),
  getMTPreview: (...args: unknown[]) => mockGetMTPreview(...args),
  getJob: (...args: unknown[]) => mockGetJob(...args),
  listSegmentHistory: vi.fn().mockResolvedValue([]),
  ignoreQAFinding: vi.fn(),
  unignoreQAFinding: vi.fn(),
}))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('./CommentPanel', () => ({ default: () => <div data-testid="comment-panel-stub" /> }))

const NONE: JobResources = { tm: false, term_base: false, mt: false, qa_profile: false }
const ALL: JobResources = { tm: true, term_base: true, mt: true, qa_profile: true }

function renderSidebar(resources: JobResources | undefined, canEditSettings = false) {
  mockGetJob.mockResolvedValue({ id: 1, project_id: 7, pipeline_status: 'completed', resources })
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <MemoryRouter>
      <QueryClientProvider client={qc}>
        <EditorSidebar
          jobId={1}
          sourceText="Hello world"
          editText=""
          terms={[] as TermLookupResult[]}
          onInsertMatch={vi.fn()}
          onTermClick={vi.fn()}
          onClose={vi.fn()}
          translationId={42}
          canEditSettings={canEditSettings}
        />
      </QueryClientProvider>
    </MemoryRouter>,
  )
}

const section = (id: string) => screen.getByTestId(id)

beforeEach(() => {
  vi.clearAllMocks()
  mockGetTMMatches.mockResolvedValue([])
  mockGetMTPreview.mockResolvedValue({ text: '', engine: '' })
})

describe('EditorSidebar empty lines and the project setup', () => {
  it('names each missing resource', async () => {
    renderSidebar(NONE)
    await waitFor(() => expect(section('tm-matches-section')).toHaveTextContent('The project has no TM.'))
    expect(section('terminology-section')).toHaveTextContent('The project has no term base.')
    expect(section('mt-suggestion-section')).toHaveTextContent('The project has no MT engine.')
    expect(section('qa-findings-section')).toHaveTextContent('The project has no QA profile.')
  })

  it('keeps the plain empty lines when everything is set up', async () => {
    renderSidebar(ALL)
    await waitFor(() => expect(mockGetMTPreview).toHaveBeenCalled())
    await waitFor(() => expect(section('mt-suggestion-section')).toHaveTextContent('No MT available'))
    expect(section('tm-matches-section')).toHaveTextContent('No matches')
    expect(section('terminology-section')).toHaveTextContent('No terms')
    expect(section('qa-findings-section')).toHaveTextContent('No issues')
    expect(screen.queryByText(/The project has no/)).not.toBeInTheDocument()
  })

  // MT the pipeline stored for the segment needs no engine: it stays on offer
  // after the project's MT router is removed.
  it('still shows stored MT when no engine is set up', async () => {
    mockGetMTPreview.mockResolvedValue({ text: 'Hallo Welt', engine: 'DeepL', stored: true })
    renderSidebar({ ...ALL, mt: false })
    await waitFor(() => expect(screen.getByTestId('mt-suggestion')).toHaveTextContent('Hallo Welt'))
  })

  it('names the missing MT engine when the preview finds none', async () => {
    mockGetMTPreview.mockRejectedValue(new Error('no MT engine'))
    renderSidebar({ ...ALL, mt: false })
    await waitFor(() => expect(section('mt-suggestion-section')).toHaveTextContent('The project has no MT engine.'))
  })

  it('links a manager to the project settings', async () => {
    renderSidebar({ ...ALL, tm: false }, true)
    const link = await within(section('tm-matches-section')).findByTestId('setup-tm')
    expect(link).toHaveAttribute('href', '/projects/7/settings')
    expect(within(section('terminology-section')).queryByTestId('setup-term_base')).not.toBeInTheDocument()
  })

  it('shows a linguist the message without a link', async () => {
    renderSidebar(NONE, false)
    await waitFor(() => expect(section('tm-matches-section')).toHaveTextContent('The project has no TM.'))
    expect(screen.queryByText('Set up')).not.toBeInTheDocument()
  })

  it('keeps the plain lines while the job read has no resources', async () => {
    renderSidebar(undefined)
    await waitFor(() => expect(mockGetJob).toHaveBeenCalled())
    expect(section('tm-matches-section')).toHaveTextContent('No matches')
    expect(screen.queryByText(/The project has no/)).not.toBeInTheDocument()
  })
})

describe('EditorSidebar when the TM search fails', () => {
  it('shows the server message with a Retry instead of an empty line', async () => {
    mockGetTMMatches.mockRejectedValueOnce(new Error('Translation memory search is unavailable. Try again later.'))
    renderSidebar(ALL)
    const tm = section('tm-matches-section')
    await waitFor(() => expect(tm).toHaveTextContent("Couldn't load the TM matches: Translation memory search is unavailable. Try again later."))
    expect(tm).not.toHaveTextContent('No matches')

    fireEvent.click(within(tm).getByRole('button', { name: 'Retry' }))
    await waitFor(() => expect(tm).toHaveTextContent('No matches'))
    expect(tm).not.toHaveTextContent("Couldn't load")
    expect(mockGetTMMatches).toHaveBeenCalledTimes(2)
  })
})
