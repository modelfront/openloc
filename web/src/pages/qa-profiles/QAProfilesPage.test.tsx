import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import QAProfilesPage from './QAProfilesPage'
import QAProfilePage from './QAProfilePage'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const profiles = [
  { id: 1, name: 'Standard', description: '', created_at: '2026-10-01T00:00:00Z' },
  { id: 2, name: 'A rather long profile name for the legal team', description: 'Contracts', created_at: '2026-10-01T00:00:00Z' },
]
// Profile 2 has the terminology check on, as an Error.
const rulesOf: Record<number, unknown[]> = {
  2: [{ id: 7, profile_id: 2, check_type: 'terminology', enabled: true, severity: 'error', config: {} }],
}
const mockUpsertRule = vi.fn()
const mockCreate = vi.fn()
const mockDuplicate = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ApiError: (await importOriginal<typeof import('@/api')>()).ApiError,
  listQAProfiles: () => Promise.resolve(profiles),
  getQAProfile: (id: number) => Promise.resolve({ profile: profiles.find(p => p.id === id) ?? { id, name: 'New one', description: '' }, rules: rulesOf[id] ?? [] }),
  createQAProfile: (...args: unknown[]) => mockCreate(...args),
  duplicateQAProfile: (...args: unknown[]) => mockDuplicate(...args),
  deleteQAProfile: vi.fn(),
  importQAProfile: vi.fn(),
  updateQAProfile: vi.fn(),
  exportQAProfile: vi.fn(),
  replaceQAProfileRules: vi.fn(),
  upsertQARule: (...args: unknown[]) => mockUpsertRule(...args),
  updateQAProfileScope: vi.fn(),
  upsertQARules: vi.fn(),
  saveQARegexRule: vi.fn(),
  deleteQARule: vi.fn(),
  listLanguages: () => Promise.resolve([]),
}))

beforeEach(() => vi.clearAllMocks())

// The list and the profile page under the routes App.tsx gives them.
function renderApp() {
  const user = userEvent.setup()
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={['/quality']}>
        <Routes>
          <Route path="/quality" element={<QAProfilesPage />} />
          <Route path="/quality/:profileId" element={<QAProfilePage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return user
}

describe('QA profiles list', () => {
  it("opens a profile's own page from its row", async () => {
    const user = renderApp()
    await user.click(await screen.findByTestId('qa-profile-row-2'))
    // The page: the breadcrumb back to the list, the name, the checks.
    expect(await screen.findByTestId('qa-rules-panel')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'QA profiles' })).toHaveAttribute('href', '/quality')
    expect(screen.getByText('A rather long profile name for the legal team')).toBeInTheDocument()
    expect(screen.queryByTestId('qa-profile-row-1')).toBeNull()
  })

  it("opens the new profile's page after Create", async () => {
    mockCreate.mockResolvedValue({ id: 9, name: 'New one', description: '', created_at: '2026-10-01T00:00:00Z' })
    const user = renderApp()
    await user.click(await screen.findByRole('button', { name: 'New QA profile' }))
    await user.type(screen.getByPlaceholderText('e.g. Strict QA'), 'New one')
    await user.click(screen.getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(mockCreate).toHaveBeenCalledWith('New one', ''))
    expect(await screen.findByTestId('qa-rules-panel')).toBeInTheDocument()
    expect(screen.getByText('New one')).toBeInTheDocument()
  })

  it("opens the copy's page after Duplicate", async () => {
    mockDuplicate.mockResolvedValue({ id: 9, name: 'New one', description: '', created_at: '2026-10-01T00:00:00Z' })
    const user = renderApp()
    await user.click(await screen.findByTestId('qa-profile-copy-1'))
    await waitFor(() => expect(mockDuplicate).toHaveBeenCalledWith(1))
    expect(await screen.findByTestId('qa-rules-panel')).toBeInTheDocument()
    expect(screen.getByText('New one')).toBeInTheDocument()
  })

  it('keeps Create disabled until the name has more than spaces, and says why', async () => {
    const user = renderApp()
    await user.click(await screen.findByRole('button', { name: 'New QA profile' }))
    // Re-query each time: the button is remounted when its disabled reason comes or goes.
    const create = () => screen.getByRole('button', { name: 'Create' })
    await waitFor(() => expect(create()).toHaveAttribute('aria-disabled', 'true'))
    await user.hover(create())
    expect(await screen.findByText('Fill in the required fields first.')).toBeInTheDocument()

    const name = screen.getByPlaceholderText('e.g. Strict QA')
    await user.type(name, '   ')
    await waitFor(() => expect(create()).toHaveAttribute('aria-disabled', 'true'))
    await user.type(name, 'Medical')
    await waitFor(() => expect(create()).not.toHaveAttribute('aria-disabled'))
  })

  it('Cancel and Escape close the new-profile form without creating, and it reopens empty', async () => {
    const user = renderApp()
    const newProfile = await screen.findByRole('button', { name: 'New QA profile' })

    await user.click(newProfile)
    await user.type(screen.getByPlaceholderText('e.g. Strict QA'), 'Half typed')
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByPlaceholderText('e.g. Strict QA')).toBeNull()

    await user.click(newProfile)
    const name = screen.getByPlaceholderText('e.g. Strict QA')
    expect(name).toHaveValue('')
    await user.type(name, 'Again')
    await user.keyboard('{Escape}')
    expect(screen.queryByPlaceholderText('e.g. Strict QA')).toBeNull()
    expect(mockCreate).not.toHaveBeenCalled()
  })
})

describe('QA profile page', () => {
  it('shows the scope card, and saves Match term domain with the terminology rule', async () => {
    mockUpsertRule.mockResolvedValue({ ...(rulesOf[2][0] as object), config: { match_domain: true } })
    const user = renderApp()
    await user.click(await screen.findByTestId('qa-profile-row-2'))
    expect(await screen.findByTestId('qa-profile-scope-card')).toBeInTheDocument()
    expect(screen.getByTestId('qa-scope-settings')).toBeInTheDocument()
    await user.click(screen.getByTestId('qa-term-domain-option'))
    // The option keeps the rule on, at its severity.
    await waitFor(() => expect(mockUpsertRule).toHaveBeenCalledWith(2, 'terminology', true, 'error', { match_domain: true }))
  })
})
