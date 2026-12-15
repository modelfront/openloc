// The trial AI credit on the Assistant's integration page: shown only where
// it is offered, with what is left, and the switch for an owner or admin.
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

const api = vi.hoisted(() => ({ getTrialAICredit: vi.fn(), setTrialAICredit: vi.fn() }))
vi.mock('@/api/trial-ai-credit', async importOriginal => ({ ...(await importOriginal<object>()), ...api }))

import { TrialAICreditCard } from './TrialAICreditCard'
import { queryKeys } from '@/lib/query-keys'

function renderCard(canWrite: boolean) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return { ...render(<QueryClientProvider client={qc}><TrialAICreditCard canWrite={canWrite} /></QueryClientProvider>), qc }
}

beforeEach(() => vi.clearAllMocks())

describe('TrialAICreditCard', () => {
  it('shows what is left and turns the credit off', async () => {
    api.getTrialAICredit.mockResolvedValue({ offered: true, on: true, limit_cents: 1000, spent_cents: 360 })
    api.setTrialAICredit.mockResolvedValue({ offered: true, on: false, limit_cents: 1000, spent_cents: 360 })
    renderCard(true)
    expect(await screen.findByTestId('trial-ai-credit-left')).toHaveTextContent('US$6.40 of US$10 left')
    await userEvent.click(screen.getByTestId('trial-ai-credit-switch'))
    expect(api.setTrialAICredit).toHaveBeenCalledWith(false, expect.anything())
    await waitFor(() => expect(screen.getByTestId('trial-ai-credit-switch')).toHaveAttribute('aria-checked', 'false'))
  })

  it('is read-only for a manager and absent where not offered', async () => {
    api.getTrialAICredit.mockResolvedValue({ offered: true, on: false, limit_cents: 1000, spent_cents: 0 })
    const { unmount } = renderCard(false)
    expect(await screen.findByTestId('trial-ai-credit-switch')).toHaveAttribute('aria-disabled', 'true')
    unmount()

    api.getTrialAICredit.mockResolvedValue({ offered: false, on: false, limit_cents: 0, spent_cents: 0 })
    const { qc } = renderCard(true)
    await waitFor(() => expect(qc.getQueryState(queryKeys.trialAICredit)?.status).toBe('success'))
    expect(screen.queryByTestId('trial-ai-credit')).toBeNull()
  })
})
