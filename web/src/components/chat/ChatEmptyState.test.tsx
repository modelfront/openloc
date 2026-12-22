// "Give feedback" in an empty conversation: it starts a message for the user
// to finish and sends nothing, and shows only where reports are open.
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return { ...actual, getMe: vi.fn(), getAppConfig: vi.fn(), listProjectsFilteredPage: vi.fn() }
})

import { getAppConfig, getMe, listProjectsFilteredPage, type AppConfig, type UserProfile } from '@/api'
import { CHAT_PROMPT_EVENT, type ChatPromptDetail } from '@/lib/chat-bus'
import { queryKeys } from '@/lib/query-keys'
import { ChatEmptyState } from './ChatEmptyState'

const ME = { id: 1, email: 'test@test.com', name: 'A', needs_org_selection: false, role: 'owner' } as UserProfile
const CONFIG: AppConfig = {
  version: 'abc123', app_url: '', docs_url: '', docs_host: false, developer_url: '', developer_host: false,
  playground: false, issues: true, tracker_url: '', issues_team: false, llm_log: false, store_developer_url: '',
}

let qc: QueryClient
let prompts: ChatPromptDetail[]
const onPrompt = (e: Event) => prompts.push((e as CustomEvent<ChatPromptDetail>).detail)

async function renderEmpty(me: Partial<UserProfile> = {}, config: Partial<AppConfig> = {}) {
  vi.mocked(getMe).mockResolvedValue({ ...ME, ...me })
  vi.mocked(getAppConfig).mockResolvedValue({ ...CONFIG, ...config })
  const onAsk = vi.fn<(text: string) => void>()
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <ChatEmptyState onAsk={onAsk} />
    </QueryClientProvider>,
  )
  // The starter shows once the member and the projects are known.
  await screen.findByTestId('chat-starter')
  return onAsk
}

beforeEach(() => {
  prompts = []
  window.addEventListener(CHAT_PROMPT_EVENT, onPrompt)
  vi.mocked(getAppConfig).mockReset()
  vi.mocked(listProjectsFilteredPage).mockResolvedValue({ data: [], cursor: 0, has_more: false })
})
afterEach(() => window.removeEventListener(CHAT_PROMPT_EVENT, onPrompt))

describe('ChatEmptyState: Give feedback', () => {
  it.each([
    ['an owner', { role: 'owner' }],
    ['a project manager', { role: 'project_manager' }],
    ['a linguist', { role: 'linguist' }],
    ['a member of a vendor org', { role: 'linguist', tenant_kind: 'vendor' as const }],
  ])('%s gets the button; a click starts the message and sends nothing', async (_name, me) => {
    const onAsk = await renderEmpty(me)
    await userEvent.click(await screen.findByRole('button', { name: 'Give feedback' }))
    expect(prompts).toEqual([{ prompt: 'My feedback for the support team: ' }])
    expect(onAsk).not.toHaveBeenCalled()
  })

  it.each([
    ['the server takes no reports', {}, { issues: false }],
    ['in the Playground', { demo: true }, {}],
    ['a platform operator views the organization', { impersonating: true }, {}],
  ])('has no button when %s', async (_name, me, config) => {
    await renderEmpty(me, config)
    // The member and the settings are in: the button would be there by now.
    await waitFor(() => {
      expect(qc.getQueryState(queryKeys.auth.me)?.status).toBe('success')
      expect(qc.getQueryState(queryKeys.docs.appConfig())?.status).toBe('success')
    })
    expect(screen.queryByTestId('chat-give-feedback')).toBeNull()
    expect(screen.getByTestId('chat-starter')).toBeInTheDocument()
  })
})
