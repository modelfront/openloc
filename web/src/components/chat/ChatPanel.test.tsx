import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, fireEvent, createEvent, waitFor, act, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider, useQuery } from '@tanstack/react-query'
import { Routes, Route, useLocation } from 'react-router-dom'
import { menuItem, menuText } from '@/test/menu'
import { expectTooltip } from '@/test/tooltip'

function LocationProbe() {
  const location = useLocation()
  return <span data-testid="location-probe">{location.pathname}</span>
}

// Mock the api module BEFORE importing the component. The panel only uses
// sendChatMessage + NoClaudeKeyError from it.
vi.mock('../../api', async () => {
  class NoClaudeKeyError extends Error {
    notice?: string
    constructor(notice?: string) {
      super('no Claude API key configured')
      this.name = 'NoClaudeKeyError'
      this.notice = notice
    }
  }
  return {
    sendChatMessage: vi.fn(),
    listChatModels: vi.fn(),
    confirmChatAction: vi.fn(),
    listChatMessages: vi.fn(),
    listChatConversations: vi.fn(),
    deleteChatConversation: vi.fn(),
    uploadChatFile: vi.fn(),
    listPlaybooks: vi.fn(),
    getAssistantStatus: vi.fn(),
    getMe: vi.fn(async () => ({ id: 1, email: 'a@example.com', name: 'A', needs_org_selection: false, role: 'owner' })),
    listProjectsFilteredPage: vi.fn(),
    enterDemo: vi.fn(async () => ({ token: 't' })),
    getAppConfig: vi.fn(async () => ({ app_url: 'http://localhost', docs_url: '', docs_host: false, developer_url: '', developer_host: false })),
    ApiError: (await vi.importActual<typeof import('../../api/request')>('../../api/request')).ApiError,
    attachmentNote: (await vi.importActual<typeof import('../../api/chat')>('../../api/chat')).attachmentNote,
    isPlainIssueKind: (await vi.importActual<typeof import('../../api/issues')>('../../api/issues')).isPlainIssueKind,
    NoClaudeKeyError,
  }
})

vi.mock('../../api/trial-ai-credit', async () => ({
  ...(await vi.importActual<typeof import('../../api/trial-ai-credit')>('../../api/trial-ai-credit')),
  getTrialAICredit: vi.fn(),
}))
vi.mock('../../lib/guide', () => ({
  runGuide: vi.fn(),
  attachReplies: vi.fn(() => false),
  visibleAnchors: vi.fn(() => ['projects.new', 'nav.tasks']),
}))

vi.mock('../../lib/screenshot', () => ({
  capturePage: vi.fn(async () => new File(['jpeg'], 'screenshot.jpg', { type: 'image/jpeg' })),
}))

import { runGuide, attachReplies } from '../../lib/guide'
import { actionTrail, clearActionTrail, clickTarget, recordTrail } from '../../lib/action-trail'
import {
  sendChatMessage,
  listChatModels,
  confirmChatAction,
  listChatMessages,
  listChatConversations,
  deleteChatConversation,
  uploadChatFile,
  listPlaybooks,
  listProjectsFilteredPage,
  getMe,
  getAppConfig,
  getAssistantStatus,
  NoClaudeKeyError,
  type AppConfig,
  type ChatModelInfo,
} from '../../api'
import { getTrialAICredit } from '../../api/trial-ai-credit'
import { ApiError } from '../../api/request'
import { queryKeys } from '../../lib/query-keys'
import { ChatPanel } from './ChatPanel'
import { assistantStatus } from '../../test/assistant-status'
import { openChatWithPrompt, openChatWithHint } from '../../lib/chat-bus'
import { heldRecording } from '../../lib/watch-recording'
import { capturePage } from '../../lib/screenshot'
import { toast } from 'sonner'

const sendMock = vi.mocked(sendChatMessage)
const modelsMock = vi.mocked(listChatModels)
const confirmMock = vi.mocked(confirmChatAction)
const guideMock = vi.mocked(runGuide)
const attachMock = vi.mocked(attachReplies)
const messagesMock = vi.mocked(listChatMessages)
const conversationsMock = vi.mocked(listChatConversations)
const deleteConversationMock = vi.mocked(deleteChatConversation)
const uploadMock = vi.mocked(uploadChatFile)
const playbooksMock = vi.mocked(listPlaybooks)
const projectsMock = vi.mocked(listProjectsFilteredPage)
const meMock = vi.mocked(getMe)
const readyMock = vi.mocked(getAssistantStatus)
const creditMock = vi.mocked(getTrialAICredit)
const WITH_REPORTS = { app_url: 'http://localhost', docs_url: '', docs_host: false, developer_url: '', developer_host: false, issues: true } as AppConfig
const NO_CREDIT = { offered: false, assistant: { offered: false, limit_cents: 0, on: false, spent_cents: 0 }, translation: { offered: false, limit_cents: 0, on: false, spent_cents: 0 } }

const CLIENT_ME = { id: 1, email: 'a@example.com', name: 'A', needs_org_selection: false, role: 'owner' }
const VENDOR_ME = { ...CLIENT_ME, tenant_kind: 'vendor' as const, vendor_ai_access: { mcp: true, assistant: true, edits: true } }

const MODELS: ChatModelInfo[] = [
  { provider: 'claude', id: 'claude-sonnet-5', label: 'Sonnet 5', connected: true, selectable: true, default: true },
  { provider: 'claude', id: 'claude-opus-5', label: 'Opus 5', connected: true, selectable: true, default: false },
  { provider: 'openai', id: 'gpt-4o', label: 'GPT-4o', connected: false, selectable: false, default: false },
]

function renderPanel() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <ChatPanel />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

function openPanel() {
  fireEvent.click(screen.getByTestId('chat-launcher'))
}

/**
 * Opens the panel and sends a message whose answer asks for a screenshot or a
 * recording; the test scripts the answers to later sends.
 */
function askAfterSending(action: 'ask_screenshot' | 'ask_repeat', reason: string, text?: string) {
  URL.createObjectURL = vi.fn(() => 'blob:shot')
  URL.revokeObjectURL = vi.fn()
  sendMock.mockImplementationOnce(async (_body, handlers) => {
    if (text) handlers.onText(text)
    handlers.onClientAction?.(action, { reason })
    handlers.onDone({ conversation_id: 9 })
  })
  renderPanel()
  openPanel()
  fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'it is broken' } })
  fireEvent.click(screen.getByTestId('chat-send'))
}

/** An ask card's buttons wait for the answer to finish, then render afresh: click the live one. */
async function clickWhenReady(testId: string) {
  await waitFor(() => {
    const el = screen.getByTestId(testId)
    expect(el).toBeEnabled()
    expect(el).not.toHaveAttribute('aria-disabled', 'true')
  })
  fireEvent.click(screen.getByTestId(testId))
}

beforeEach(() => {
  sendMock.mockReset()
  deleteConversationMock.mockReset()
  modelsMock.mockReset()
  confirmMock.mockReset()
  guideMock.mockReset()
  attachMock.mockReset()
  attachMock.mockReturnValue(false)
  messagesMock.mockReset()
  uploadMock.mockReset()
  conversationsMock.mockReset()
  conversationsMock.mockResolvedValue([])
  playbooksMock.mockReset()
  playbooksMock.mockResolvedValue([])
  projectsMock.mockReset()
  projectsMock.mockResolvedValue({ data: [], cursor: 0, has_more: false })
  meMock.mockReset()
  meMock.mockResolvedValue(CLIENT_ME)
  modelsMock.mockResolvedValue(MODELS)
  readyMock.mockReset()
  readyMock.mockResolvedValue(assistantStatus(true))
  creditMock.mockReset()
  creditMock.mockResolvedValue(NO_CREDIT)
  // The resize tests persist panel size; a leaked value would make later
  // tests' panels open at whatever the previous test dragged to.
  localStorage.clear()
})

afterEach(() => {
  vi.restoreAllMocks()
})

describe('ChatPanel', () => {
  it('renders launcher only until opened, then the panel', () => {
    renderPanel()
    expect(screen.queryByTestId('chat-panel')).not.toBeInTheDocument()
    openPanel()
    expect(screen.getByTestId('chat-panel')).toBeInTheDocument()
    expect(screen.queryByTestId('chat-launcher')).not.toBeInTheDocument()
  })

  // The panel is never in the user's screenshot.
  it('marks the panel to be left out of screenshots', () => {
    renderPanel()
    openPanel()
    expect(screen.getByTestId('chat-panel')).toHaveAttribute('data-screenshot', 'exclude')
  })

  it('streams an answer: text deltas accumulate, tool chip appears', async () => {
    sendMock.mockImplementation(async (_body, handlers) => {
      handlers.onToolStart('openloc_list_jobs')
      handlers.onToolEnd('openloc_list_jobs', true, false)
      handlers.onText('Two jobs ')
      handlers.onText('are overdue.')
      handlers.onDone({ conversation_id: 7 })
    })
    renderPanel()
    openPanel()

    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'overdue?' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    await waitFor(() => {
      expect(screen.getByText('Two jobs are overdue.')).toBeInTheDocument()
    })
    const chip = screen.getByTestId('chat-tool-chip')
    // Chip drops the openloc_ prefix for humans.
    expect(chip.textContent).toContain('list_jobs')
    // User bubble also present.
    expect(screen.getByText('overdue?')).toBeInTheDocument()
  })

  it('threads conversation_id into the second send', async () => {
    sendMock.mockImplementation(async (_body, handlers) => {
      handlers.onText('answer')
      handlers.onDone({ conversation_id: 99 })
    })
    renderPanel()
    openPanel()

    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'first' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(1))
    expect(sendMock.mock.calls[0][0].conversation_id).toBeUndefined()

    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'second' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
    expect(sendMock.mock.calls[1][0].conversation_id).toBe(99)
  })

  describe('typing and sending', () => {
    it('on a computer, Enter sends the message', async () => {
      sendMock.mockResolvedValue(undefined)
      renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'line one\nline two' } })
      fireEvent.keyDown(screen.getByTestId('chat-input'), { key: 'Enter' })
      await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(1))
      expect(sendMock.mock.calls[0][0].message).toBe('line one\nline two')
    })

    it('Shift+Enter adds a new line and does not send', () => {
      renderPanel()
      openPanel()
      const input = screen.getByTestId('chat-input')
      fireEvent.change(input, { target: { value: 'line one' } })
      const enter = createEvent.keyDown(input, { key: 'Enter', shiftKey: true })
      fireEvent(input, enter)
      expect(enter.defaultPrevented).toBe(false)
      expect(sendMock).not.toHaveBeenCalled()
    })

    it.each([
      ['while it is composing', { isComposing: true }],
      ['that ends its composition (Safari)', { isComposing: false, keyCode: 229 }],
    ])('Enter for an input method %s does not send', (_name, state) => {
      renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'にほん' } })
      fireEvent.keyDown(screen.getByTestId('chat-input'), { key: 'Enter', ...state })
      expect(sendMock).not.toHaveBeenCalled()
    })

    describe('on a touch screen', () => {
      beforeEach(() => {
        vi.stubGlobal('matchMedia', (query: string) => ({
          matches: query === '(pointer: coarse)', media: query,
          addEventListener: () => {}, removeEventListener: () => {}, addListener: () => {}, removeListener: () => {},
        }))
      })
      afterEach(() => vi.unstubAllGlobals())

      it('Enter adds a new line and does not send', () => {
        renderPanel()
        openPanel()
        const input = screen.getByTestId('chat-input')
        fireEvent.change(input, { target: { value: 'line one' } })
        const enter = createEvent.keyDown(input, { key: 'Enter' })
        fireEvent(input, enter)
        expect(enter.defaultPrevented).toBe(false)
        expect(sendMock).not.toHaveBeenCalled()
      })

      it('the Send button sends', async () => {
        sendMock.mockResolvedValue(undefined)
        renderPanel()
        openPanel()
        fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'line one\nline two' } })
        fireEvent.click(screen.getByTestId('chat-send'))
        await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(1))
        expect(sendMock.mock.calls[0][0].message).toBe('line one\nline two')
      })
    })

    it('a sent message keeps its line breaks', async () => {
      sendMock.mockResolvedValue(undefined)
      renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'line one\nline two' } })
      fireEvent.click(screen.getByTestId('chat-send'))
      const bubble = await screen.findByTestId('chat-user-message')
      expect(bubble.textContent).toBe('line one\nline two')
      expect(bubble).toHaveClass('whitespace-pre-wrap')
    })

    it('links in a sent message are clickable and the text around them stays', async () => {
      sendMock.mockResolvedValue(undefined)
      renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), {
        target: { value: 'see https://example.com/a?b=1, and *this* http://example.com.' },
      })
      fireEvent.click(screen.getByTestId('chat-send'))
      const bubble = await screen.findByTestId('chat-user-message')
      expect(bubble.textContent).toBe('see https://example.com/a?b=1, and *this* http://example.com.')
      const links = within(bubble).getAllByRole('link')
      expect(links.map(a => a.getAttribute('href'))).toEqual(['https://example.com/a?b=1', 'http://example.com'])
      expect(links[0]).toHaveAttribute('target', '_blank')
      expect(links[0]).toHaveAttribute('rel', 'noreferrer')
    })

    it('text that only looks like a link stays plain', async () => {
      sendMock.mockResolvedValue(undefined)
      renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'javascript:alert(1) and example.com' } })
      fireEvent.click(screen.getByTestId('chat-send'))
      const bubble = await screen.findByTestId('chat-user-message')
      expect(within(bubble).queryByRole('link')).toBeNull()
    })
  })

  it('new-conversation button clears history and drops the thread id', async () => {
    sendMock.mockImplementation(async (_body, handlers) => {
      handlers.onText('answer')
      handlers.onDone({ conversation_id: 5 })
    })
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'q' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(screen.getByText('answer')).toBeInTheDocument())

    fireEvent.click(screen.getByTestId('chat-new'))
    expect(screen.queryByText('answer')).not.toBeInTheDocument()

    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'fresh' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
    expect(sendMock.mock.calls[1][0].conversation_id).toBeUndefined()
  })

  it('says the assistant has no key as soon as it opens with no provider connected', async () => {
    modelsMock.mockResolvedValue(MODELS.map(m => ({ ...m, connected: false, selectable: false })))
    readyMock.mockResolvedValue(assistantStatus(false))
    renderPanel()
    openPanel()
    // No key was ever used here, so no provider is named.
    expect(await screen.findByText("You haven't added an AI key.")).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add a key' })).toHaveAttribute('href', '/integrations/claude-assistant')
    expect(screen.getByTestId('chat-input')).toBeDisabled()
    expect(sendMock).not.toHaveBeenCalled()
    expect(localStorage.getItem('openloc-chat-key-provider') ?? '').toBe('')
  })

  it('ignores a provider saved before it meant a used key', async () => {
    localStorage.setItem('openloc-chat-provider', 'claude')
    modelsMock.mockResolvedValue(MODELS.map(m => ({ ...m, connected: false, selectable: false })))
    readyMock.mockResolvedValue(assistantStatus(false))
    renderPanel()
    openPanel()
    expect(await screen.findByText("You haven't added an AI key.")).toBeInTheDocument()
  })

  it('links Add a key to the provider the message names', async () => {
    localStorage.setItem('openloc-chat-key-provider', 'openai')
    // The default row is Claude, with no key.
    modelsMock.mockResolvedValue(MODELS.map(m => ({ ...m, connected: false, selectable: false })))
    readyMock.mockResolvedValue(assistantStatus(false))
    renderPanel()
    openPanel()
    expect(await screen.findByText("You haven't added an OpenAI key.")).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add a key' })).toHaveAttribute('href', '/integrations/openai-assistant')
  })

  it('tells a member the organization has no AI key when no key was ever used', async () => {
    meMock.mockResolvedValue({ ...CLIENT_ME, role: 'linguist' })
    modelsMock.mockResolvedValue(MODELS.map(m => ({ ...m, connected: false, selectable: false })))
    readyMock.mockResolvedValue(assistantStatus(false))
    renderPanel()
    openPanel()
    expect(await screen.findByText('Your organization has no AI key.')).toBeInTheDocument()
  })

  it('keeps the chat open to messages when a key is set but lists no models', async () => {
    modelsMock.mockResolvedValue([])
    readyMock.mockResolvedValue(assistantStatus(true))
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={qc}><MemoryRouter><ChatPanel /></MemoryRouter></QueryClientProvider>)
    openPanel()
    // Both answers are in before the window is read.
    await waitFor(() => expect(qc.getQueryState(queryKeys.chat.ready)?.status).toBe('success'))
    await waitFor(() => expect(qc.getQueryState(queryKeys.chat.models)?.status).toBe('success'))
    expect(screen.queryByText(/You haven't added/)).not.toBeInTheDocument()
    expect(screen.getByTestId('chat-input')).not.toBeDisabled()
  })

  it('says the trial AI credit is used up as soon as it opens', async () => {
    modelsMock.mockResolvedValue([])
    readyMock.mockResolvedValue(assistantStatus(false))
    creditMock.mockResolvedValue({ offered: true, assistant: { offered: true, limit_cents: 1000, on: true, spent_cents: 1000 }, translation: { offered: true, limit_cents: 1000, on: true, spent_cents: 0 } })
    renderPanel()
    openPanel()
    expect(await screen.findByText('The trial AI credit is used up.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add your own key' })).toHaveAttribute('href', '/integrations/claude-assistant')
  })

  it('offers the trial AI credit while it is offered and off', async () => {
    readyMock.mockResolvedValue(assistantStatus(false))
    creditMock.mockResolvedValue({ offered: true, assistant: { offered: true, limit_cents: 1000, on: false, spent_cents: 0 }, translation: { offered: true, limit_cents: 1000, on: false, spent_cents: 0 } })
    renderPanel()
    openPanel()
    expect(await screen.findByText('Turn on the US$10 trial AI credit, or add your own key.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Set up the assistant' })).toHaveAttribute('href', '/integrations/claude-assistant')
  })

  it('tells a member who cannot turn the trial AI credit on to ask an owner or admin, with no link', async () => {
    meMock.mockResolvedValue({ ...CLIENT_ME, role: 'linguist' })
    readyMock.mockResolvedValue(assistantStatus(false))
    creditMock.mockResolvedValue({ offered: true, assistant: { offered: true, limit_cents: 1000, on: false, spent_cents: 0 }, translation: { offered: true, limit_cents: 1000, on: false, spent_cents: 0 } })
    renderPanel()
    openPanel()
    expect(await screen.findByText('Ask an owner or admin to turn on the trial AI credit or add a key.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Set up the assistant' })).not.toBeInTheDocument()
  })

  it('says the trial AI credit has ended as soon as it opens', async () => {
    modelsMock.mockResolvedValue([])
    readyMock.mockResolvedValue(assistantStatus(false))
    creditMock.mockResolvedValue({ offered: false, assistant: { offered: false, limit_cents: 1000, on: true, spent_cents: 200 }, translation: { offered: false, limit_cents: 1000, on: true, spent_cents: 0 } })
    renderPanel()
    openPanel()
    expect(await screen.findByText('The trial AI credit has ended.')).toBeInTheDocument()
  })

  it('asks again whether a key is set each time the chat opens with none', async () => {
    readyMock.mockResolvedValueOnce(assistantStatus(false)).mockResolvedValue(assistantStatus(true))
    renderPanel()
    await waitFor(() => expect(within(screen.getByTestId('chat-launcher')).getByTestId('assistant-stars')).toBeInTheDocument())
    openPanel()
    // A key added in another browser since the page loaded: the chat takes messages.
    await waitFor(() => expect(screen.getByTestId('chat-input')).not.toBeDisabled())
    expect(screen.queryByText("You haven't added a Claude key.")).not.toBeInTheDocument()
  })

  it('asks again whether a key is set when a prompt card opens the chat', async () => {
    readyMock.mockResolvedValueOnce(assistantStatus(false)).mockResolvedValue(assistantStatus(true))
    renderPanel()
    await waitFor(() => expect(within(screen.getByTestId('chat-launcher')).getByTestId('assistant-stars')).toBeInTheDocument())
    act(() => openChatWithPrompt('What needs my attention today?'))
    await waitFor(() => expect(screen.getByTestId('chat-input')).not.toBeDisabled())
  })

  it.each([
    ['that asks for a change', { allowWrites: true }, true],
    ['that only asks', undefined, undefined],
  ])('a prompt card %s sends nothing by itself, and its message carries whether writing is allowed', async (_, options, allowed) => {
    sendMock.mockResolvedValue(undefined)
    renderPanel()
    act(() => openChatWithPrompt('Create a translation project for me.', options))
    await waitFor(() => expect(screen.getByTestId('chat-input')).toHaveValue('Create a translation project for me.'))
    expect(screen.getByTestId('chat-mode-picker')).toHaveTextContent(allowed ? 'Allow write' : 'Read-only')
    expect(sendMock).not.toHaveBeenCalled()
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(1))
    expect(sendMock.mock.calls[0][0].allow_writes).toBe(allowed)
  })

  it('tells a member who cannot add a key to ask an owner or admin, with no link', async () => {
    meMock.mockResolvedValue({ ...CLIENT_ME, role: 'linguist' })
    readyMock.mockResolvedValue(assistantStatus(false))
    renderPanel()
    openPanel()
    expect(await screen.findByText('Ask an owner or admin to add one.')).toBeInTheDocument()
    expect(screen.getByText('Your organization has no Claude key.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Add/ })).not.toBeInTheDocument()
  })

  it('keeps the provider logo on the Model button when a key is set but lists no models', async () => {
    modelsMock.mockResolvedValue(MODELS.map(m => ({ ...m, connected: false, selectable: false })))
    readyMock.mockResolvedValue(assistantStatus(true))
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(<QueryClientProvider client={qc}><MemoryRouter><ChatPanel /></MemoryRouter></QueryClientProvider>)
    openPanel()
    await waitFor(() => expect(qc.getQueryState(queryKeys.chat.ready)?.status).toBe('success'))
    await waitFor(() => expect(qc.getQueryState(queryKeys.chat.models)?.status).toBe('success'))
    const picker = screen.getByTestId('chat-model-picker')
    expect(within(picker).queryByTestId('assistant-stars')).toBeNull()
    expect(within(picker).getByTestId('integration-icon-claude')).toBeInTheDocument()
  })

  it("names the selected model's provider in the no-key link", async () => {
    modelsMock.mockResolvedValue([
      { provider: 'openai', id: 'gpt-5', label: 'GPT-5', connected: true, selectable: true, default: true },
    ])
    sendMock.mockRejectedValue(new NoClaudeKeyError())
    renderPanel()
    openPanel()
    await waitFor(() => expect(modelsMock).toHaveBeenCalled())
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'hello' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    expect(await screen.findByRole('button', { name: 'Add a key' })).toHaveAttribute('href', '/integrations/openai-assistant')
    expect(screen.getByText("You haven't added an OpenAI key.")).toBeInTheDocument()
  })

  it("names the provider of the last model the menu showed when no key is left", async () => {
    localStorage.setItem('openloc-chat-model', 'gpt-5')
    modelsMock.mockResolvedValueOnce([
      { provider: 'openai', id: 'gpt-5', label: 'GPT-5', connected: true, selectable: true, default: true },
    ])
    const first = renderPanel()
    await waitFor(() => expect(localStorage.getItem('openloc-chat-key-provider')).toBe('openai'))
    first.unmount()

    // The key is gone: no model rows, so only the remembered provider can name it.
    modelsMock.mockResolvedValue([])
    readyMock.mockResolvedValue(assistantStatus(false))
    renderPanel()
    openPanel()
    expect(await screen.findByText("You haven't added an OpenAI key.")).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add a key' })).toHaveAttribute('href', '/integrations/openai-assistant')
  })

  it('says the trial AI credit is used up and sends the user to add their own key', async () => {
    sendMock.mockRejectedValue(new NoClaudeKeyError('The trial AI credit is used up.'))
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'hello' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    expect(await screen.findByText('The trial AI credit is used up.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Add your own key' })).toHaveAttribute('href', '/integrations/claude-assistant')
  })

  describe('what the bar at the top reads, after a turn', () => {
    it('asks whether the credit is on also when the organization has a key of its own', async () => {
      answer()
      creditMock.mockResolvedValue({ offered: true, assistant: { offered: true, limit_cents: 1000, on: true, spent_cents: 990 }, translation: { offered: true, limit_cents: 1000, on: true, spent_cents: 0 } })
      renderPanel()
      openPanel()
      await waitFor(() => expect(creditMock).toHaveBeenCalledTimes(1))
      sendHello()
      await screen.findByText('Done.')
      await waitFor(() => expect(creditMock).toHaveBeenCalledTimes(2))
      await waitFor(() => expect(modelsMock).toHaveBeenCalledTimes(2))
    })

    const renderWithCredit = (on: boolean) => {
      creditMock.mockResolvedValue({ offered: true, assistant: { offered: true, limit_cents: 1000, on, spent_cents: 990 }, translation: { offered: true, limit_cents: 1000, on: on, spent_cents: 0 } })
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
      qc.setQueryData(queryKeys.trialAICredit, { offered: true, assistant: { offered: true, limit_cents: 1000, on, spent_cents: 990 }, translation: { offered: true, limit_cents: 1000, on: on, spent_cents: 0 } })
      qc.setQueryData(queryKeys.chat.ready, assistantStatus(true))
      render(
        <QueryClientProvider client={qc}>
          <MemoryRouter>
            <ChatPanel />
          </MemoryRouter>
        </QueryClientProvider>,
      )
      openPanel()
      return qc
    }
    const sendHello = () => {
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'hello' } })
      fireEvent.click(screen.getByTestId('chat-send'))
    }
    const answer = () => sendMock.mockImplementationOnce(async (_body, handlers) => {
      handlers.onText('Done.')
      handlers.onDone({ conversation_id: 9 })
    })

    it('marks the Start page stale after a turn on the credit, which may have used it up', async () => {
      answer()
      const qc = renderWithCredit(true)
      qc.setQueryData(queryKeys.getStarted, {})
      sendHello()
      await screen.findByText('Done.')
      await waitFor(() => expect(qc.getQueryState(queryKeys.getStarted)?.isInvalidated).toBe(true))
    })

    it('reads the model list and the key state again when a send finds no key', async () => {
      sendMock.mockRejectedValue(new NoClaudeKeyError())
      renderWithCredit(false)
      await waitFor(() => expect(modelsMock).toHaveBeenCalledTimes(1))
      const asked = readyMock.mock.calls.length
      sendHello()
      await screen.findByText("You haven't added a Claude key.")
      await waitFor(() => expect(modelsMock).toHaveBeenCalledTimes(2))
      await waitFor(() => expect(readyMock).toHaveBeenCalledTimes(asked + 1))
    })

    it('reads the credit and the model list again after a turn on the trial AI credit', async () => {
      answer()
      renderWithCredit(true)
      await waitFor(() => expect(modelsMock).toHaveBeenCalledTimes(1))
      await waitFor(() => expect(creditMock).toHaveBeenCalledTimes(1))
      const asked = readyMock.mock.calls.length
      sendHello()
      await screen.findByText('Done.')
      await waitFor(() => expect(modelsMock).toHaveBeenCalledTimes(2))
      await waitFor(() => expect(creditMock).toHaveBeenCalledTimes(2))
      await waitFor(() => expect(readyMock).toHaveBeenCalledTimes(asked + 1))
    })

    it('reads nothing again after a turn on a key of the organization', async () => {
      answer()
      renderWithCredit(false)
      await waitFor(() => expect(modelsMock).toHaveBeenCalledTimes(1))
      await waitFor(() => expect(creditMock).toHaveBeenCalledTimes(1))
      const asked = readyMock.mock.calls.length
      sendHello()
      await screen.findByText('Done.')
      await waitFor(() => expect(screen.getByTestId('chat-send')).toBeInTheDocument())
      expect(modelsMock).toHaveBeenCalledTimes(1)
      expect(creditMock).toHaveBeenCalledTimes(1)
      expect(readyMock).toHaveBeenCalledTimes(asked)
    })
  })

  it('sends the user to the Assistant integration when the tenant has no assistant key', async () => {
    sendMock.mockRejectedValue(new NoClaudeKeyError())
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'hello' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    await waitFor(() => {
      expect(screen.getByText("You haven't added a Claude key.")).toBeInTheDocument()
    })
    // Pins where the link goes, not only the words.
    expect(screen.getByRole('button', { name: 'Add a key' })).toHaveAttribute('href', '/integrations/claude-assistant')
    // The failed exchange must not linger as a half-rendered bubble.
    expect(screen.queryByText('hello')).not.toBeInTheDocument()
    // Input is disabled — nothing to chat with.
    expect(screen.getByTestId('chat-input')).toBeDisabled()
  })

  it('renders a stream error inline without losing the user message', async () => {
    sendMock.mockImplementation(async (_body, handlers) => {
      handlers.onError('Claude is rate-limiting requests — try again in a moment.')
    })
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'q' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    await waitFor(() => {
      expect(screen.getByTestId('chat-error').textContent).toContain('rate-limiting')
    })
    expect(screen.getByText('q')).toBeInTheDocument()
  })

  it('shows a plain sentence, not the raw error, when the send fails unexpectedly', async () => {
    sendMock.mockRejectedValue(new TypeError("Cannot read properties of undefined (reading 'path')"))
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'q' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    await waitFor(() => {
      expect(screen.getByTestId('chat-error').textContent).toBe('Something went wrong. Try again.')
    })
  })

  it('an answer cut off offers Try again, which asks again in the same conversation', async () => {
    sendMock.mockImplementationOnce(async (_body, handlers) => {
      handlers.onStart?.({ conversation_id: 7 })
      handlers.onText('partial')
      handlers.onError('connection to the assistant was interrupted — try again', { interrupted: true })
    }).mockImplementationOnce(async (_body, handlers) => handlers.onDone({ conversation_id: 7 }))
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'my question' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    const retry = await within(await screen.findByTestId('chat-replies')).findByRole('button', { name: 'Try again' })
    fireEvent.click(retry)
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
    expect(sendMock.mock.calls[1][0]).toMatchObject({ conversation_id: 7, message: 'Try again' })
  })

  it('an error from the server offers no Try again: asking again would fail the same way', async () => {
    sendMock.mockImplementationOnce(async (_body, handlers) => {
      handlers.onStart?.({ conversation_id: 7 })
      handlers.onError('Your Claude API key was rejected — reconnect it in AI settings.')
    })
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'my question' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    await screen.findByTestId('chat-error')
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull()
  })

  it('in write mode, an answer cut before any tool started still offers Try again', async () => {
    localStorage.setItem('openloc-chat-mode', 'write')
    sendMock.mockImplementationOnce(async (_body, handlers) => {
      handlers.onStart?.({ conversation_id: 7 })
      handlers.onText('partial')
      handlers.onError('connection to the assistant was interrupted — try again', { interrupted: true })
    })
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'what is a fuzzy match?' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    expect(await screen.findByRole('button', { name: 'Try again' })).toBeInTheDocument()
  })

  it('in write mode, an answer cut after a tool started offers no Try again: the tool may have changed data', async () => {
    localStorage.setItem('openloc-chat-mode', 'write')
    sendMock.mockImplementationOnce(async (_body, handlers) => {
      handlers.onStart?.({ conversation_id: 7 })
      handlers.onToolStart('openloc_create_chart')
      handlers.onError('connection to the assistant was interrupted — try again', { interrupted: true })
    })
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'add a chart' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    await screen.findByTestId('chat-error')
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull()
  })

  it('send is inert for empty input and looks neutral, then turns primary with text', () => {
    renderPanel()
    openPanel()
    const btn = screen.getByTestId('chat-send')
    expect(btn).toHaveAttribute('aria-disabled', 'true')
    fireEvent.click(btn)
    expect(sendMock).not.toHaveBeenCalled()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'hi' } })
    expect(screen.getByTestId('chat-send')).toHaveAttribute('aria-disabled', 'false')
  })

  it('model picker: shows default, selects Opus, persists, and sends the model', async () => {
    sendMock.mockImplementation(async (_body, handlers) => {
      handlers.onText('ok')
      handlers.onDone({ conversation_id: 1 })
    })
    renderPanel()
    openPanel()

    // Defaults to the registry default once models load.
    const picker = screen.getByTestId('chat-model-picker')
    await waitFor(() => expect(picker.textContent).toContain('Sonnet 5'))

    // Open dropdown: OpenAI entry visible but disabled with its reason.
    fireEvent.click(picker)
    const gpt = await menuItem('chat-model-gpt-4o')
    expect(gpt).toHaveAttribute('aria-disabled', 'true')
    expect(gpt.textContent).toContain('no key')

    // The picker under the message box names the current model.
    await waitFor(() => expect(picker.textContent).toContain('Sonnet 5'))

    // Select Opus 5 → the picker's label updates and the selection persists.
    fireEvent.click(screen.getByTestId('chat-model-claude-opus-5'))
    await waitFor(() => expect(picker.textContent).toContain('Opus 5'))
    expect(localStorage.getItem('openloc-chat-model')).toBe('claude-opus-5')

    // The chosen model rides the send body.
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'q' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(1))
    expect(sendMock.mock.calls[0][0].model).toBe('claude-opus-5')
  })

  it('model picker: stale stored selection snaps back to the default', async () => {
    localStorage.setItem('openloc-chat-model', 'claude-retired-model')
    renderPanel()
    openPanel()
    // The stored id isn't in the list → picker falls back to the default.
    await waitFor(() =>
      expect(screen.getByTestId('chat-model-picker').textContent).toContain('Sonnet 5'),
    )
    await waitFor(() => expect(localStorage.getItem('openloc-chat-model')).not.toBe('claude-retired-model'))
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'q' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(1))
    expect(sendMock.mock.calls[0][0].model).toBeUndefined()
  })

  it('model picker: a model nobody picked is not remembered, so a key added beside the trial AI credit becomes the default', async () => {
    localStorage.setItem('openloc-chat-model', 'us.anthropic.claude-sonnet-5')
    const credit = { provider: 'claude', id: 'trial-ai-credit', label: 'Claude · trial AI credit', connected: true, selectable: true }
    modelsMock.mockResolvedValue([{ ...credit, default: true }])
    const first = renderPanel()
    openPanel()
    await waitFor(() => expect(screen.getByTestId('chat-model-picker')).toHaveTextContent('Claude · trial AI credit'))
    first.unmount()

    modelsMock.mockResolvedValue([
      { provider: 'gemini', id: 'gemini-3-pro', label: 'Gemini 3 Pro', connected: true, selectable: true, default: false },
      { ...credit, default: false },
    ])
    renderPanel()
    openPanel()
    const picker = screen.getByTestId('chat-model-picker')
    await waitFor(() => expect(picker).toHaveTextContent('Gemini 3 Pro'))

    fireEvent.click(picker)
    fireEvent.click(await screen.findByTestId('chat-model-trial-ai-credit'))
    await waitFor(() => expect(picker).toHaveTextContent('Claude · trial AI credit'))
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'q' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(1))
    expect(sendMock.mock.calls[0][0].model).toBe('trial-ai-credit')
  })

  it('model picker: never moves to the trial AI credit by itself when the own key lists no models', async () => {
    localStorage.setItem('openloc-chat-model', 'gemini-3-pro')
    modelsMock.mockResolvedValue([
      { provider: 'claude', id: 'trial-ai-credit', label: 'Claude · trial AI credit', connected: true, selectable: true, default: false },
    ])
    renderPanel()
    openPanel()
    fireEvent.click(screen.getByTestId('chat-model-picker'))
    expect(await screen.findByTestId('chat-model-trial-ai-credit')).toBeInTheDocument()
    expect(localStorage.getItem('openloc-chat-model')).toBe('gemini-3-pro')
    expect(screen.getByTestId('chat-model-picker')).not.toHaveTextContent('trial AI credit')
  })

  // Both keys hold bare strings, not JSON; a JSON read would drop them.
  it('model picker: a stored bare model id is restored on mount', async () => {
    localStorage.setItem('openloc-chat-model', 'claude-opus-5')
    renderPanel()
    openPanel()
    await waitFor(() =>
      expect(screen.getByTestId('chat-model-picker').textContent).toContain('Opus 5'),
    )
    expect(localStorage.getItem('openloc-chat-model')).toBe('claude-opus-5')
  })

  it('mode picker: a stored bare `write` opens in write mode', () => {
    localStorage.setItem('openloc-chat-mode', 'write')
    renderPanel()
    openPanel()
    expect(screen.getByTestId('chat-mode-picker')).toHaveTextContent('Allow write')
    expect(localStorage.getItem('openloc-chat-mode')).toBe('write')
  })

  it('sends the current page path and navigates on client_action', async () => {
    sendMock.mockImplementation(async (_body, handlers) => {
      handlers.onClientAction?.('navigate', { path: '/projects/42' })
      handlers.onText('Opened project 42.')
      handlers.onDone({ conversation_id: 1 })
    })
    // Probe element rendered by the router so navigation is observable.
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/tasks']}>
          <Routes>
            <Route path="*" element={<LocationProbe />} />
          </Routes>
          <ChatPanel />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'open alpha' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    await waitFor(() => expect(screen.getByText('Opened project 42.')).toBeInTheDocument())
    // Context rode the send…
    expect(sendMock.mock.calls[0][0].page_path).toBe('/tasks')
    // …and the client action moved the router.
    expect(screen.getByTestId('location-probe').textContent).toBe('/projects/42')
  })

  describe('guarded tool confirmation', () => {
    const request = {
      tool: 'openloc_delete_custom_palette',
      args: { id: 'ocean' },
      summary: 'Delete your custom palette "Ocean".',
      effects: ['It is your active palette; the default palette takes its place.'],
      token: '123.abc',
      expires_at: '2026-09-24T12:10:00Z',
    }
    async function streamPreview() {
      sendMock.mockImplementation(async (_body, handlers) => {
        handlers.onConfirmRequired?.(request)
        handlers.onText('Confirm in the card to delete it.')
        handlers.onDone({ conversation_id: 9 })
      })
      renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'delete ocean' } })
      fireEvent.click(screen.getByTestId('chat-send'))
      await waitFor(() => expect(screen.getByTestId('chat-confirm')).toHaveAttribute('data-state', 'pending'))
    }

    it('confirming in the dialog posts the token with the exact tool and args', async () => {
      confirmMock.mockResolvedValue({ ok: true, message: 'done' })
      await streamPreview()
      expect(screen.getByText('Needs your confirmation')).toBeInTheDocument()
      expect(confirmMock).not.toHaveBeenCalled()

      fireEvent.click(screen.getByTestId('chat-confirm-review'))
      expect(await screen.findByText(/the default palette takes its place/)).toBeInTheDocument()
      fireEvent.click(screen.getByRole('button', { name: 'Delete' }))

      await waitFor(() => expect(screen.getByTestId('chat-confirm')).toHaveAttribute('data-state', 'done'))
      expect(confirmMock).toHaveBeenCalledWith({
        conversation_id: 9,
        tool: 'openloc_delete_custom_palette',
        args: { id: 'ocean' },
        confirm_token: '123.abc',
      })
    })

    it('cancel never calls the server', async () => {
      await streamPreview()
      fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
      expect(screen.getByTestId('chat-confirm')).toHaveAttribute('data-state', 'cancelled')
      expect(screen.queryByTestId('chat-confirm-review')).not.toBeInTheDocument()
      expect(confirmMock).not.toHaveBeenCalled()
    })

    it('a refused confirm shows as failed', async () => {
      clearActionTrail()
      const message = 'QA errors block confirming this segment: ACME-77'
      confirmMock.mockResolvedValue({ ok: false, message })
      await streamPreview()
      fireEvent.click(screen.getByTestId('chat-confirm-review'))
      fireEvent.click(await screen.findByRole('button', { name: 'Delete' }))
      await waitFor(() => expect(screen.getByTestId('chat-confirm')).toHaveAttribute('data-state', 'failed'))
      // The reason can quote the segment: the recent actions keep the tool's name only.
      recordTrail({ kind: 'toast', level: 'error', message })
      expect(actionTrail()).toMatchObject([{ message: expect.stringMatching(/^openloc_\w+ from the assistant failed$/) }])
    })

    describe('a question or feedback', () => {
      const feedback = {
        tool: 'openloc_report_issue',
        args: { kind: 'feedback', areas: ['editor'], title: 'Slow editor', description: 'The editor is slow.' },
        summary: 'Send “Slow editor” to the support team as feedback.',
        token: '123.abc',
        expires_at: '2026-09-24T12:10:00Z',
      }
      const say = (text: string) => {
        fireEvent.change(screen.getByTestId('chat-input'), { target: { value: text } })
        fireEvent.click(screen.getByTestId('chat-send'))
      }

      it('Send and Edit on its card wait until the answer that brought it ends', async () => {
        let finish!: () => void
        sendMock.mockImplementation(async (_body, handlers) => {
          handlers.onStart?.({ conversation_id: 9 })
          handlers.onConfirmRequired?.(feedback)
          await new Promise<void>(resolve => { finish = resolve })
          handlers.onDone({ conversation_id: 9 })
        })
        renderPanel()
        openPanel()
        say('the editor is slow, tell the team')

        expect(await screen.findByTestId('chat-report-send')).toHaveAttribute('aria-disabled', 'true')
        expect(screen.getByTestId('chat-report-edit')).toHaveAttribute('aria-disabled', 'true')
        await act(async () => finish())
        await waitFor(() => expect(screen.getByTestId('chat-report-send')).not.toHaveAttribute('aria-disabled', 'true'))
        expect(screen.getByTestId('chat-report-edit')).not.toHaveAttribute('aria-disabled', 'true')
      })

      it('an older card waits too while a new answer streams, and is cancelled when that answer brings a new draft', async () => {
        sendMock.mockImplementationOnce(async (_body, handlers) => {
          handlers.onConfirmRequired?.(feedback)
          handlers.onDone({ conversation_id: 9 })
        })
        let redraft!: () => void
        sendMock.mockImplementationOnce(async (_body, handlers) => {
          await new Promise<void>(resolve => { redraft = resolve })
          handlers.onConfirmRequired?.({ ...feedback, args: { ...feedback.args, description: 'Slow.' } })
          handlers.onDone({ conversation_id: 9 })
        })
        renderPanel()
        openPanel()
        say('the editor is slow, tell the team')
        await waitFor(() => expect(screen.getByTestId('chat-report-send')).not.toHaveAttribute('aria-disabled', 'true'))

        say('make it shorter')
        await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
        expect(screen.getByTestId('chat-report-send')).toHaveAttribute('aria-disabled', 'true')
        expect(screen.getByTestId('chat-report-edit')).toHaveAttribute('aria-disabled', 'true')

        await act(async () => redraft())
        const [older, newer] = await screen.findAllByTestId('chat-confirm')
        expect(older).toHaveAttribute('data-state', 'cancelled')
        expect(within(older).queryByTestId('chat-report-send')).toBeNull()
        await waitFor(() => expect(within(newer).getByTestId('chat-report-send')).not.toHaveAttribute('aria-disabled', 'true'))
      })

      it('each message tells the server while its card waits, and no longer once it is cancelled', async () => {
        sendMock.mockImplementation(async (_body, handlers) => {
          handlers.onText('ok')
          handlers.onDone({ conversation_id: 9 })
        })
        sendMock.mockImplementationOnce(async (_body, handlers) => {
          handlers.onConfirmRequired?.(feedback)
          handlers.onDone({ conversation_id: 9 })
        })
        renderPanel()
        openPanel()
        say('the editor is slow, tell the team')
        await waitFor(() => expect(screen.getByTestId('chat-report-send')).not.toHaveAttribute('aria-disabled', 'true'))
        expect(sendMock.mock.calls[0][0].plain_draft_waiting).toBeUndefined()

        say('make it shorter')
        await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
        expect(sendMock.mock.calls[1][0].plain_draft_waiting).toBe(true)
        // The answer brought no new draft: the card can be sent again.
        await waitFor(() => expect(screen.getByTestId('chat-report-send')).not.toHaveAttribute('aria-disabled', 'true'))
        expect(screen.getByTestId('chat-report-edit')).not.toHaveAttribute('aria-disabled', 'true')

        fireEvent.click(within(screen.getByTestId('chat-confirm')).getByRole('button', { name: 'Cancel' }))
        expect(screen.getByTestId('chat-confirm')).toHaveAttribute('data-state', 'cancelled')
        await screen.findByTestId('chat-send')
        say('the export is broken, report it')
        await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(3))
        expect(sendMock.mock.calls[2][0].plain_draft_waiting).toBeUndefined()
      })
    })
  })

  it('an attached file rides the next message as an upload_id note, then clears', async () => {
    uploadMock.mockResolvedValue({ id: 'u-1', filename: 'terms.tbx', size_bytes: 9, expires_at: '' })
    sendMock.mockResolvedValue(undefined)
    renderPanel()
    openPanel()

    fireEvent.change(screen.getByTestId('chat-attach-input'), {
      target: { files: [new File(['<martif/>'], 'terms.tbx')] },
    })
    await waitFor(() => expect(screen.getByTestId('chat-attachments')).toHaveTextContent('terms.tbx'))

    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'import these terms' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalled())
    expect(sendMock.mock.calls[0][0].message).toBe(
      'import these terms\n\n[Attached file: terms.tbx (upload_id: u-1)]',
    )
    expect(screen.queryByTestId('chat-attachments')).not.toBeInTheDocument()
  })

  it('files dropped on the panel are attached, and the message can go without typed text', async () => {
    uploadMock.mockImplementation(async f => ({ id: `u-${f.name}`, filename: f.name, size_bytes: 1, expires_at: '' }))
    sendMock.mockResolvedValue(undefined)
    renderPanel()
    openPanel()

    const dropped = [new File(['a'], 'one.docx'), new File(['b'], 'two.docx')]
    fireEvent.dragOver(screen.getByTestId('chat-panel'), { dataTransfer: { types: ['Files'], files: dropped } })
    expect(screen.getByTestId('file-drop-overlay')).toHaveTextContent('Drop files to attach')
    fireEvent.drop(screen.getByTestId('chat-panel'), { dataTransfer: { types: ['Files'], files: dropped } })
    await waitFor(() => expect(screen.getByTestId('chat-attachments')).toHaveTextContent('two.docx'))
    expect(screen.getByTestId('chat-attachments')).toHaveTextContent('one.docx')
    expect(screen.queryByTestId('file-drop-overlay')).not.toBeInTheDocument()

    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalled())
    expect(sendMock.mock.calls[0][0].message).toBe(
      '[Attached file: one.docx (upload_id: u-one.docx)]\n\n[Attached file: two.docx (upload_id: u-two.docx)]',
    )
  })

  // A vendor org has no import tools, and its assistant uploads are refused
  // unless they are a screenshot, so the panel offers no way to attach a file.
  it('a vendor org gets no attach button and no drop target', async () => {
    meMock.mockResolvedValue(VENDOR_ME)
    renderPanel()
    openPanel()
    expect(screen.getByTestId('chat-input')).toBeInTheDocument()
    await waitFor(() => expect(screen.queryByTestId('chat-attach')).not.toBeInTheDocument())

    const files = { dataTransfer: { types: ['Files'], files: [new File(['a'], 'terms.tbx')] } }
    // fireEvent returns true when no handler called preventDefault.
    expect(fireEvent.dragOver(screen.getByTestId('chat-panel'), files)).toBe(true)
    expect(screen.queryByTestId('file-drop-overlay')).not.toBeInTheDocument()
    expect(fireEvent.drop(screen.getByTestId('chat-panel'), files)).toBe(true)
    expect(uploadMock).not.toHaveBeenCalled()
  })

  it('a drag of something other than files is left to the browser', async () => {
    renderPanel()
    openPanel()
    const text = { dataTransfer: { types: ['text/plain'], files: [] } }
    // fireEvent returns false when the handler called preventDefault.
    expect(fireEvent.dragOver(screen.getByTestId('chat-panel'), text)).toBe(true)
    expect(screen.queryByTestId('file-drop-overlay')).not.toBeInTheDocument()
    expect(fireEvent.drop(screen.getByTestId('chat-panel'), text)).toBe(true)
    expect(uploadMock).not.toHaveBeenCalled()
  })

  // jsdom has no DragEvent, so relatedTarget is set on the event by hand.
  const leave = (el: HTMLElement, to: Element) => {
    const ev = createEvent.dragLeave(el)
    Object.defineProperty(ev, 'relatedTarget', { value: to })
    fireEvent(el, ev)
  }

  it('the drop view stays while files move over the panel and goes when they leave it', async () => {
    renderPanel()
    openPanel()
    const panel = screen.getByTestId('chat-panel')
    const files = { types: ['Files'], files: [new File(['a'], 'a.txt')] }
    fireEvent.dragOver(panel, { dataTransfer: files })
    leave(panel, screen.getByTestId('chat-messages'))
    expect(screen.getByTestId('file-drop-overlay')).toBeInTheDocument()
    leave(panel, document.body)
    expect(screen.queryByTestId('file-drop-overlay')).not.toBeInTheDocument()
  })

  it('an answer from a button goes during an upload, and the files wait for the next message', async () => {
    const pending: Array<() => void> = []
    uploadMock.mockImplementation(f => new Promise(res => pending.push(() => res({ id: `u-${f.name}`, filename: f.name, size_bytes: 1, expires_at: '' }))))
    sendMock.mockResolvedValue(undefined)
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-attach-input'), {
      target: { files: [new File(['a'], 'one.txt'), new File(['b'], 'two.txt')] },
    })
    await act(async () => pending.shift()!())
    await waitFor(() => expect(screen.getByTestId('chat-attachments')).toHaveTextContent('one.txt'))

    const starter = screen.getByTestId('chat-starter')
    const question = starter.textContent
    fireEvent.click(starter)
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(1))
    expect(sendMock.mock.calls[0][0].message).toBe(question)

    await act(async () => pending.shift()!())
    await waitFor(() => expect(screen.getByTestId('chat-attachments')).toHaveTextContent('two.txt'))
    expect(screen.getByTestId('chat-attachments')).toHaveTextContent('one.txt')
  })

  it('sending waits until every picked file is uploaded', async () => {
    const pending: Array<() => void> = []
    uploadMock.mockImplementation(f => new Promise(res => pending.push(() => res({ id: `u-${f.name}`, filename: f.name, size_bytes: 1, expires_at: '' }))))
    sendMock.mockResolvedValue(undefined)
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-attach-input'), {
      target: { files: [new File(['a'], 'one.txt'), new File(['b'], 'two.txt')] },
    })
    await act(async () => pending.shift()!())
    await waitFor(() => expect(screen.getByTestId('chat-attachments')).toHaveTextContent('one.txt'))

    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'add these' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    fireEvent.keyDown(screen.getByTestId('chat-input'), { key: 'Enter' })
    expect(sendMock).not.toHaveBeenCalled()
    await expectTooltip(screen.getByTestId('chat-send'), 'Wait until the files are uploaded')

    await act(async () => pending.shift()!())
    await waitFor(() => expect(screen.getByTestId('chat-attachments')).toHaveTextContent('two.txt'))
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(1))
    expect(sendMock.mock.calls[0][0].message).toBe(
      'add these\n\n[Attached file: one.txt (upload_id: u-one.txt)]\n\n[Attached file: two.txt (upload_id: u-two.txt)]',
    )
  })

  it('a screenshot the assistant asks for is taken, shown, and sent with the next message only after Send', async () => {
    uploadMock.mockResolvedValue({ id: 'shot-1', filename: 'screenshot.jpg', size_bytes: 4, expires_at: '' })
    sendMock.mockResolvedValue(undefined)
    askAfterSending('ask_screenshot', 'So the team sees the empty grid.', 'Could you add a screenshot?')

    const card = await screen.findByTestId('chat-ask-screenshot')
    expect(card).toHaveTextContent('So the team sees the empty grid.')
    await clickWhenReady('chat-screenshot-take')
    expect(await screen.findByTestId('chat-screenshot-preview')).toHaveAttribute('src', 'blob:shot')
    expect(uploadMock).not.toHaveBeenCalled()

    fireEvent.click(screen.getByTestId('chat-screenshot-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
    expect(sendMock.mock.calls[1][0]).toMatchObject({
      conversation_id: 9, message: 'Here is the screenshot.', screenshot_upload_id: 'shot-1',
    })
  })

  it('a screenshot whose message got no answer can be sent again, without a second upload', async () => {
    uploadMock.mockResolvedValue({ id: 'shot-1', filename: 'screenshot.jpg', size_bytes: 4, expires_at: '' })
    askAfterSending('ask_screenshot', 'To see it.')
    sendMock.mockImplementationOnce(async (_body, handlers) => {
      handlers.onError('The AI provider is rate-limiting requests — try again in a moment.')
    }).mockImplementation(async (_body, handlers) => handlers.onDone({ conversation_id: 9 }))
    await clickWhenReady('chat-screenshot-take')
    fireEvent.click(await screen.findByTestId('chat-screenshot-send'))
    await waitFor(() => expect(screen.getByTestId('chat-screenshot-send')).toHaveTextContent('Send again'))
    await clickWhenReady('chat-screenshot-send')
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(3))
    expect(sendMock.mock.calls[2][0].screenshot_upload_id).toBe('shot-1')
    expect(uploadMock).toHaveBeenCalledTimes(1)
    await waitFor(() => expect(screen.getByTestId('chat-ask-screenshot')).toHaveAttribute('data-state', 'sent'))
  })

  it('a newer ask replaces the older one: only the newest card takes a screenshot', async () => {
    askAfterSending('ask_screenshot', 'The list page.')
    await clickWhenReady('chat-screenshot-take')
    await screen.findByTestId('chat-screenshot-preview')
    // The user types instead of pressing Send, and the assistant asks again.
    sendMock.mockImplementationOnce(async (_body, handlers) => {
      handlers.onClientAction?.('ask_screenshot', { reason: 'The project page.' })
      handlers.onDone({ conversation_id: 9 })
    })
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'and one more' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    await waitFor(() => expect(screen.getAllByTestId('chat-ask-screenshot')).toHaveLength(2))
    const [older, newer] = screen.getAllByTestId('chat-ask-screenshot')
    const olderSend = within(older).getByTestId('chat-screenshot-send')
    await waitFor(() => expect(olderSend).toHaveAttribute('aria-disabled', 'true'))
    // A click that got through would start the upload before anything else.
    fireEvent.click(olderSend)
    expect(uploadMock).not.toHaveBeenCalled()
    await waitFor(() => expect(within(newer).getByTestId('chat-screenshot-take')).toBeEnabled())
    expect(within(newer).getByTestId('chat-screenshot-take')).not.toHaveAttribute('aria-disabled', 'true')
  })

  it('Try again after a cut sends the screenshot of the cut message again', async () => {
    uploadMock.mockResolvedValue({ id: 'shot-1', filename: 'screenshot.jpg', size_bytes: 4, expires_at: '' })
    askAfterSending('ask_screenshot', 'To see it.')
    sendMock.mockImplementationOnce(async (_body, handlers) => {
      handlers.onStart?.({ conversation_id: 9 })
      handlers.onError('connection to the assistant was interrupted — try again', { interrupted: true })
    }).mockImplementation(async (_body, handlers) => handlers.onDone({ conversation_id: 9 }))
    await clickWhenReady('chat-screenshot-take')
    fireEvent.click(await screen.findByTestId('chat-screenshot-send'))

    fireEvent.click(await screen.findByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(3))
    expect(sendMock.mock.calls[2][0]).toMatchObject({ conversation_id: 9, message: 'Try again', screenshot_upload_id: 'shot-1' })
  })

  it('a screenshot still being taken when the user skips is dropped', async () => {
    let finish: (f: File) => void = () => {}
    vi.mocked(capturePage).mockImplementationOnce(() => new Promise<File>(resolve => { finish = resolve }))
    sendMock.mockResolvedValue(undefined)
    askAfterSending('ask_screenshot', 'To see it.')
    await clickWhenReady('chat-screenshot-take')
    fireEvent.click(screen.getByTestId('chat-screenshot-skip'))
    await act(async () => finish(new File(['jpeg'], 'screenshot.jpg', { type: 'image/jpeg' })))
    expect(screen.getByTestId('chat-ask-screenshot')).toHaveAttribute('data-state', 'skipped')
    expect(screen.queryByTestId('chat-screenshot-preview')).toBeNull()
    expect(uploadMock).not.toHaveBeenCalled()
  })

  it('a screenshot that cannot be taken says so and can be tried again', async () => {
    const toastErrorMock = vi.spyOn(toast, 'error')
    vi.mocked(capturePage).mockRejectedValueOnce(new Event('error'))
    sendMock.mockResolvedValue(undefined)
    askAfterSending('ask_screenshot', 'To see it.')
    await clickWhenReady('chat-screenshot-take')
    await waitFor(() => expect(screen.getByTestId('chat-ask-screenshot')).toHaveAttribute('data-state', 'idle'))
    expect(toastErrorMock).toHaveBeenCalledWith('Could not take the screenshot: the browser could not render the page.')
    await clickWhenReady('chat-screenshot-take')
    expect(await screen.findByTestId('chat-screenshot-preview')).toBeInTheDocument()
    expect(screen.getByTestId('chat-ask-screenshot')).toHaveAttribute('data-state', 'review')
  })

  it('a screenshot that fails to upload stays for another try, and sends nothing', async () => {
    const toastErrorMock = vi.spyOn(toast, 'error')
    uploadMock.mockRejectedValueOnce(new ApiError(503, 'File storage is not available.'))
      .mockResolvedValueOnce({ id: 'shot-2', filename: 'screenshot.jpg', size_bytes: 4, expires_at: '' })
    sendMock.mockResolvedValue(undefined)
    askAfterSending('ask_screenshot', 'To see it.')
    await clickWhenReady('chat-screenshot-take')
    fireEvent.click(await screen.findByTestId('chat-screenshot-send'))
    await waitFor(() => expect(toastErrorMock).toHaveBeenCalledWith('File storage is not available.'))
    expect(screen.getByTestId('chat-ask-screenshot')).toHaveAttribute('data-state', 'review')
    expect(screen.getByTestId('chat-screenshot-send')).toHaveTextContent('Send')
    expect(screen.getByTestId('chat-screenshot-send')).not.toHaveTextContent('again')
    expect(sendMock).toHaveBeenCalledTimes(1)
    await clickWhenReady('chat-screenshot-send')
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
    expect(uploadMock).toHaveBeenCalledTimes(2)
    expect(sendMock.mock.calls[1][0].screenshot_upload_id).toBe('shot-2')
  })

  it('a taken screenshot the user skips is never uploaded', async () => {
    sendMock.mockResolvedValue(undefined)
    askAfterSending('ask_screenshot', 'To see it.')
    await clickWhenReady('chat-screenshot-take')
    await clickWhenReady('chat-screenshot-discard')
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
    expect(sendMock.mock.calls[1][0].message).toBe("I'll skip the screenshot.")
    expect(sendMock.mock.calls[1][0].screenshot_upload_id).toBeUndefined()
    expect(uploadMock).not.toHaveBeenCalled()
    expect(screen.getByTestId('chat-ask-screenshot')).toHaveAttribute('data-state', 'skipped')
  })

  it('a screenshot that fails after the user skipped stays skipped, without an error', async () => {
    const toastErrorMock = vi.spyOn(toast, 'error')
    let fail: (e: unknown) => void = () => {}
    vi.mocked(capturePage).mockImplementationOnce(() => new Promise<File>((_, reject) => { fail = reject }))
    sendMock.mockResolvedValue(undefined)
    askAfterSending('ask_screenshot', 'To see it.')
    await clickWhenReady('chat-screenshot-take')
    fireEvent.click(screen.getByTestId('chat-screenshot-skip'))
    await act(async () => fail(new Error('boom')))
    expect(screen.getByTestId('chat-ask-screenshot')).toHaveAttribute('data-state', 'skipped')
    expect(toastErrorMock).not.toHaveBeenCalled()
  })

  it('a skipped screenshot sends only the answer', async () => {
    sendMock.mockResolvedValue(undefined)
    askAfterSending('ask_screenshot', 'To see it.')
    await clickWhenReady('chat-screenshot-skip')
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
    expect(sendMock.mock.calls[1][0].message).toBe("I'll skip the screenshot.")
    expect(sendMock.mock.calls[1][0].screenshot_upload_id).toBeUndefined()
    expect(uploadMock).not.toHaveBeenCalled()
  })

  // The trail goes with a report to the support team, never in a message:
  // a list of the user's actions in time order never reaches a model.
  it('sends no part of the action trail with a message', async () => {
    clearActionTrail()
    recordTrail({ kind: 'click', target: 'Export settings 7f3a' })
    recordTrail({ kind: 'api', method: 'POST', path: '/api/projects/12/export', status: 500 })
    sendMock.mockResolvedValue(undefined)
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'the export fails' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(1))

    const body = JSON.stringify(sendMock.mock.calls[0][0])
    expect(actionTrail().length).toBeGreaterThanOrEqual(2)
    expect(body).toContain('the export fails')
    expect(body).not.toContain('Export settings 7f3a')
    expect(body).not.toContain('/api/projects/12/export')
    clearActionTrail()
  })

  it('a recording the assistant asks for tells it only that one is attached', async () => {
    sendMock.mockResolvedValue(undefined)
    askAfterSending('ask_repeat', 'So the team sees every step.', 'Could you do it once more?')

    await clickWhenReady('chat-repeat-start')
    expect(screen.getByTestId('chat-recording-banner')).toHaveTextContent('Do it again')
    await waitFor(() => expect(screen.getByTestId('chat-panel')).not.toBeVisible())
    const field = document.createElement('textarea')
    document.body.appendChild(field)
    field.value = 'the steps I typed'
    field.dispatchEvent(new Event('input', { bubbles: true }))

    fireEvent.click(screen.getByTestId('chat-recording-done'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
    expect(sendMock.mock.calls[1][0].message).toBe(
      'I repeated the steps. The recording is attached to the report for the support team.')
    expect(JSON.stringify(sendMock.mock.calls[1][0])).not.toContain('the steps I typed')
    expect(screen.getByTestId('chat-panel')).toBeVisible()
    expect(screen.queryByTestId('chat-recording-banner')).toBeNull()
    field.remove()
  })

  it('a new chat mid-recording stops it and sends nothing', async () => {
    sendMock.mockResolvedValue(undefined)
    askAfterSending('ask_repeat', 'Once more.')
    await clickWhenReady('chat-repeat-start')
    fireEvent.click(await screen.findByTestId('chat-launcher'))
    fireEvent.click(screen.getByTestId('chat-new'))
    await waitFor(() => expect(screen.queryByTestId('chat-recording-banner')).toBeNull())
    await new Promise(r => setTimeout(r, 0))
    expect(sendMock).toHaveBeenCalledTimes(1)
    expect(heldRecording()).toBeUndefined()
  })

  it("a new conversation drops the last one's recording", async () => {
    sendMock.mockResolvedValue(undefined)
    askAfterSending('ask_repeat', 'Once more.')
    await clickWhenReady('chat-repeat-start')
    fireEvent.click(screen.getByTestId('chat-recording-done'))
    await waitFor(() => expect(heldRecording()).toBeDefined())
    fireEvent.click(screen.getByTestId('chat-new'))
    expect(heldRecording()).toBeUndefined()
  })

  it('an organization with no projects is offered setup questions, and a click sends one', async () => {
    sendMock.mockResolvedValue(undefined)
    renderPanel()
    openPanel()
    fireEvent.click(await screen.findByRole('button', { name: 'Help me create my first project' }))
    await waitFor(() => expect(sendMock).toHaveBeenCalled())
    expect(sendMock.mock.calls[0][0].message).toBe('Help me create my first project')
    expect(projectsMock).toHaveBeenCalledWith({}, 0, 1)
  })

  it('an organization with projects is offered questions about its work', async () => {
    projectsMock.mockResolvedValue({ data: [{ id: 1 } as never], cursor: 0, has_more: false })
    renderPanel()
    openPanel()
    expect(await screen.findByRole('button', { name: 'What needs my attention today?' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Help me create my first project' })).not.toBeInTheDocument()
  })

  describe('playbook picker and quick replies', () => {
    const TOUR = [{ anchor: 'nav.projects', title: 'Projects', body: 'All work.' }]

    it('the header has no playbook menu: tours start from the Learn page', async () => {
      playbooksMock.mockResolvedValue([
        { name: 'demo-overview', title: 'Product overview demo', description: 'd', steps: TOUR, has_tour: true },
      ])
      renderPanel()
      openPanel()
      await screen.findByTestId('chat-new')
      expect(screen.queryByRole('button', { name: /demos and guides/i })).not.toBeInTheDocument()
    })

    it('a saved tour the assistant starts runs in the demo organization', async () => {
      const steps = [{ anchor: 'editor.segments', title: 'Segments', body: 'b', path: '/projects/4/jobs/9/edit' }]
      playbooksMock.mockResolvedValue([
        { name: 'demo-translate-a-document', title: 'Translate a document demo', description: 'd', steps, has_tour: true },
      ])
      sendMock.mockImplementation(async (_body, handlers) => {
        handlers.onClientAction?.('playbook_tour', { playbook: 'demo-translate-a-document' })
        handlers.onText('Starting the tour.')
        handlers.onDone({ conversation_id: 3 })
      })
      let assigned = ''
      const original = window.location
      Object.defineProperty(window, 'location', {
        configurable: true,
        value: { ...original, set href(v: string) { assigned = v }, get href() { return assigned } },
      })
      try {
        renderPanel()
        openPanel()
        fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'show me the editor' } })
        fireEvent.click(screen.getByTestId('chat-send'))
        await waitFor(() => expect(assigned).toBe('/tour/demo-translate-a-document/1'))
        // Its steps may point at the demo's own elements: never run here.
        expect(guideMock).not.toHaveBeenCalled()
      } finally {
        Object.defineProperty(window, 'location', { configurable: true, value: original })
      }
    })

    it('with a highlight showing, the replies go on its card, and come back when it is closed', async () => {
      attachMock.mockReturnValue(true)
      sendMock.mockImplementationOnce(async (_body, handlers) => {
        handlers.onClientAction?.('highlight', { anchor: 'editor.segments', caption: 'Here.' })
        handlers.onClientAction?.('suggest_replies', { replies: ['Next', 'End the demo'] })
        handlers.onDone({ conversation_id: 5 })
      })
      renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'guide me' } })
      fireEvent.click(screen.getByTestId('chat-send'))
      await waitFor(() => expect(attachMock).toHaveBeenCalled())
      expect(attachMock.mock.calls[0][0].labels).toEqual(['Next', 'End the demo'])
      expect(screen.queryByTestId('chat-replies')).not.toBeInTheDocument()

      // A pick from the card is sent as the next message.
      sendMock.mockResolvedValueOnce(undefined)
      act(() => attachMock.mock.calls[0][0].onPick('Next'))
      await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
      expect(sendMock.mock.calls[1][0].message).toBe('Next')
    })

    it('a card closed without a pick puts the replies above the input', async () => {
      attachMock.mockReturnValue(true)
      sendMock.mockImplementationOnce(async (_body, handlers) => {
        handlers.onClientAction?.('suggest_replies', { replies: ['Next'] })
        handlers.onDone({ conversation_id: 5 })
      })
      renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'guide me' } })
      fireEvent.click(screen.getByTestId('chat-send'))
      await waitFor(() => expect(attachMock).toHaveBeenCalled())
      act(() => attachMock.mock.calls[0][0].onDismiss())
      expect(await screen.findByTestId('chat-replies')).toHaveTextContent('Next')
    })

    it('reply buttons send the reply once, then disappear', async () => {
      sendMock.mockImplementationOnce(async (_body, handlers) => {
        handlers.onText('Step 1: open the editor.')
        handlers.onClientAction?.('suggest_replies', { replies: ['Next', 'Skip'] })
        handlers.onDone({ conversation_id: 5 })
      })
      renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'walk me through it' } })
      fireEvent.click(screen.getByTestId('chat-send'))
      await waitFor(() => expect(screen.getByTestId('chat-replies')).toBeInTheDocument())

      sendMock.mockResolvedValueOnce(undefined)
      fireEvent.click(screen.getByRole('button', { name: 'Next' }))
      await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
      expect(sendMock.mock.calls[1][0].message).toBe('Next')
      expect(screen.queryByTestId('chat-replies')).not.toBeInTheDocument()
    })
  })

  describe('model offer for an issue report', () => {
    const OFFER = [
      { id: 'claude-opus-5', label: 'Opus 5 (recommended)', reply: 'Use Opus 5' },
      { id: 'claude-default-not-listed', label: 'Keep Sonnet 5', reply: 'Keep Sonnet 5', keep: true },
    ]

    async function showOffer() {
      sendMock.mockImplementationOnce(async (_body, handlers) => {
        handlers.onText('A smarter model is better for filing a ticket.')
        handlers.onClientAction?.('suggest_models', { models: OFFER })
        handlers.onDone({ conversation_id: 5 })
      })
      renderPanel()
      openPanel()
      await waitFor(() => expect(screen.getByTestId('chat-model-picker').textContent).toContain('Sonnet 5'))
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'the export is broken' } })
      fireEvent.click(screen.getByTestId('chat-send'))
      return within(await screen.findByTestId('chat-replies'))
    }

    it('a model button switches the chat to that model and sends the choice on it', async () => {
      const buttons = await showOffer()
      sendMock.mockResolvedValue(undefined)
      fireEvent.click(buttons.getByRole('button', { name: 'Opus 5 (recommended)' }))
      await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
      expect(sendMock.mock.calls[1][0]).toMatchObject({ message: 'Use Opus 5', model: 'claude-opus-5' })
      expect(screen.queryByTestId('chat-replies')).not.toBeInTheDocument()
      await waitFor(() => expect(screen.getByTestId('chat-model-picker').textContent).toContain('Opus 5'))
      expect(localStorage.getItem('openloc-chat-model')).toBe('claude-opus-5')

      // The chat stays on it.
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'it happens in every job' } })
      fireEvent.click(screen.getByTestId('chat-send'))
      await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(3))
      expect(sendMock.mock.calls[2][0].model).toBe('claude-opus-5')
    })

    it('Keep sends the choice on the current model, with no model of its own', async () => {
      const buttons = await showOffer()
      sendMock.mockResolvedValue(undefined)
      fireEvent.click(buttons.getByRole('button', { name: 'Keep Sonnet 5' }))
      await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
      expect(sendMock.mock.calls[1][0].message).toBe('Keep Sonnet 5')
      // Nobody picked a model, so none goes and the server runs its default:
      // never the option's id, which the list may not hold.
      expect(sendMock.mock.calls[1][0].model).toBeUndefined()
      expect(screen.queryByTestId('chat-replies')).not.toBeInTheDocument()
      expect(screen.getByTestId('chat-model-picker').textContent).toContain('Sonnet 5')
    })
  })

  describe('history survives a page refresh', () => {
    const SAVED = [
      { id: 1, conversation_id: 42, role: 'user' as const, content: 'how many jobs?', tool_calls: null, created_at: '' },
      {
        id: 2,
        conversation_id: 42,
        role: 'assistant' as const,
        content: 'You have 3 jobs.',
        tool_calls: [{ name: 'openloc_list_jobs', ok: true }],
        created_at: '',
      },
    ]

    async function chatOnce() {
      sendMock.mockImplementation(async (_body, handlers) => {
        handlers.onText('You have 3 jobs.')
        handlers.onDone({ conversation_id: 42 })
      })
      const first = renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'how many jobs?' } })
      fireEvent.click(screen.getByTestId('chat-send'))
      await waitFor(() => expect(screen.getByText('You have 3 jobs.')).toBeInTheDocument())
      first.unmount()
    }

    it('reopens the last conversation with its messages and continues the thread', async () => {
      await chatOnce()
      messagesMock.mockResolvedValue(SAVED)

      renderPanel() // a fresh mount is what a refresh gives the panel
      openPanel()
      await waitFor(() => expect(screen.getByText('You have 3 jobs.')).toBeInTheDocument())
      expect(messagesMock).toHaveBeenCalledWith(42)
      expect(screen.getByText('how many jobs?')).toBeInTheDocument()
      expect(screen.getByTestId('chat-tool-chip')).toHaveTextContent('list_jobs')

      sendMock.mockReset()
      sendMock.mockResolvedValue(undefined)
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'and overdue?' } })
      fireEvent.click(screen.getByTestId('chat-send'))
      await waitFor(() => expect(sendMock).toHaveBeenCalled())
      expect(sendMock.mock.calls[0][0]).toMatchObject({ conversation_id: 42 })
    })

    it('a saved message keeps its line breaks', async () => {
      await chatOnce()
      messagesMock.mockResolvedValue([{ ...SAVED[0], content: 'first line\nsecond line' }, SAVED[1]])

      renderPanel()
      openPanel()
      await waitFor(() => expect(screen.getByText('You have 3 jobs.')).toBeInTheDocument())
      const bubble = screen.getByTestId('chat-user-message')
      expect(bubble.textContent).toBe('first line\nsecond line')
      expect(bubble).toHaveClass('whitespace-pre-wrap')
    })

    it('a conversation that no longer exists falls back to an empty panel', async () => {
      await chatOnce()
      messagesMock.mockRejectedValue(new ApiError(404, 'conversation not found', {}))

      renderPanel()
      openPanel()
      await waitFor(() => expect(messagesMock).toHaveBeenCalled())
      expect(await screen.findByText(/Ask about your projects/)).toBeInTheDocument()

      sendMock.mockReset()
      sendMock.mockResolvedValue(undefined)
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'hi' } })
      fireEvent.click(screen.getByTestId('chat-send'))
      await waitFor(() => expect(sendMock).toHaveBeenCalled())
      expect(sendMock.mock.calls[0][0].conversation_id).toBeUndefined()
    })

    it('new conversation forgets the saved one', async () => {
      await chatOnce()
      messagesMock.mockResolvedValue(SAVED)
      const second = renderPanel()
      openPanel()
      await waitFor(() => expect(screen.getByText('You have 3 jobs.')).toBeInTheDocument())
      fireEvent.click(screen.getByTestId('chat-new'))
      second.unmount()
      messagesMock.mockClear()

      renderPanel()
      openPanel()
      expect(await screen.findByText(/Ask about your projects/)).toBeInTheDocument()
      expect(messagesMock).not.toHaveBeenCalled()
    })

    it('the history menu lists past conversations and opens one', async () => {
      conversationsMock.mockResolvedValue([
        { id: 42, title: 'how many jobs?', created_at: '', updated_at: '2026-09-24T10:00:00Z' },
        { id: 17, title: 'overdue work', created_at: '', updated_at: '2026-09-23T10:00:00Z' },
      ])
      messagesMock.mockResolvedValue([
        { id: 9, conversation_id: 17, role: 'assistant', content: 'Two jobs are overdue.', tool_calls: null, created_at: '' },
      ])
      renderPanel()
      openPanel()
      const trigger = screen.getByTestId('chat-history')
      expect(trigger).toHaveAccessibleName('Chat history')
      fireEvent.click(trigger)
      fireEvent.click(await menuItem('chat-history-17'))
      await waitFor(() => expect(screen.getByText('Two jobs are overdue.')).toBeInTheDocument())
      expect(messagesMock).toHaveBeenCalledWith(17)
    })

    it.each([
      ['puts its words before what was typed', 'the export is slow', 'My feedback for the support team: the export is slow'],
      ['leaves a message that already starts with its words', 'My feedback for the support team: slow', 'My feedback for the support team: slow'],
    ])('Give feedback in the history menu %s', async (_name, typed, want) => {
      vi.mocked(getAppConfig).mockResolvedValueOnce(WITH_REPORTS)
      renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: typed } })
      fireEvent.click(screen.getByTestId('chat-history'))
      fireEvent.click(await menuItem('chat-menu-give-feedback'))
      expect(screen.getByTestId('chat-input')).toHaveValue(want)
      expect(sendMock).not.toHaveBeenCalled()
    })

    it('the history menu has no Give feedback without a key', async () => {
      vi.mocked(getAppConfig).mockResolvedValueOnce(WITH_REPORTS)
      conversationsMock.mockResolvedValue([])
      modelsMock.mockResolvedValue([])
      readyMock.mockResolvedValue(assistantStatus(false))
      renderPanel()
      openPanel()
      await screen.findByText(/You haven't added an AI key/)
      fireEvent.click(screen.getByTestId('chat-history'))
      await screen.findByText('No earlier conversations')
      expect(screen.queryByTestId('chat-menu-give-feedback')).toBeNull()
    })

    it('the history menu has no Give feedback where the server takes no reports', async () => {
      conversationsMock.mockResolvedValue([])
      renderPanel()
      openPanel()
      fireEvent.click(screen.getByTestId('chat-history'))
      await screen.findByText('No earlier conversations')
      expect(screen.queryByTestId('chat-menu-give-feedback')).toBeNull()
    })

    describe('deleting a conversation from the history menu', () => {
      const HISTORY = [
        { id: 42, title: 'how many jobs?', created_at: '', updated_at: '2026-09-24T10:00:00Z' },
        { id: 17, title: 'overdue work', created_at: '', updated_at: '2026-09-23T10:00:00Z' },
      ]

      async function clickDelete(id: number) {
        fireEvent.click(screen.getByTestId('chat-history'))
        const trash = await menuItem(`chat-history-delete-${id}`)
        expect(trash).toHaveAccessibleName(`Delete conversation ${HISTORY.find(c => c.id === id)!.title}`)
        fireEvent.click(trash)
      }

      it('its rows leave no trace in the recent actions: a title is what the user typed', async () => {
        conversationsMock.mockResolvedValue(HISTORY)
        renderPanel()
        openPanel()
        fireEvent.click(screen.getByTestId('chat-history'))
        expect(clickTarget(await menuItem('chat-history-17'))).toBeUndefined()
        expect(clickTarget(await menuItem('chat-history-delete-17'))).toBeUndefined()
      })

      it('asks first, then deletes and drops it from the list', async () => {
        conversationsMock.mockResolvedValue(HISTORY)
        deleteConversationMock.mockResolvedValue(undefined)
        renderPanel()
        openPanel()
        await clickDelete(17)
        expect(await screen.findByText('Delete "overdue work"?')).toBeInTheDocument()
        expect(deleteConversationMock).not.toHaveBeenCalled()

        conversationsMock.mockResolvedValue([HISTORY[0]])
        fireEvent.click(screen.getByTestId('chat-history-delete-confirm'))
        await waitFor(() => expect(deleteConversationMock).toHaveBeenCalledWith(17))
        fireEvent.click(screen.getByTestId('chat-history'))
        expect(await menuItem('chat-history-42')).toBeInTheDocument()
        expect(screen.queryByTestId('chat-history-17')).not.toBeInTheDocument()
      })

      it('Cancel deletes nothing', async () => {
        conversationsMock.mockResolvedValue(HISTORY)
        renderPanel()
        openPanel()
        await clickDelete(17)
        fireEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
        await waitFor(() => expect(screen.queryByText('Delete "overdue work"?')).not.toBeInTheDocument())
        expect(deleteConversationMock).not.toHaveBeenCalled()
      })

      it('deleting the open conversation leaves it, like New chat', async () => {
        conversationsMock.mockResolvedValue(HISTORY)
        deleteConversationMock.mockResolvedValue(undefined)
        messagesMock.mockResolvedValue([
          { id: 9, conversation_id: 17, role: 'assistant', content: 'Two jobs are overdue.', tool_calls: null, created_at: '' },
        ])
        renderPanel()
        openPanel()
        fireEvent.click(screen.getByTestId('chat-history'))
        fireEvent.click(await menuItem('chat-history-17'))
        await waitFor(() => expect(screen.getByText('Two jobs are overdue.')).toBeInTheDocument())

        await clickDelete(17)
        fireEvent.click(await screen.findByTestId('chat-history-delete-confirm'))
        await waitFor(() => expect(screen.queryByText('Two jobs are overdue.')).not.toBeInTheDocument())
        expect(screen.getByText(/Ask about your projects/)).toBeInTheDocument()
      })

      it('deleting another conversation keeps the open one', async () => {
        conversationsMock.mockResolvedValue(HISTORY)
        deleteConversationMock.mockResolvedValue(undefined)
        messagesMock.mockResolvedValue([
          { id: 9, conversation_id: 17, role: 'assistant', content: 'Two jobs are overdue.', tool_calls: null, created_at: '' },
        ])
        renderPanel()
        openPanel()
        fireEvent.click(screen.getByTestId('chat-history'))
        fireEvent.click(await menuItem('chat-history-17'))
        await waitFor(() => expect(screen.getByText('Two jobs are overdue.')).toBeInTheDocument())

        await clickDelete(42)
        const listCalls = conversationsMock.mock.calls.length
        fireEvent.click(await screen.findByTestId('chat-history-delete-confirm'))
        await waitFor(() => expect(deleteConversationMock).toHaveBeenCalledWith(42))
        // The list refetch comes from the delete's onSuccess, which is also
        // where the panel decides whether to leave the open conversation.
        await waitFor(() => expect(conversationsMock.mock.calls.length).toBeGreaterThan(listCalls))
        expect(screen.getByText('Two jobs are overdue.')).toBeInTheDocument()
      })
    })
  })

  describe('UI guide', () => {
    function streamAction(action: string, payload: Record<string, unknown>) {
      sendMock.mockImplementation(async (_body, handlers) => {
        handlers.onClientAction?.(action, payload)
        handlers.onText('Here it is.')
        handlers.onDone({ conversation_id: 3 })
      })
      renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'where?' } })
      fireEvent.click(screen.getByTestId('chat-send'))
    }

    it('sends the on-screen anchors with the message', async () => {
      streamAction('noop', {})
      await waitFor(() => expect(sendMock).toHaveBeenCalled())
      expect(sendMock.mock.calls[0][0]).toMatchObject({ visible_anchors: ['projects.new', 'nav.tasks'] })
    })

    it('highlight runs a one-step guide with the caption, keeping the panel open', async () => {
      streamAction('highlight', { anchor: 'projects.new', caption: 'Start here.', path: '/projects' })
      await waitFor(() => expect(guideMock).toHaveBeenCalled())
      expect(guideMock.mock.calls[0][0]).toEqual([{ path: '/projects', anchor: 'projects.new', body: 'Start here.' }])
      expect(screen.getByTestId('chat-panel')).toBeVisible()
    })

    it('tour runs every step and minimizes the panel out of the way', async () => {
      streamAction('tour', {
        steps: [
          { anchor: 'nav.projects', title: 'Projects', body: 'All work.' },
          { anchor: 'tms.new', title: 'Memories', body: 'TMs.', path: '/memories' },
        ],
      })
      await waitFor(() => expect(guideMock).toHaveBeenCalled())
      expect(guideMock.mock.calls[0][0]).toHaveLength(2)
      expect(guideMock.mock.calls[0][0][1]).toMatchObject({ anchor: 'tms.new', path: '/memories' })
      await waitFor(() => expect(screen.getByTestId('chat-launcher')).toBeInTheDocument())
    })

    it('drops origin-shaped step paths', async () => {
      streamAction('highlight', { anchor: 'projects.new', caption: 'x', path: '//evil.example/x' })
      await waitFor(() => expect(guideMock).toHaveBeenCalled())
      expect(guideMock.mock.calls[0][0][0].path).toBeUndefined()
    })
  })

  it('renders an inline chart on a render_chart client_action', async () => {
    sendMock.mockImplementation(async (_body, handlers) => {
      handlers.onToolStart('openloc_query_metrics')
      handlers.onToolEnd('openloc_query_metrics', true, false)
      handlers.onClientAction?.('render_chart', {
        chart: {
          title: 'MT usage (de)',
          type: 'bar',
          x_key: 'mt_engine',
          series: ['words'],
          data: [
            { mt_engine: 'DeepL', words: 120 },
            { mt_engine: 'Claude', words: 80 },
          ],
        },
      })
      handlers.onText('DeepL leads with 120 words.')
      handlers.onDone({ conversation_id: 9 })
    })
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'chart mt usage' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    await waitFor(() => expect(screen.getByText('DeepL leads with 120 words.')).toBeInTheDocument())
    // The chart block mounted inside the assistant message with its title.
    // (recharts' ResponsiveContainer measures 0x0 in jsdom, so the svg body is
    // e2e's problem — what's pinned here is the client_action → state → mount
    // plumbing that INC-class regressions would break.)
    expect(screen.getByTestId('chat-chart')).toBeInTheDocument()
    expect(screen.getByText('MT usage (de)')).toBeInTheDocument()
  })

  it('refuses origin-shaped client_action paths (defense-in-depth)', async () => {
    sendMock.mockImplementation(async (_body, handlers) => {
      handlers.onClientAction?.('navigate', { path: '//evil.example/phish' })
      handlers.onText('done')
      handlers.onDone({ conversation_id: 1 })
    })
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/tasks']}>
          <Routes>
            <Route path="*" element={<LocationProbe />} />
          </Routes>
          <ChatPanel />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'q' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(screen.getByText('done')).toBeInTheDocument())
    expect(screen.getByTestId('location-probe').textContent).toBe('/tasks')
  })

  it('mode picker: defaults read-only, switching to write flags the send and the picker', async () => {
    sendMock.mockImplementation(async (_body, handlers) => {
      handlers.onText('ok')
      handlers.onDone({ conversation_id: 1 })
    })
    renderPanel()
    openPanel()

    // Default: read-only — no flag on the wire.
    expect(screen.getByTestId('chat-mode-picker')).toHaveTextContent('Read-only')
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'q1' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(1))
    expect(sendMock.mock.calls[0][0].allow_writes).toBeUndefined()

    // Switch to write: the picker turns, the flag rides the send, the choice persists.
    fireEvent.click(screen.getByTestId('chat-mode-picker'))
    fireEvent.click(await menuItem('chat-mode-write'))
    expect(screen.getByTestId('chat-mode-picker')).toHaveTextContent('Allow write')

    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'q2' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
    expect(sendMock.mock.calls[1][0].allow_writes).toBe(true)
    expect(localStorage.getItem('openloc-chat-mode')).toBe('write')

    // And back to read-only.
    fireEvent.click(screen.getByTestId('chat-mode-picker'))
    fireEvent.click(await menuItem('chat-mode-read'))
    expect(screen.getByTestId('chat-mode-picker')).toHaveTextContent('Read-only')
    expect(localStorage.getItem('openloc-chat-mode')).toBe('read')
  })

  it("the title bar starts with the current provider's logo, before the title", async () => {
    // Not Claude, the fallback provider, so a fixed logo cannot pass.
    modelsMock.mockResolvedValue([
      { provider: 'openai', id: 'gpt-5', label: 'GPT-5', connected: true, selectable: true, default: true },
    ])
    renderPanel()
    openPanel()
    await waitFor(() => expect(screen.getByTestId('chat-model-picker').textContent).toContain('GPT-5'))
    const header = screen.getByRole('heading', { name: 'AI assistant' }).parentElement!
    const logo = header.firstElementChild!
    expect(logo.querySelector('img')).toHaveAttribute('src', '/api/ai/extensions/openai/icon')
  })

  it('launcher shows the current provider logo while minimized', async () => {
    renderPanel()
    openPanel()
    await waitFor(() => expect(screen.getByTestId('chat-model-picker').textContent).toContain('Sonnet 5'))

    fireEvent.click(screen.getByTestId('chat-minimize'))
    const launcher = screen.getByTestId('chat-launcher')
    expect(launcher).toHaveAttribute('data-provider', 'claude')
    // The provider's icon, from its integration.
    expect(launcher.querySelector('img')).toHaveAttribute('src', '/api/ai/extensions/claude/icon')
    expect(within(launcher).queryByTestId('assistant-stars')).toBeNull()
    // The logo fills the round button, not a small square inside it.
    expect(within(launcher).getByTestId('integration-icon-claude')).toHaveClass('size-full', 'rounded-full')
    expect(launcher).toHaveClass('cursor-pointer')
  })

  it('launcher shows the blue stars when no provider is connected', async () => {
    modelsMock.mockResolvedValue(MODELS.map(m => ({ ...m, connected: false, selectable: false })))
    readyMock.mockResolvedValue(assistantStatus(false))
    renderPanel()
    await waitFor(() => expect(modelsMock).toHaveBeenCalled())
    const launcher = screen.getByTestId('chat-launcher')
    await waitFor(() => expect(within(launcher).getByTestId('assistant-stars')).toHaveClass('text-blue-500'))
    expect(launcher.querySelector('img')).toBeNull()
  })

  it('shows the blue stars, not a provider icon, in the window when no provider is connected', async () => {
    modelsMock.mockResolvedValue(MODELS.map(m => ({ ...m, connected: false, selectable: false })))
    readyMock.mockResolvedValue(assistantStatus(false))
    renderPanel()
    openPanel()
    await waitFor(() => expect(modelsMock).toHaveBeenCalled())
    await waitFor(() => expect(screen.getAllByTestId('assistant-stars')).toHaveLength(2))
    expect(document.querySelector('img[src^="/api/ai/extensions/"]')).toBeNull()
  })

  it('shows the provider icon in the window when a provider is connected', async () => {
    renderPanel()
    openPanel()
    await waitFor(() => expect(screen.getByTestId('chat-model-picker').textContent).toContain('Sonnet 5'))
    expect(screen.queryByTestId('assistant-stars')).toBeNull()
    expect(document.querySelector('img[src="/api/ai/extensions/claude/icon"]')).not.toBeNull()
  })

  it('model picker: says no key is added when no provider has one', async () => {
    modelsMock.mockResolvedValue([])
    readyMock.mockResolvedValue(assistantStatus(false))
    renderPanel()
    openPanel()
    await waitFor(() => expect(readyMock).toHaveBeenCalled())
    await expectTooltip(screen.getByTestId('chat-model-picker'), 'No key added')
  })

  it('model picker: a key that lists no models says there is no model to choose', async () => {
    modelsMock.mockResolvedValue(MODELS.map(m => ({ ...m, connected: false, selectable: false })))
    renderPanel()
    openPanel()
    await waitFor(() => expect(modelsMock).toHaveBeenCalled())
    await expectTooltip(screen.getByTestId('chat-model-picker'), 'No model to choose')
  })

  // The dropdown has three ways to hold no rows, and each has to say which one
  // it is. An unexplained empty menu is the exact debugging cost the model
  // catalog set out to remove, so the reason has to reach
  // the surface a user is actually looking at.
  it('model picker: says it is loading before the first response arrives', async () => {
    // Never resolves, which is the state between app mount and the first
    // /api/chat/models response — the window a user can open the picker in.
    modelsMock.mockReturnValue(new Promise(() => {}))
    renderPanel()
    openPanel()
    fireEvent.click(await screen.findByTestId('chat-model-picker'))
    expect(await menuText('Loading models…')).toBeInTheDocument()
  })

  it('model picker: a key that lists no models says so', async () => {
    modelsMock.mockResolvedValue([])
    renderPanel()
    openPanel()
    await waitFor(() => expect(readyMock).toHaveBeenCalled())
    fireEvent.click(await screen.findByTestId('chat-model-picker'))
    expect(await menuText('No models')).toBeInTheDocument()
  })

  it('model picker: adding a key from the menu closes the chat', async () => {
    readyMock.mockResolvedValue(assistantStatus(false))
    modelsMock.mockResolvedValue([])
    renderPanel()
    openPanel()
    fireEvent.click(await screen.findByTestId('chat-model-picker'))
    fireEvent.click(await screen.findByTestId('chat-add-key-openai'))
    await waitFor(() => expect(screen.queryByTestId('chat-input')).not.toBeInTheDocument())
  })

  it('a message filled in and sent does not come back when the chat was closed and opens again', async () => {
    readyMock.mockResolvedValue(assistantStatus(true, ['claude']))
    sendMock.mockImplementation(async (_body, handlers) => handlers.onDone({ conversation_id: 9 }))
    renderPanel()
    act(() => openChatWithPrompt('My feedback for the support team: slow'))
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(1))

    fireEvent.click(await screen.findByTestId('chat-model-picker'))
    fireEvent.click(await menuItem('chat-add-key-openai'))
    await waitFor(() => expect(screen.queryByTestId('chat-panel')).toBeNull())
    openPanel()
    expect(screen.getByTestId('chat-input')).toHaveValue('')
  })

  it('model picker: a failed load says so instead of opening blank', async () => {
    modelsMock.mockRejectedValue(new Error('network is down'))
    renderPanel()
    openPanel()
    const picker = await screen.findByTestId('chat-model-picker')
    fireEvent.click(picker)
    expect(await menuText("Couldn't load models")).toBeInTheDocument()
  })

  it('close hides the panel but preserves history and thread; New chat starts a fresh one', async () => {
    sendMock.mockImplementation(async (_body, handlers) => {
      handlers.onText('the answer')
      handlers.onDone({ conversation_id: 7 })
    })
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'my question' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(screen.getByText('the answer')).toBeInTheDocument())

    // Minimize: panel visually gone, launcher back, nothing unmounted.
    fireEvent.click(screen.getByTestId('chat-minimize'))
    expect(screen.getByTestId('chat-panel')).not.toBeVisible()
    expect(screen.getByTestId('chat-launcher')).toBeInTheDocument()

    // Reopen: SAME history, and the next send continues the SAME conversation.
    openPanel()
    expect(screen.getByTestId('chat-panel')).toBeVisible()
    expect(screen.getByText('the answer')).toBeInTheDocument()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'follow-up' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(2))
    expect(sendMock.mock.calls[1][0].conversation_id).toBe(7)

    // New chat: the next send starts a fresh conversation.
    fireEvent.click(screen.getByTestId('chat-new'))
    expect(screen.queryByText('the answer')).not.toBeInTheDocument()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'new thread' } })
    fireEvent.click(screen.getByTestId('chat-send'))
    await waitFor(() => expect(sendMock).toHaveBeenCalledTimes(3))
    expect(sendMock.mock.calls[2][0].conversation_id).toBeUndefined()
  })

  it('closing mid-stream does NOT abort the running turn', async () => {
    let sawAbort = false
    let finish!: () => void
    sendMock.mockImplementation((_body, handlers, signal) => {
      signal?.addEventListener('abort', () => { sawAbort = true })
      return new Promise<void>(resolve => {
        finish = () => {
          handlers.onText('late answer')
          handlers.onDone({ conversation_id: 1 })
          resolve()
        }
      })
    })
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'slow q' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    fireEvent.click(screen.getByTestId('chat-minimize'))
    expect(sawAbort).toBe(false)

    // The answer lands while minimized and is there on reopen.
    finish()
    openPanel()
    await waitFor(() => expect(screen.getByText('late answer')).toBeInTheDocument())
  })

  it('shows a working indicator while a turn is in flight, with elapsed after 5s', async () => {
    vi.useFakeTimers()
    try {
      let finish!: () => void
      sendMock.mockImplementation((_body, handlers) => {
        // Keep the watchdog fed so only the indicator is under test here.
        const ping = setInterval(() => handlers.onAlive?.(), 1000)
        return new Promise<void>(resolve => {
          finish = () => {
            clearInterval(ping)
            handlers.onText('done!')
            handlers.onDone({ conversation_id: 1 })
            resolve()
          }
        })
      })
      renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'long question' } })
      fireEvent.click(screen.getByTestId('chat-send'))

      // Indicator appears immediately; elapsed counter only after 5s.
      await vi.advanceTimersByTimeAsync(1000)
      expect(screen.getByTestId('chat-working')).toBeInTheDocument()
      expect(screen.queryByTestId('chat-elapsed')).not.toBeInTheDocument()

      await vi.advanceTimersByTimeAsync(6000)
      expect(screen.getByTestId('chat-elapsed').textContent).toMatch(/^[67]s$/)

      finish()
      await vi.advanceTimersByTimeAsync(0)
      expect(screen.queryByTestId('chat-working')).not.toBeInTheDocument()
      expect(screen.getByText('done!')).toBeInTheDocument()
    } finally {
      vi.useRealTimers()
    }
  })

  it('watchdog: a stream silent past the stall timeout aborts with an explicit error', async () => {
    vi.useFakeTimers()
    try {
      let aborted = false
      sendMock.mockImplementation((_body, _handlers, signal) => {
        // A stream that never yields another byte: no onAlive, never resolves
        // on its own — exactly what an LB-cut connection looks like.
        return new Promise<void>((_resolve, reject) => {
          signal?.addEventListener('abort', () => {
            aborted = true
            reject(new DOMException('aborted', 'AbortError'))
          })
        })
      })
      renderPanel()
      openPanel()
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'q' } })
      fireEvent.click(screen.getByTestId('chat-send'))

      await vi.advanceTimersByTimeAsync(61_000)
      expect(aborted).toBe(true)
      expect(screen.getByTestId('chat-error').textContent).toContain('went quiet')
      expect(within(screen.getByTestId('chat-replies')).getByRole('button', { name: 'Try again' })).toBeInTheDocument()
      // The panel is usable again — not stuck in streaming state.
      expect(screen.queryByTestId('chat-stop')).not.toBeInTheDocument()
    } finally {
      vi.useRealTimers()
    }
  })

  it('resizes by dragging the top-left handle and persists the size', () => {
    const view = renderPanel()
    openPanel()
    const panel = screen.getByTestId('chat-panel')
    const handle = screen.getByTestId('chat-resize-handle')

    // Defaults applied as inline styles so drag math has a baseline.
    expect(panel.style.width).toBe('400px')
    expect(panel.style.height).toBe('560px')

    // Panel is anchored bottom-right: dragging the handle LEFT and UP grows it.
    fireEvent.pointerDown(handle, { clientX: 500, clientY: 300 })
    fireEvent.pointerMove(window, { clientX: 400, clientY: 200 })
    fireEvent.pointerUp(window)

    expect(panel.style.width).toBe('500px')
    expect(panel.style.height).toBe('660px')

    // Size survives a page reload via localStorage.
    view.unmount()
    renderPanel()
    openPanel()
    const reopened = screen.getByTestId('chat-panel')
    expect(reopened.style.width).toBe('500px')
    expect(reopened.style.height).toBe('660px')
  })

  it('enlarges to double the default size and shrinks back', () => {
    // The inline size is 800x1120 on any window; the panel's max-w/max-h
    // classes (not loaded in jsdom) fit it to the window.
    const view = renderPanel()
    openPanel()
    const panel = screen.getByTestId('chat-panel')
    const button = screen.getByTestId('chat-enlarge')
    expect(button).toHaveAccessibleName('Expand')

    fireEvent.click(button)
    expect(panel.style.width).toBe('800px')
    expect(panel.style.height).toBe('1120px')
    expect(button).toHaveAccessibleName('Restore size')

    // The enlarged size survives a page reload.
    view.unmount()
    renderPanel()
    openPanel()
    expect(screen.getByTestId('chat-panel').style.width).toBe('800px')

    fireEvent.click(screen.getByTestId('chat-enlarge'))
    const shrunk = screen.getByTestId('chat-panel')
    expect(shrunk.style.width).toBe('400px')
    expect(shrunk.style.height).toBe('560px')
    expect(screen.getByTestId('chat-enlarge')).toHaveAccessibleName('Expand')
  })

  it('shows Restore size for an enlarged size saved on a taller window', () => {
    localStorage.setItem('openloc-chat-panel-size', JSON.stringify({ w: 800, h: 1120 }))
    renderPanel()
    openPanel()
    expect(screen.getByTestId('chat-enlarge')).toHaveAccessibleName('Restore size')
  })

  it('drags an enlarged panel from the size it shows', () => {
    // The enlarged height (1120) is taller than jsdom's window allows, so the
    // panel shows innerHeight - 96. Dragging down 100 shrinks from there.
    renderPanel()
    openPanel()
    fireEvent.click(screen.getByTestId('chat-enlarge'))
    fireEvent.pointerDown(screen.getByTestId('chat-resize-handle'), { clientX: 500, clientY: 300 })
    fireEvent.pointerMove(window, { clientX: 500, clientY: 400 })
    fireEvent.pointerUp(window)
    expect(screen.getByTestId('chat-panel').style.height).toBe(`${window.innerHeight - 96 - 100}px`)
  })

  it('enlarges a dragged panel instead of shrinking it', () => {
    renderPanel()
    openPanel()
    fireEvent.pointerDown(screen.getByTestId('chat-resize-handle'), { clientX: 500, clientY: 300 })
    fireEvent.pointerMove(window, { clientX: 400, clientY: 200 })
    fireEvent.pointerUp(window)

    fireEvent.click(screen.getByTestId('chat-enlarge'))
    expect(screen.getByTestId('chat-panel').style.width).toBe('800px')
  })

  it('clamps resize to the minimum size', () => {
    renderPanel()
    openPanel()
    const handle = screen.getByTestId('chat-resize-handle')

    // Drag hard right/down — shrinking far past the minimum.
    fireEvent.pointerDown(handle, { clientX: 100, clientY: 100 })
    fireEvent.pointerMove(window, { clientX: 900, clientY: 900 })
    fireEvent.pointerUp(window)

    const panel = screen.getByTestId('chat-panel')
    expect(panel.style.width).toBe('320px')
    expect(panel.style.height).toBe('400px')
  })

  it('renders GFM tables as real <table> elements', async () => {
    // The model answers list-y questions with GFM tables. Without remark-gfm,
    // react-markdown treats the pipes as paragraph text and the newlines
    // collapse into an unreadable single line — the exact prod symptom.
    const table = '| Project | Deadline |\n|---|---|\n| Alpha | 2026-08-03 |\n| Bravo | 2026-08-10 |'
    sendMock.mockImplementation(async (_body, handlers) => {
      handlers.onText(table)
      handlers.onDone({ conversation_id: 1 })
    })
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'overdue?' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    await waitFor(() => {
      const messages = screen.getByTestId('chat-messages')
      expect(messages.querySelector('table')).not.toBeNull()
    })
    const messages = screen.getByTestId('chat-messages')
    expect(messages.querySelectorAll('th')).toHaveLength(2)
    expect(messages.querySelectorAll('td')).toHaveLength(4)
    // And the raw pipe syntax must NOT be visible as text.
    expect(messages.textContent).not.toContain('|---|')
  })

  it('collapses consecutive identical tool chips into one ×N chip', async () => {
    sendMock.mockImplementation(async (_body, handlers) => {
      handlers.onToolStart('openloc_list_projects')
      handlers.onToolEnd('openloc_list_projects', true, false)
      for (let i = 0; i < 39; i++) {
        handlers.onToolStart('openloc_get_project')
        handlers.onToolEnd('openloc_get_project', true, false)
      }
      handlers.onText('done')
      handlers.onDone({ conversation_id: 1 })
    })
    renderPanel()
    openPanel()
    fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'overdue?' } })
    fireEvent.click(screen.getByTestId('chat-send'))

    await waitFor(() => expect(screen.getByText('done')).toBeInTheDocument())
    const chips = screen.getAllByTestId('chat-tool-chip')
    // 40 calls → 2 chips: list_projects, then get_project ×39.
    expect(chips).toHaveLength(2)
    expect(chips[1].textContent).toContain('get_project')
    expect(chips[1].textContent).toContain('×39')
  })
})

  it('chat-bus prompt event opens the panel with the input prefilled, not sent', async () => {
    renderPanel()
    expect(screen.queryByTestId('chat-panel')).not.toBeInTheDocument()

    act(() => {
      openChatWithPrompt('Create a dashboard called "Operations" with useful charts.')
    })

    await waitFor(() => expect(screen.getByTestId('chat-panel')).toBeVisible())
    expect(screen.getByTestId('chat-input')).toHaveValue('Create a dashboard called "Operations" with useful charts.')
    // Prefill only — nothing was sent.
    expect(sendMock).not.toHaveBeenCalled()
  })

  it('chat-bus HINT opens the panel with a greyed placeholder — input stays empty and unsendable', async () => {
    renderPanel()
    act(() => {
      openChatWithHint('Create a chart to show words processed per week over last 90 days')
    })

    await waitFor(() => expect(screen.getByTestId('chat-panel')).toBeVisible())
    const input = screen.getByTestId('chat-input')
    expect(input).toHaveValue('')
    expect(input).toHaveAttribute('placeholder', 'Create a chart to show words processed per week over last 90 days')
    // Empty input ⇒ send is inert: the hint cannot be sent as-is.
    expect(screen.getByTestId('chat-send')).toHaveAttribute('aria-disabled', 'true')
    fireEvent.click(screen.getByTestId('chat-send'))
    expect(sendMock).not.toHaveBeenCalled()
  })

  describe('refetch after the assistant writes', () => {
    // A query on the page beside the chat, like the editor's comment counts;
    // `fetches.count` is how many times it has asked the server.
    const fetches = { count: 0 }
    function PageQuery() {
      useQuery({ queryKey: ['page-beside-chat'], queryFn: () => ++fetches.count })
      return null
    }

    const renderWithClient = async () => {
      fetches.count = 0
      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
      render(
        <QueryClientProvider client={qc}>
          <MemoryRouter>
            <PageQuery />
            <ChatPanel />
          </MemoryRouter>
        </QueryClientProvider>,
      )
      await waitFor(() => expect(fetches.count).toBe(1))
      openPanel()
    }
    const sendMessage = () => {
      fireEvent.change(screen.getByTestId('chat-input'), { target: { value: 'resolve the comments' } })
      fireEvent.click(screen.getByTestId('chat-send'))
    }

    it('refetches the page once when the turn ends, after several writes', async () => {
      let duringTurn = -1
      await renderWithClient()
      sendMock.mockImplementation(async (_body, handlers) => {
        for (let i = 0; i < 7; i++) {
          handlers.onToolStart('openloc_resolve_comment')
          handlers.onToolEnd('openloc_resolve_comment', true, true)
        }
        handlers.onText('Resolved 7 threads.')
        handlers.onDone({ conversation_id: 3 })
        duringTurn = fetches.count
      })
      sendMessage()
      await waitFor(() => expect(screen.getByText('Resolved 7 threads.')).toBeInTheDocument())
      await waitFor(() => expect(fetches.count).toBe(2))
      // Not once per tool: nothing refetched before the turn ended.
      expect(duringTurn).toBe(1)
      await new Promise(r => setTimeout(r, 50))
      expect(fetches.count).toBe(2)
    })

    it('does not refetch the page after a turn of reads only', async () => {
      sendMock.mockImplementation(async (_body, handlers) => {
        handlers.onToolStart('openloc_list_comments')
        handlers.onToolEnd('openloc_list_comments', true, false)
        handlers.onToolStart('openloc_save_draft')
        handlers.onToolEnd('openloc_save_draft', false, false)
        handlers.onText('Seven open threads.')
        handlers.onDone({ conversation_id: 3 })
      })
      await renderWithClient()
      sendMessage()
      await waitFor(() => expect(screen.getByText('Seven open threads.')).toBeInTheDocument())
      // The turn has ended: the Stop button is back to Send.
      await waitFor(() => expect(screen.getByTestId('chat-send')).toBeInTheDocument())
      await new Promise(r => setTimeout(r, 50))
      expect(fetches.count).toBe(1)
    })

    it('still refetches the page once when a write is followed by an error', async () => {
      sendMock.mockImplementation(async (_body, handlers) => {
        handlers.onToolStart('openloc_resolve_comment')
        handlers.onToolEnd('openloc_resolve_comment', true, true)
        handlers.onError('Claude is rate-limiting requests — try again in a moment.')
      })
      await renderWithClient()
      sendMessage()
      await waitFor(() => expect(screen.getByText(/rate-limiting/)).toBeInTheDocument())
      await waitFor(() => expect(fetches.count).toBe(2))
    })
  })
