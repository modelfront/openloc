// The single-file editor's Complete step. A vendor's member completes through
// the editor's complete route, which also closes the job after its last step:
// their access ends with the step, so a separate Complete job would be refused.
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook, waitFor, act } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import type { ReactNode } from 'react'
import type { JobStepAssignment, UserProfile } from '@/api'

const me = vi.fn()
const scopeComplete = vi.fn()
const advance = vi.fn()
const completeJob = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getMe: () => me(),
  completeEditorScope: (...a: unknown[]) => scopeComplete(...a),
  advanceJobStep: (...a: unknown[]) => advance(...a),
  completeJob: (...a: unknown[]) => completeJob(...a),
}))
const navigate = vi.fn()
vi.mock('react-router-dom', async importOriginal => ({
  ...(await importOriginal<typeof import('react-router-dom')>()),
  useNavigate: () => navigate,
}))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), warning: vi.fn() } }))

import { toast } from 'sonner'
import { useStepCompletion } from './useStepCompletion'

const steps = [{ id: 31, status: 'in_progress', step_name: 'Review' }] as JobStepAssignment[]

function setup(jobSteps: JobStepAssignment[] = steps, isCustomer = false) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}><MemoryRouter>{children}</MemoryRouter></QueryClientProvider>
  )
  return renderHook(() => useStepCompletion({
    jid: 9, pid: 2, jobSteps, indexLookup: { byTranslation: new Map() } as never, rows: [], isCustomer,
  }), { wrapper })
}

const vendorMember = (role: string) => ({ id: 1, role, tenant_kind: 'vendor', client_org_name: 'Client Org' }) as UserProfile

beforeEach(() => {
  for (const m of [me, scopeComplete, advance, completeJob, navigate]) m.mockReset()
})

describe('useStepCompletion', () => {
  it("tells a vendor's manager the step went to the client when they deliver it", async () => {
    me.mockResolvedValue(vendorMember('admin'))
    scopeComplete.mockResolvedValue([{ job_id: 9, outcome: 'advanced', next_step_id: 32 }])
    const { result } = setup()
    await waitFor(() => expect(result.current.vendor?.manager).toBe(true))
    act(() => result.current.advanceMut.mutate({ comment: '', handIn: false }))
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Delivered to Client Org.'))
  })

  it("tells a vendor's manager the step was already handed in, so they only deliver it", async () => {
    me.mockResolvedValue(vendorMember('admin'))
    const { result } = setup([{ ...steps[0], vendor_ready_at: '2026-11-11T10:00:00Z' }])
    await waitFor(() => expect(result.current.vendor).toEqual({ manager: true, clientName: 'Client Org', handedIn: true }))
  })

  it("hands a vendor linguist's step in through the complete route and leaves for their tasks", async () => {
    me.mockResolvedValue(vendorMember('linguist'))
    scopeComplete.mockResolvedValue([{ job_id: 9, outcome: 'handed_in' }])
    const { result } = setup()
    await waitFor(() => expect(result.current.vendor).toEqual({ manager: false, clientName: 'Client Org', handedIn: false }))
    act(() => result.current.advanceMut.mutate({ comment: 'Check terms', handIn: false }))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith('/tasks'))
    expect(scopeComplete).toHaveBeenCalledWith('2:9', {
      comment: 'Check terms', approve_all: false, job_ids: [9], steps: { 9: 31 }, hand_in: false,
    })
    expect(advance).not.toHaveBeenCalled()
    expect(completeJob).not.toHaveBeenCalled()
  })

  it("closes the job in the same request when a vendor's manager delivers the last step", async () => {
    me.mockResolvedValue(vendorMember('admin'))
    scopeComplete.mockResolvedValue([{ job_id: 9, outcome: 'completed' }])
    const { result } = setup()
    await waitFor(() => expect(result.current.vendor?.manager).toBe(true))
    act(() => result.current.advanceMut.mutate({ comment: '', handIn: false }))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith('/projects/2'))
    expect(completeJob).not.toHaveBeenCalled()
  })

  it('surfaces a refused vendor completion and stays in the editor', async () => {
    me.mockResolvedValue(vendorMember('linguist'))
    scopeComplete.mockResolvedValue([{ job_id: 9, outcome: 'failed', error: { message: 'step changed' } }])
    const { result } = setup()
    await waitFor(() => expect(result.current.vendor).toBeDefined())
    act(() => result.current.advanceMut.mutate({ comment: '', handIn: false }))
    await waitFor(() => expect(result.current.advanceMut.isError).toBe(true))
    expect(result.current.advanceMut.error?.message).toBe('step changed')
    expect(navigate).not.toHaveBeenCalled()
  })

  it("advances an in-house member's step and completes the job after the last one", async () => {
    me.mockResolvedValue({ id: 1, role: 'linguist', tenant_kind: 'standard' } as unknown as UserProfile)
    advance.mockResolvedValue({ status: 'workflow_completed' })
    completeJob.mockResolvedValue({ tm_saved_count: 0 })
    const { result } = setup()
    await waitFor(() => expect(me).toHaveBeenCalled())
    act(() => result.current.advanceMut.mutate({ comment: '', handIn: false }))
    await waitFor(() => expect(completeJob).toHaveBeenCalledWith(9))
    expect(advance).toHaveBeenCalledWith(9, '')
    expect(scopeComplete).not.toHaveBeenCalled()
    await waitFor(() => expect(navigate).toHaveBeenCalledWith('/projects/2'))
  })

  it('sends a customer back to their request on the Portal page after completing', async () => {
    me.mockResolvedValue({ id: 1, role: 'customer', tenant_kind: 'standard' } as unknown as UserProfile)
    advance.mockResolvedValue({ status: 'workflow_completed' })
    completeJob.mockResolvedValue({ tm_saved_count: 1 })
    const { result } = setup(steps, true)
    act(() => result.current.advanceMut.mutate({ comment: '', handIn: false }))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith('/portal?request=2'))
  })
})
