import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AllowedIntegrationsCard } from './AllowedIntegrationsCard'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))

const getExtensionPolicy = vi.fn()
const setExtensionPolicy = vi.fn()
vi.mock('@/api', () => ({
  getExtensionPolicy: () => getExtensionPolicy(),
  setExtensionPolicy: (tiers: string[]) => setExtensionPolicy(tiers),
}))

const TIERS = ['verified', 'sideloaded']

function renderSection(canWrite: boolean) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const invalidate = vi.spyOn(qc, 'invalidateQueries')
  render(<QueryClientProvider client={qc}><AllowedIntegrationsCard canWrite={canWrite} /></QueryClientProvider>)
  return { invalidate, user: userEvent.setup() }
}

const box = (tier: string) => screen.findByTestId(`extension-policy-${tier}`) as Promise<HTMLInputElement>

beforeEach(() => {
  vi.clearAllMocks()
  getExtensionPolicy.mockResolvedValue({ allowed_tiers: ['sideloaded'], tiers: TIERS })
})

describe('AllowedIntegrationsCard', () => {
  it('shows each trust level by its label, ticked as the policy says', async () => {
    renderSection(true)
    expect(await box('sideloaded')).toBeChecked()
    expect(await box('verified')).not.toBeChecked()
    expect(screen.getByText('Verified')).toBeInTheDocument()
    expect(screen.getByText('Custom')).toBeInTheDocument()
    expect(screen.queryByText('sideloaded')).not.toBeInTheDocument()
  })

  it('saves a ticked level in the canonical order and refreshes the policy', async () => {
    setExtensionPolicy.mockResolvedValue({ allowed_tiers: TIERS, tiers: TIERS })
    const { invalidate, user } = renderSection(true)
    await user.click(await box('verified'))
    await waitFor(() => expect(setExtensionPolicy).toHaveBeenCalledWith(['verified', 'sideloaded']))
    await waitFor(() => expect(invalidate.mock.calls.map(c => (c[0] as { queryKey?: unknown }).queryKey))
      .toContainEqual(['extension-policy']))
  })

  it('unticks a level', async () => {
    setExtensionPolicy.mockResolvedValue({ allowed_tiers: [], tiers: TIERS })
    const { user } = renderSection(true)
    await user.click(await box('sideloaded'))
    await waitFor(() => expect(setExtensionPolicy).toHaveBeenCalledWith([]))
  })

  it('is read-only without write access', async () => {
    renderSection(false)
    expect(await box('verified')).toBeDisabled()
    expect(await box('sideloaded')).toBeDisabled()
  })
})
