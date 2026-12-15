// The selection bar's Split and Merge: Merge shows only on one split task,
// and merges it after the confirm.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

import type { Job } from '../../api'
import { BulkSplitButton } from './BulkSplitButton'
import type { StepTarget } from './bulk-job-actions-eligibility'

const setTaskParts = vi.fn()
vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  setTaskParts: (...a: unknown[]) => setTaskParts(...a),
}))

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

const target = (split: boolean): StepTarget => ({
  job: { id: 2, file_name: 'file.txt', target_language: 'de-DE' } as Job,
  assignmentId: 3,
  status: 'in_progress',
  stepType: 'translate',
  state: 'in_progress' as StepTarget['state'],
  stepName: 'Translate',
  deadline: null,
  assignedTo: null,
  vendorOrgId: null,
  holderName: null,
  split,
  workflowStepId: 1,
  viewId: null,
})

function renderBar(targets: StepTarget[]) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <BulkSplitButton projectId={1} targets={targets} disabled={false} open={false} onOpenChange={vi.fn()} />
    </QueryClientProvider>,
  )
}

describe('BulkSplitButton', () => {
  it('has no Merge on a task that is not split', () => {
    renderBar([target(false)])
    expect(screen.getByTestId('bulk-split-btn')).toBeInTheDocument()
    expect(screen.queryByTestId('bulk-merge-btn')).toBeNull()
  })

  it('has no Merge with several split tasks selected', () => {
    renderBar([target(true), { ...target(true), assignmentId: 4 }])
    expect(screen.queryByTestId('bulk-merge-btn')).toBeNull()
  })

  it('has neither Split nor Merge on a task joined in a view', () => {
    renderBar([{ ...target(true), viewId: 9 }])
    expect(screen.getByTestId('bulk-split-btn')).toHaveAttribute('aria-disabled', 'true')
    expect(screen.queryByTestId('bulk-merge-btn')).toBeNull()
  })

  it('merges a split task only after the confirm', async () => {
    setTaskParts.mockResolvedValue([])
    renderBar([target(true)])
    await userEvent.click(screen.getByTestId('bulk-merge-btn'))
    expect(setTaskParts).not.toHaveBeenCalled()
    await userEvent.click(await screen.findByTestId('split-merge-confirm'))
    await waitFor(() => expect(setTaskParts).toHaveBeenCalledWith(2, 3, []))
  })

  it('keeps Split off while a merge is on its way', async () => {
    setTaskParts.mockReturnValue(new Promise(() => {}))
    renderBar([target(true)])
    expect(screen.getByTestId('bulk-split-btn')).toBeEnabled()
    await userEvent.click(screen.getByTestId('bulk-merge-btn'))
    await userEvent.click(await screen.findByTestId('split-merge-confirm'))
    await waitFor(() => expect(screen.getByTestId('bulk-split-btn')).toBeDisabled())
  })
})
