import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, screen, fireEvent, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import TMList from './TMList'
import { listTMCollections, listTMProfiles, listLanguages, getMe } from '../api'
import { renderAtRoute } from '../test/router'
import { createNameRegexWorker } from '../lib/name-regex-worker'
import { InlineNameRegexWorker, StuckNameRegexWorker } from '../test/inline-name-regex-worker'
import { NAME_REGEX_TIME_LIMIT_MS } from '../hooks/use-name-match'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../api')>()),
  listTMCollections: vi.fn(),
  listTMProfiles: vi.fn(),
  listLanguages: vi.fn(),
  getMe: vi.fn(),
}))

type TMs = Awaited<ReturnType<typeof listTMCollections>>
const tm = (id: number, name: string, createdBy: number, createdByName: string) =>
  ({ id, name, created_by: createdBy, created_by_name: createdByName, created_at: '2026-01-01T00:00:00Z' }) as unknown as TMs[number]

const TMS = [
  tm(1, 'Médical EN-DE', 7, 'Ana'),
  tm(2, 'Legal EN-DE', 7, 'Ana'),
  tm(3, 'Legal EN-FR', 8, 'Ben'),
]

const renderPage = (url: string) => renderAtRoute(<TMList />, { url, path: '/memories' })

const shownIds = () => screen.queryAllByTestId(/^tm-row-/).map(el => el.getAttribute('data-testid'))

afterEach(() => { vi.useRealTimers() })

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(listTMCollections).mockResolvedValue(TMS)
  vi.mocked(listLanguages).mockResolvedValue([
    { code: 'de', name: 'German' }, { code: 'en', name: 'English' }, { code: 'fr', name: 'French' },
    // The org knows Italian, but no TM holds it.
    { code: 'it', name: 'Italian' },
  ] as Awaited<ReturnType<typeof listLanguages>>)
  vi.mocked(getMe).mockResolvedValue({ id: 7, role: 'owner' } as Awaited<ReturnType<typeof getMe>>)
})

describe('TMList name search', () => {
  it('typing narrows the cards by name, ignoring case and accents, and writes ?q=', async () => {
    renderPage('/memories')
    await screen.findByText('Legal EN-FR')

    fireEvent.change(screen.getByTestId('tm-list-search'), { target: { value: 'MEDICAL' } })

    expect(shownIds()).toEqual(['tm-row-1'])
    expect(screen.getByTestId('tm-filter-clear')).toHaveTextContent('Clear filters (1)')
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('?q=MEDICAL'))
  })

  it('typing in the middle of the search keeps the cursor where it is', async () => {
    const user = userEvent.setup()
    renderPage('/memories?q=lgal')
    const input = await screen.findByTestId('tm-list-search') as HTMLInputElement

    await user.type(input, 'e', { initialSelectionStart: 1, initialSelectionEnd: 1 })

    expect(input).toHaveValue('legal')
    expect(input.selectionStart).toBe(2)
  })

  it('typing fast keeps every key', async () => {
    const user = userEvent.setup()
    renderPage('/memories')
    const input = await screen.findByTestId('tm-list-search')

    await user.type(input, 'legal en-fr')

    expect(input).toHaveValue('legal en-fr')
    expect(shownIds()).toEqual(['tm-row-3'])
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('?q=legal+en-fr'))
  })

  it('?q= and created_by in the starting URL both apply', async () => {
    renderPage('/memories?q=legal&created_by=7')
    await screen.findByText('Legal EN-DE')

    expect(screen.getByTestId('tm-list-search')).toHaveValue('legal')
    expect(shownIds()).toEqual(['tm-row-2'])
  })

  it('a search with no match says so, and Clear filters brings every TM back', async () => {
    renderPage('/memories?q=nothing&created_by=8')
    expect(await screen.findByText('No translation memories match the current filter.')).toBeInTheDocument()
    expect(screen.getByTestId('tm-filter-clear')).toHaveTextContent('Clear filters (2)')

    fireEvent.click(screen.getByTestId('tm-filter-clear'))

    await waitFor(() => expect(shownIds()).toHaveLength(3))
    expect(screen.getByTestId('where')).toBeEmptyDOMElement()
    expect(screen.getByTestId('tm-list-search')).toHaveValue('')
  })

  it('Clear filters empties a search that has not reached the URL yet', async () => {
    renderPage('/memories')
    await screen.findByText('Legal EN-FR')
    vi.useFakeTimers()

    fireEvent.change(screen.getByTestId('tm-list-search'), { target: { value: 'legal' } })
    fireEvent.click(screen.getByTestId('tm-filter-clear'))
    act(() => { vi.advanceTimersByTime(300) })

    expect(screen.getByTestId('tm-list-search')).toHaveValue('')
    expect(shownIds()).toHaveLength(3)
    expect(screen.getByTestId('where')).toBeEmptyDOMElement()
  })

  it('the TM profiles tab reads and writes the same ?q=', async () => {
    vi.mocked(listTMProfiles).mockResolvedValue([
      { id: 1, name: 'Legal default', description: '', tm_count: 1, fuzzy_threshold: 0.75, usage_count: 0 },
    ] as Awaited<ReturnType<typeof listTMProfiles>>)
    renderAtRoute(<TMList />, { url: '/memories/profiles?q=nothing', path: '/memories/profiles' })

    expect(await screen.findByText('No TM profiles match the current filter.')).toBeInTheDocument()
    fireEvent.change(screen.getByTestId('tm-profile-list-search'), { target: { value: 'legal' } })

    expect(await screen.findByTestId('tm-profile-row-1')).toBeInTheDocument()
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent('?q=legal'))
  })

  it('the TM profiles tab reads and writes the same ?regex=', async () => {
    vi.mocked(listTMProfiles).mockResolvedValue([
      { id: 1, name: 'Legal default', description: '', tm_count: 1, fuzzy_threshold: 0.75, usage_count: 0 },
      { id: 2, name: 'Old legal', description: '', tm_count: 1, fuzzy_threshold: 0.75, usage_count: 0 },
    ] as Awaited<ReturnType<typeof listTMProfiles>>)
    renderAtRoute(<TMList />, { url: '/memories/profiles?q=%5Elegal&regex=1', path: '/memories/profiles' })

    expect(await screen.findByTestId('tm-profile-row-1')).toBeInTheDocument()
    expect(screen.queryByTestId('tm-profile-row-2')).not.toBeInTheDocument()
    expect(screen.getByTestId('tm-profile-filter-regex')).toHaveAttribute('aria-pressed', 'true')

    fireEvent.click(screen.getByTestId('tm-profile-filter-regex'))

    // As plain text, "^legal" is in no name.
    expect(await screen.findByText('No TM profiles match the current filter.')).toBeInTheDocument()
    expect(screen.getByTestId('where')).not.toHaveTextContent('regex=1')
  })

  it('an account with no TMs shows only the empty state, without a search box', async () => {
    vi.mocked(listTMCollections).mockResolvedValue([])
    renderPage('/memories')

    expect(await screen.findByText(/No translation memories yet/)).toBeInTheDocument()
    expect(screen.queryByTestId('tm-list-search')).not.toBeInTheDocument()
  })
})

describe('TMList customer and language filters', () => {
  const withMeta = (base: TMs[number], customer: [number, string] | null, source: string, targets: string[]) =>
    ({ ...base, customer_id: customer?.[0] ?? null, customer_name: customer?.[1] ?? null, source_language: source, target_languages: targets }) as TMs[number]

  beforeEach(() => {
    vi.mocked(listTMCollections).mockResolvedValue([
      withMeta(TMS[0], [3, 'Acme'], 'en', ['de']),
      withMeta(TMS[1], [4, 'Globex'], 'en', ['de', 'fr']),
      withMeta(TMS[2], null, 'fr', ['en']),
    ])
  })

  it('the filters in the starting URL apply and show as chips', async () => {
    renderPage('/memories?customer_id=4&source=en&target=fr')
    await screen.findByTestId('tm-filter-customer')

    expect(shownIds()).toEqual(['tm-row-2'])
    expect(screen.getByTestId('tm-filter-customer')).toHaveTextContent('Customer:Globex')
    expect(screen.getByTestId('tm-filter-source')).toHaveTextContent('Source:EN')
    expect(screen.getByTestId('tm-filter-target')).toHaveTextContent('Target:FR')
    expect(screen.getByTestId('tm-filter-clear')).toHaveTextContent('Clear filters (3)')
  })

  it('a filter picked from the filter icon narrows the list and writes the URL; its × removes it', async () => {
    renderPage('/memories')
    await screen.findByText('Legal EN-FR')

    fireEvent.click(screen.getByTestId('tm-filter-menu'))
    fireEvent.click(screen.getByTestId('tm-filter-menu-option-customer'))
    fireEvent.click(await screen.findByRole('button', { name: 'Acme' }))

    expect(shownIds()).toEqual(['tm-row-1'])
    expect(screen.getByTestId('where')).toHaveTextContent('?customer_id=3')

    fireEvent.click(screen.getByTestId('tm-filter-customer-remove'))
    expect(shownIds()).toHaveLength(3)
    expect(screen.getByTestId('where')).toBeEmptyDOMElement()
  })

  it('a language filter offers only the languages the TMs hold, by name', async () => {
    renderPage('/memories')
    await screen.findByText('Legal EN-FR')

    fireEvent.click(screen.getByTestId('tm-filter-menu'))
    fireEvent.click(screen.getByTestId('tm-filter-menu-option-target'))
    await screen.findByRole('button', { name: /German/ })
    expect(screen.getByRole('button', { name: /English/ })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /French/ })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Italian/ })).not.toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: /German/ }))
    expect(shownIds()).toEqual(['tm-row-1', 'tm-row-2'])
  })

  it('a filter with nothing to tell apart is not offered', async () => {
    // One source language, no customer: only Target is left to pick.
    vi.mocked(listTMCollections).mockResolvedValue([
      withMeta(TMS[0], null, 'en', ['de']),
      withMeta(TMS[1], null, 'en', ['fr']),
    ])
    renderPage('/memories')
    await screen.findByText('Legal EN-DE')

    fireEvent.click(screen.getByTestId('tm-filter-menu'))
    expect(screen.getByTestId('tm-filter-menu-option-target')).toBeInTheDocument()
    expect(screen.queryByTestId('tm-filter-menu-option-source')).not.toBeInTheDocument()
    expect(screen.queryByTestId('tm-filter-menu-option-customer')).not.toBeInTheDocument()
  })

  it('Clear filters removes the customer, language and Regex params too', async () => {
    renderPage('/memories?q=%5Elegal&regex=1&customer_id=4&target=de')
    await screen.findByTestId('tm-filter-customer')
    await waitFor(() => expect(shownIds()).toEqual(['tm-row-2']))

    fireEvent.click(screen.getByTestId('tm-filter-clear'))

    await waitFor(() => expect(shownIds()).toHaveLength(3))
    expect(screen.getByTestId('where')).toBeEmptyDOMElement()
    expect(screen.getByTestId('tm-filter-regex')).toHaveAttribute('aria-pressed', 'false')
  })
})

describe('TMList regex search', () => {
  afterEach(() => { vi.mocked(createNameRegexWorker).mockImplementation(() => new InlineNameRegexWorker()) })

  it('with Regex ticked, the search is a pattern, and the option is kept in the URL', async () => {
    renderPage('/memories?q=EN-(DE|FR)%24')
    await screen.findByText('No translation memories match the current filter.')

    fireEvent.click(screen.getByTestId('tm-filter-regex'))

    await waitFor(() => expect(shownIds()).toEqual(['tm-row-1', 'tm-row-2', 'tm-row-3']))
    expect(screen.getByTestId('where')).toHaveTextContent('regex=1')
  })

  it('a pattern that does not compile says so and shows no TM', async () => {
    renderPage('/memories?q=(legal&regex=1')
    expect(await screen.findByTestId('tm-filter-regex-error')).toHaveTextContent('Invalid regular expression')
    expect(shownIds()).toEqual([])
  })

  it('a pattern that runs past the time limit says so and shows no TM', async () => {
    vi.mocked(createNameRegexWorker).mockImplementation(() => new StuckNameRegexWorker())
    renderPage('/memories?q=(.%7C.)*%23%24&regex=1')

    const error = await screen.findByTestId('tm-filter-regex-error', {}, { timeout: NAME_REGEX_TIME_LIMIT_MS + 1000 })
    expect(error).toHaveTextContent('Pattern too slow')
    expect(shownIds()).toEqual([])
  })
})
