import { describe, expect, it, vi, beforeEach } from 'vitest'
import { renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { useProjectMTRouter } from './useProjectMTRouter'
import { queryKeys } from '../lib/query-keys'

const getProjectSettings = vi.fn()
vi.mock('../api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../api')>()),
  getProjectSettings: (...args: unknown[]) => getProjectSettings(...args),
}))

let qc: QueryClient
function wrapper({ children }: { children: ReactNode }) {
  return <QueryClientProvider client={qc}>{children}</QueryClientProvider>
}

beforeEach(() => {
  getProjectSettings.mockReset()
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
})

// Every Apply MT menu asks the same question: does the project have an MT
// router, and what is it called. Unknown keeps Apply MT available.
describe('useProjectMTRouter', () => {
  it('names the router', async () => {
    getProjectSettings.mockResolvedValue({ project: { mt_router_id: 4, mt_router_name: 'Default MT router' } })
    const { result } = renderHook(() => useProjectMTRouter(3, true), { wrapper })
    await waitFor(() => expect(result.current.routerName).toBe('Default MT router'))
    expect(result.current.noRouter).toBe(false)
    expect(result.current.using).toBe('“Default MT router”')
  })

  it('reports a project without one', async () => {
    getProjectSettings.mockResolvedValue({ project: { mt_router_id: null, mt_router_name: null } })
    const { result } = renderHook(() => useProjectMTRouter(3, true), { wrapper })
    await waitFor(() => expect(result.current.noRouter).toBe(true))
    expect(result.current.noRouterMessage).toMatch(/No MT router/)
  })

  it('treats unreadable settings as unknown, never as missing', async () => {
    getProjectSettings.mockImplementation(() => Promise.reject(new Error('forbidden')))
    const { result } = renderHook(() => useProjectMTRouter(3, true), { wrapper })
    await waitFor(() => expect(qc.getQueryState(queryKeys.project.settings(3))?.status).toBe('error'))
    expect(result.current.noRouter).toBe(false)
  })

  it('reads nothing when disabled', () => {
    renderHook(() => useProjectMTRouter(3, false), { wrapper })
    expect(getProjectSettings).not.toHaveBeenCalled()
  })
})
