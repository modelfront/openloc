// The link from a project's settings to an MT router points at a row on a
// list page. This renders the real list page at the link the settings build,
// so a key that drifts on either side fails here.
import { describe, it, expect, vi } from 'vitest'
import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import { AttentionProvider } from '@/hooks/useAttention'
import { MTRoutersSection } from '@/components/mt/MTRoutersSection'
import { mtRouterPath } from './asset-links'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

vi.mock('../api', () => ({
  listMTRouters: () => Promise.resolve([
    { id: 1, name: 'General', rules: [], default_mt_engine_id: 1 },
    { id: 2, name: 'Legal', rules: [], default_mt_engine_id: 1 },
  ]),
  createMTRouter: vi.fn(),
  updateMTRouter: vi.fn(),
  deleteMTRouter: vi.fn(),
  listMTEngines: () => Promise.resolve([]),
  listAIEngines: () => Promise.resolve([]),
  listAIPrompts: () => Promise.resolve([]),
  listAIVendors: () => Promise.resolve([]),
  listLanguages: () => Promise.resolve([]),
}))

function renderAt(url: string, page: ReactNode) {
  return render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[url]}>
        <AttentionProvider>{page}</AttentionProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('asset links to list rows', () => {
  it("an MT router link rings that router's card on the MT page", async () => {
    renderAt(mtRouterPath(2), <MTRoutersSection canWrite />)
    const card = await screen.findByTestId('mt-router-2')
    await waitFor(() => expect(card.dataset.attention).toBe(''))
    expect(screen.getByTestId('mt-router-1').dataset.attention).toBeUndefined()
  })
})
