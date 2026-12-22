import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import userEvent from '@testing-library/user-event'
import type { TrialAICredit } from '@/api/trial-ai-credit'
import { AssistantKeyBanner, assistantKeyNotice } from './AssistantKeyBanner'
import { assistantStatus } from '@/test/assistant-status'

const getMe = vi.fn()
const getAssistantStatus = vi.fn()
const getTrialAICredit = vi.fn()
vi.mock('@/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getMe: () => getMe(),
  getAssistantStatus: () => getAssistantStatus(),
}))
vi.mock('@/api/trial-ai-credit', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/trial-ai-credit')>()),
  getTrialAICredit: () => getTrialAICredit(),
}))

const noCredit: TrialAICredit = { offered: false, assistant: { offered: false, limit_cents: 0, on: false, spent_cents: 0 }, translation: { offered: false, limit_cents: 0, on: false, spent_cents: 0 } }

function renderBanner() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <AssistantKeyBanner />
        <Routes>
          <Route path="/integrations" element={<p>The integrations list</p>} />
          <Route path="/integrations/claude-assistant" element={<p>The Claude assistant page</p>} />
          <Route path="*" element={null} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('assistantKeyNotice', () => {
  it('offers an owner or admin the trial AI credit while it is offered and off', () => {
    const n = assistantKeyNotice({ offered: true, assistant: { offered: true, limit_cents: 1000, on: false, spent_cents: 0 }, translation: { offered: true, limit_cents: 1000, on: false, spent_cents: 0 } }, true)
    expect(n.off).toBe(true)
    expect(n.line).toBe('because you haven’t added a valid key for an AI provider yet. Turn on the US$10 trial AI credit, or add your own key.')
    expect(n.action).toEqual({ label: 'Set up the assistant', to: '/integrations/claude-assistant' })
  })

  it('says the credit is used up, or ended with the trial', () => {
    const usedUp = assistantKeyNotice({ offered: true, assistant: { offered: true, limit_cents: 1000, on: true, spent_cents: 1000 }, translation: { offered: true, limit_cents: 1000, on: true, spent_cents: 0 } }, true)
    expect(usedUp.line).toBe('The trial AI credit is used up. Add your own key to keep using the AI assistant.')
    expect(usedUp.action).toEqual({ label: 'Add a key', to: '/integrations?type=assistant' })
    const ended = assistantKeyNotice({ offered: false, assistant: { offered: false, limit_cents: 1000, on: true, spent_cents: 200 }, translation: { offered: false, limit_cents: 1000, on: true, spent_cents: 0 } }, true)
    expect(ended.line).toBe('The trial AI credit has ended. Add your own key to keep using the AI assistant.')
  })

  it('tells an owner or admin with no credit to add a key', () => {
    expect(assistantKeyNotice(noCredit, true)).toEqual({
      off: true,
      line: 'because you haven’t added a valid key for an AI provider yet.',
      action: { label: 'Add a key', to: '/integrations?type=assistant' },
    })
    expect(assistantKeyNotice(undefined, true).action?.label).toBe('Add a key')
  })

  it('sends everyone else to an owner or admin, with no link, whatever the credit says', () => {
    for (const credit of [noCredit, { offered: true, assistant: { offered: true, limit_cents: 1000, on: true, spent_cents: 1000 }, translation: { offered: true, limit_cents: 1000, on: true, spent_cents: 0 } }, undefined]) {
      expect(assistantKeyNotice(credit, false)).toEqual({
        off: true,
        line: 'because your organization has no valid key for an AI provider yet. Ask an owner or admin to add one.',
      })
    }
  })
})

describe('AssistantKeyBanner', () => {
  beforeEach(() => {
    getMe.mockReset().mockResolvedValue({ role: 'admin' })
    getAssistantStatus.mockReset().mockResolvedValue(assistantStatus(false))
    getTrialAICredit.mockReset().mockResolvedValue(noCredit)
  })

  // Let every answer land before checking that nothing rendered.
  const settled = async () => {
    await waitFor(() => expect(getTrialAICredit).toHaveBeenCalled())
    await new Promise(r => setTimeout(r, 0))
  }

  it('shows nothing while the assistant has a key or the credit to run on', async () => {
    getAssistantStatus.mockResolvedValue(assistantStatus(true))
    renderBanner()
    await settled()
    expect(screen.queryByTestId('assistant-key-banner')).not.toBeInTheDocument()
  })

  it('shows an admin the line and a link that opens the Assistant rows', async () => {
    renderBanner()
    expect(await screen.findByTestId('assistant-key-banner')).toHaveTextContent('The AI assistant is off because you haven’t added a valid key for an AI provider yet.')
    await userEvent.setup().click(screen.getByRole('link', { name: 'Add a key' }))
    expect(await screen.findByText('The integrations list')).toBeInTheDocument()
  })

  it('opens the page with the credit switch while the credit is offered', async () => {
    getTrialAICredit.mockResolvedValue({ offered: true, assistant: { offered: true, limit_cents: 1000, on: false, spent_cents: 0 }, translation: { offered: true, limit_cents: 1000, on: false, spent_cents: 0 } })
    renderBanner()
    await userEvent.setup().click(await screen.findByRole('link', { name: 'Set up the assistant' }))
    expect(await screen.findByText('The Claude assistant page')).toBeInTheDocument()
  })

  it('gives a linguist the line with no link', async () => {
    getMe.mockResolvedValue({ role: 'linguist' })
    renderBanner()
    expect(await screen.findByTestId('assistant-key-banner')).toHaveTextContent('Ask an owner or admin to add one.')
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })

  it('still shows when the credit cannot be read', async () => {
    getTrialAICredit.mockRejectedValue(new Error('no answer'))
    renderBanner()
    expect(await screen.findByTestId('assistant-key-banner')).toHaveTextContent('The AI assistant is off because you haven’t added a valid key for an AI provider yet.')
  })

  it('shows nothing in a read-only organization, which cannot add a key', async () => {
    getMe.mockResolvedValue({ role: 'admin', shared_access: { state: 'expired' } })
    renderBanner()
    await settled()
    expect(screen.queryByTestId('assistant-key-banner')).not.toBeInTheDocument()
  })
})
