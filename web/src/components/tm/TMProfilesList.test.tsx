import { useState } from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { TMProfilesList } from './TMProfilesList'
import { clickTarget } from '@/lib/action-trail'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const listTMProfiles = vi.fn()
vi.mock('../../api', () => ({
  listTMProfiles: (...a: unknown[]) => listTMProfiles(...a),
  createTMProfile: vi.fn(),
  deleteTMProfile: vi.fn(),
}))

// The page owns the search text and the Regex option; this stands in for it.
function Page({ initialSearch }: { initialSearch: string }) {
  const [search, setSearch] = useState(initialSearch)
  const [regex, setRegex] = useState(false)
  return <TMProfilesList search={search} onSearchChange={setSearch} regex={regex} onRegexChange={setRegex} canDelete createOpen={false} onCreateClose={vi.fn()} />
}

function renderList(initialSearch = '') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <Page initialSearch={initialSearch} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const profile = (id: number, name: string) =>
  ({ id, name, description: '', tm_count: 1, fuzzy_threshold: 0.75, usage_count: 0 })

const shownIds = () => screen.queryAllByTestId(/^tm-profile-row-/).map(el => el.getAttribute('data-testid'))

beforeEach(() => {
  vi.clearAllMocks()
})

describe('TMProfilesList', () => {
  it('a failed load shows the error with a Retry, not "No TM profiles yet"', async () => {
    const user = userEvent.setup()
    listTMProfiles.mockRejectedValueOnce(new Error('server unavailable'))
    renderList()

    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't load the TM profiles: server unavailable")
    expect(screen.queryByText(/No TM profiles yet/)).not.toBeInTheDocument()

    listTMProfiles.mockResolvedValueOnce([
      { id: 4, name: 'Legal', description: '', tm_count: 2, fuzzy_threshold: 0.75, usage_count: 0 },
    ])
    await user.click(screen.getByRole('button', { name: 'Retry' }))

    expect(await screen.findByTestId('tm-profile-row-4')).toHaveTextContent('Legal')
    expect(clickTarget(screen.getByText('Legal'))).toBe('a TM profile')
    // A button inside the row keeps its own name.
    expect(clickTarget(within(screen.getByTestId('tm-profile-row-4')).getByRole('button'))).toBe('Delete')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

describe('TMProfilesList name search', () => {
  beforeEach(() => {
    listTMProfiles.mockResolvedValue([profile(1, 'Legal default'), profile(2, 'Marketing')])
  })

  it('typing narrows the profiles by name', async () => {
    renderList()
    await screen.findByText('Marketing')

    fireEvent.change(screen.getByTestId('tm-profile-list-search'), { target: { value: 'legal' } })

    expect(shownIds()).toEqual(['tm-profile-row-1'])
  })

  it('with Regex ticked, the search is a pattern', async () => {
    const user = userEvent.setup()
    renderList()
    await screen.findByText('Marketing')

    fireEvent.change(screen.getByTestId('tm-profile-list-search'), { target: { value: '^(legal|marketing)$' } })
    expect(shownIds()).toEqual([])

    await user.click(screen.getByTestId('tm-profile-filter-regex'))
    await waitFor(() => expect(shownIds()).toEqual(['tm-profile-row-2']))
    expect(screen.queryByTestId('tm-profile-filter-regex-error')).not.toBeInTheDocument()

    fireEvent.change(screen.getByTestId('tm-profile-list-search'), { target: { value: '(legal' } })
    expect(screen.getByTestId('tm-profile-filter-regex-error')).toHaveTextContent('Invalid regular expression')
    expect(shownIds()).toEqual([])
  })

  it('a search with no match says so instead of "no profiles yet"', async () => {
    renderList('nothing')

    expect(await screen.findByText('No TM profiles match the current filter.')).toBeInTheDocument()
    expect(screen.queryByText(/No TM profiles yet/)).not.toBeInTheDocument()
  })
})
