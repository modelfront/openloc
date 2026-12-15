import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import FilterProfilesPage from './FilterProfilesPage'
import { getMe, listFilterProfiles, type FilterProfile } from '../../api'
import { useNameMatch } from '../../hooks/use-name-match'
import { renderAtRoute } from '../../test/router'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  listFilterProfiles: vi.fn(),
  getMe: vi.fn(),
}))
vi.mock('../../hooks/use-name-match', async importOriginal => {
  const actual = await importOriginal<typeof import('../../hooks/use-name-match')>()
  return { ...actual, useNameMatch: vi.fn(actual.useNameMatch) }
})

const profile = (id: number, name: string, format: string, builtin = false): FilterProfile => ({
  id, name, format, builtin, builtin_key: builtin ? `builtin:${format}-default@1` : undefined,
  org_default: false, description: '', options: {},
} as FilterProfile)

const PROFILES = [
  profile(1, 'Default', 'xlsx', true),
  profile(2, 'Catalog', 'xlsx'),
  profile(3, 'Default', 'po', true),
]

const renderPage = () => renderAtRoute(<FilterProfilesPage />, { url: '/file-configurations/filter-profiles', path: '/file-configurations/filter-profiles' })
const search = (q: string) => fireEvent.change(screen.getByTestId('filter-profile-list-search'), { target: { value: q } })
const shownRows = () => screen.queryAllByTestId(/^filter-profile-row-/).map(el => el.getAttribute('data-testid'))

const realNameMatch = (await vi.importActual<typeof import('../../hooks/use-name-match')>('../../hooks/use-name-match')).useNameMatch

beforeEach(() => {
  vi.mocked(useNameMatch).mockImplementation(realNameMatch)
  vi.mocked(listFilterProfiles).mockResolvedValue(PROFILES)
  vi.mocked(getMe).mockResolvedValue({ id: 7, role: 'owner' } as Awaited<ReturnType<typeof getMe>>)
})

describe('FilterProfilesPage', () => {
  it('lists the formats closed, and a search by name opens those with a match', async () => {
    renderPage()
    await screen.findByTestId('data-table-group-xlsx')
    expect(shownRows()).toEqual([])

    search('catalog')
    expect(shownRows()).toEqual(['filter-profile-row-2'])
    expect(screen.queryByTestId('data-table-group-po')).not.toBeInTheDocument()

    search('no such name')
    expect(screen.getByText('No file configurations match the search.')).toBeInTheDocument()
  })

  it('does not say "no match" while a regex search has no answer yet', async () => {
    renderPage()
    await screen.findByTestId('data-table-group-xlsx')
    // The hook as it is while the worker has not answered: it runs, with no match function yet.
    vi.mocked(useNameMatch).mockImplementation((...args) => ({ ...realNameMatch(...args), match: undefined }))
    search('cat.*')
    expect(screen.queryByText('No file configurations match the search.')).not.toBeInTheDocument()
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
  })
})
