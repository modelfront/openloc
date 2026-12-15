// The vendor's answer buttons and the due date dialog send a selection larger
// than the server takes per request (200 tasks) in parts, one after another,
// and report the whole count once.

import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { toast } from 'sonner'

const accept = vi.fn()
const setDue = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  acceptVendorTasks: (...a: unknown[]) => accept(...a),
  setVendorTaskDueDate: (...a: unknown[]) => setDue(...a),
}))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

import { VendorAnswerActions } from './VendorAnswerActions'
import { DueDateDialog } from './DueDateDialog'

const ids = Array.from({ length: 450 }, (_, i) => i + 1)

function wrap(ui: React.ReactElement) {
  const qc = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
  return render(<QueryClientProvider client={qc}>{ui}</QueryClientProvider>)
}

beforeEach(() => {
  vi.mocked(toast.success).mockReset()
  accept.mockReset().mockImplementation((part: number[]) => Promise.resolve({ answered: part.length }))
  setDue.mockReset().mockImplementation((part: number[], due: string | null) => Promise.resolve({ updated: part.length, due_date: due }))
})

describe('vendor task writes in parts', () => {
  it('accepts 450 tasks in three requests and says so once', async () => {
    wrap(<VendorAnswerActions taskIds={ids} testIdPrefix="t" />)
    await userEvent.click(screen.getByTestId('t-accept'))
    await waitFor(() => expect(toast.success).toHaveBeenCalledTimes(1))
    expect(accept.mock.calls.map(([part]) => (part as number[]).length)).toEqual([200, 200, 50])
    expect(accept.mock.calls.flatMap(([part]) => part as number[])).toEqual(ids)
    expect(toast.success).toHaveBeenCalledWith('Accepted 450 tasks.')
  })

  it('clears the due date of 450 tasks in three requests', async () => {
    const tasks = ids.map(id => ({ id, assigned_to: null, deadline: null, vendor_deadline: '2099-01-02T17:00:00Z' }))
    wrap(<DueDateDialog tasks={tasks} onClose={() => {}} />)
    await userEvent.click(await screen.findByTestId('vendor-due-date-use-client'))
    await waitFor(() => expect(toast.success).toHaveBeenCalledTimes(1))
    expect(setDue.mock.calls.map(([part, due]) => [(part as number[]).length, due])).toEqual([[200, null], [200, null], [50, null]])
  })
})
