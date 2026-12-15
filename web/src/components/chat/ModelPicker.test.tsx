import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { assistantStatus } from '@/test/assistant-status'
import { ModelPicker } from './ModelPicker'

const getMe = vi.fn()
const getAssistantStatus = vi.fn()
const listChatModels = vi.fn()
vi.mock('@/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getMe: () => getMe(),
  getAssistantStatus: () => getAssistantStatus(),
  listChatModels: () => listChatModels(),
}))

const SONNET = { provider: 'claude', id: 'claude-sonnet-5', label: 'Sonnet 5', connected: true, selectable: true, default: true }
const me = (role: string) => ({ id: 1, email: 'a@example.com', name: 'A', needs_org_selection: false, role })

async function openMenu(onAddKey = vi.fn()) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <ModelPicker model="claude-sonnet-5" onSelect={vi.fn()} onAddKey={onAddKey} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByTestId('chat-model-picker'))
  return onAddKey
}

describe('ModelPicker: providers with no key', () => {
  beforeEach(() => {
    getMe.mockReset().mockResolvedValue(me('owner'))
    getAssistantStatus.mockReset().mockResolvedValue(assistantStatus(false))
    listChatModels.mockReset().mockResolvedValue([])
  })

  it('lists every Assistant provider with a link to its key page when none has a key', async () => {
    await openMenu()
    const rows = [
      ['claude', 'Claude'],
      ['openai', 'OpenAI'],
      ['azure', 'Microsoft Azure'],
      ['gemini', 'Google Gemini'],
      ['langdock', 'Langdock'],
    ]
    for (const [id, name] of rows) {
      const row = await screen.findByTestId(`chat-add-key-${id}`)
      expect(row).toHaveAttribute('href', `/integrations/${id}-assistant`)
      expect(row).toHaveTextContent(name)
      expect(row).toHaveTextContent('Add a key')
    }
    expect(screen.queryByText('No AI provider connected')).toBeNull()
    expect(screen.queryByText('No models')).toBeNull()
  })

  it('lists the providers with no key under the models of the one that has a key', async () => {
    getAssistantStatus.mockResolvedValue(assistantStatus(true, ['claude']))
    listChatModels.mockResolvedValue([SONNET])
    await openMenu()
    expect(await screen.findByTestId('chat-add-key-openai')).toHaveAttribute('href', '/integrations/openai-assistant')
    expect(screen.getByTestId('chat-model-claude-sonnet-5')).toBeInTheDocument()
    expect(screen.queryByTestId('chat-add-key-claude')).toBeNull()
  })

  it('shows the models when a server without the provider list answers', async () => {
    // During a deploy an older server answers with no providers field.
    getAssistantStatus.mockResolvedValue({ assistant_ready: true })
    listChatModels.mockResolvedValue([SONNET])
    await openMenu()
    expect(await screen.findByTestId('chat-model-claude-sonnet-5')).toBeInTheDocument()
    expect(screen.queryByTestId(/^chat-add-key-/)).toBeNull()
  })

  it('tells the chat when a key link is followed', async () => {
    const onAddKey = await openMenu()
    fireEvent.click(await screen.findByTestId('chat-add-key-gemini'))
    expect(onAddKey).toHaveBeenCalled()
  })

  it('shows a member who cannot add a key the providers greyed, with no link', async () => {
    getMe.mockResolvedValue(me('linguist'))
    await openMenu()
    const row = await screen.findByTestId('chat-add-key-openai')
    expect(row).not.toHaveAttribute('href')
    expect(row).toHaveAttribute('data-disabled')
    expect(within(row).getByText('No key')).toBeInTheDocument()
    expect(screen.queryByText('Add a key')).toBeNull()
  })
})
