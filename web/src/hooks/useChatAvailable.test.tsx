// Pins when the assistant is offered: a chat key is needed, and a vendor org
// whose client switched the assistant off has none, without asking for models.
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { getMe, listChatModels, type ChatModelInfo, type UserProfile } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { useChatAvailable } from './useChatAvailable'

vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return { ...actual, getMe: vi.fn(), listChatModels: vi.fn() }
})

const MODEL = { id: 'claude', provider: 'claude', selectable: true } as ChatModelInfo

function renderAvailable() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  return { qc, ...renderHook(() => useChatAvailable(), { wrapper }) }
}

beforeEach(() => {
  vi.mocked(listChatModels).mockReset().mockResolvedValue([MODEL])
})

describe('useChatAvailable', () => {
  it('is true in a vendor org that may use the assistant and has a chat key', async () => {
    vi.mocked(getMe).mockResolvedValue({
      tenant_kind: 'vendor', role: 'admin', vendor_ai_access: { mcp: true, assistant: true, edits: true },
    } as UserProfile)
    const { result } = renderAvailable()
    await waitFor(() => expect(result.current).toBe(true))
  })

  it('is false in a vendor org whose client switched the assistant off, and asks for no models', async () => {
    vi.mocked(getMe).mockResolvedValue({
      tenant_kind: 'vendor', role: 'admin', vendor_ai_access: { mcp: true, assistant: false, edits: true },
    } as UserProfile)
    const { qc, result } = renderAvailable()
    await waitFor(() => expect(qc.getQueryState(queryKeys.auth.me)?.status).toBe('success'))
    expect(result.current).toBe(false)
    expect(vi.mocked(listChatModels)).not.toHaveBeenCalled()
  })
})
