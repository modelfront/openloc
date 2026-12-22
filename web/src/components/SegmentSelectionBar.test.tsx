import { describe, it, expect, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { queryKeys } from '../lib/query-keys'
import { recordSpellLanguage } from '../lib/spellcheck-language'
import { SegmentSelectionBar } from './SegmentSelectionBar'

const mockToast = vi.hoisted(() => vi.fn())
const mockBulk = vi.hoisted(() => vi.fn())
vi.mock('sonner', () => ({ toast: { success: mockToast, error: vi.fn() } }))
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  listLanguages: async () => [{ code: 'tr', name: 'Turkish' }],
  bulkSegmentAction: mockBulk,
  runQA: async () => ({ issues: 1, excluded: 1, message: '' }),
  getQAReport: async () => ({
    summary: { error: 1, warning: 0, info: 0, ignored: 0 }, profile_assigned: true,
    results: [{ id: 1, translation_id: 1, check_type: 'punctuation', severity: 'error', message: 'x', created_at: '', ignored: false }],
  }),
}))

// Lock approves the selected segments, so only managers get it; anyone who
// may edit gets Unlock (the routes enforce the same: RequireManager on lock,
// no role gate on unlock). Each shows only when a selected row needs it.

type Gates = {
  canLock: boolean; canUnlock: boolean; canPretranslate?: boolean; onJoin?: () => void; joinRefusal?: string | null
  onSpellCheck?: () => void; targetLanguage?: string
}

function renderBar(gates: Gates, locked: boolean[], picked = locked.map((_, i) => i + 1), me = { role: 'owner', tenant_kind: 'customer' }, mtRouterId: number | null = 4, statuses: string[] = []) {
  const translationsById = new Map(locked.map((l, i) => [i + 1, { locked: l, hasText: true, status: statuses[i] ?? 'approved' }]))
  const qc = new QueryClient()
  qc.setQueryData(queryKeys.auth.me, me)
  qc.setQueryData(queryKeys.project.settings(1), { project: { mt_router_id: mtRouterId, mt_router_name: mtRouterId ? 'Default MT router' : null } })
  render(
    <QueryClientProvider client={qc}>
      <SegmentSelectionBar
        jobId={1}
        projectId={1}
        picked={picked}
        selectedCount={locked.length}
        translationsById={translationsById}
        canConfirm
        canClear={false}
        canPretranslate={false}
        beforeRun={async () => {}}
        onSpellCheck={() => {}}
        targetLanguage="de"
        onFindReplace={() => {}}
        onClearSelection={() => {}}
        {...gates}
      />
    </QueryClientProvider>,
  )
}

const manager = { canLock: true, canUnlock: true }
const translator = { canLock: false, canUnlock: true }
const shown = () => ({
  lock: !!screen.queryByTestId('segment-bulk-lock'),
  unlock: !!screen.queryByTestId('segment-bulk-unlock'),
})

describe('SegmentSelectionBar lock and unlock', () => {
  it('shows only Lock when every selected row is unlocked', () => {
    renderBar(manager, [false, false])
    expect(shown()).toEqual({ lock: true, unlock: false })
  })

  it('shows only Unlock when every selected row is locked', () => {
    renderBar(manager, [true, true])
    expect(shown()).toEqual({ lock: false, unlock: true })
  })

  it('shows both when the selection mixes locked and unlocked rows', () => {
    renderBar(manager, [true, false])
    expect(shown()).toEqual({ lock: true, unlock: true })
  })

  it('counts only the selected rows the filter shows', () => {
    renderBar(manager, [true, false], [1])
    expect(shown()).toEqual({ lock: false, unlock: true })
  })

  it('a translator never gets Lock', () => {
    renderBar(translator, [true, false])
    expect(shown()).toEqual({ lock: false, unlock: true })
  })

  it('a translator gets nothing to lock or unlock on unlocked rows', () => {
    renderBar(translator, [false])
    expect(shown()).toEqual({ lock: false, unlock: false })
  })

  it('keeps both, disabled, when the filter hides every selected row', () => {
    renderBar(manager, [true, false], [])
    expect(shown()).toEqual({ lock: true, unlock: true })
    expect(screen.getByTestId('segment-bulk-lock').getAttribute('aria-disabled')).toBe('true')
  })

  it.each(['Lock', 'Unlock'])('%s carries the padlock a locked row shows, and keeps its name', name => {
    renderBar(manager, [true, false])
    const button = screen.getByRole('button', { name })
    expect(button.querySelector('[data-status-icon="locked"]')).not.toBeNull()
  })
})

// Unconfirm takes a confirmation back, so it shows only while a selected row
// is confirmed and not locked. It has Confirm's gate.
describe('SegmentSelectionBar unconfirm', () => {
  const unconfirm = () => screen.queryByTestId('segment-bulk-unconfirm')
  const renderStatuses = (statuses: string[], locked = statuses.map(() => false), picked?: number[]) =>
    renderBar(translator, locked, picked, undefined, undefined, statuses)

  it.each(['approved', 'auto_approved'])('shows while a selected row is %s', status => {
    renderStatuses(['needs_review', status])
    expect(unconfirm()).not.toBeNull()
  })

  it('is hidden when no selected row is confirmed', () => {
    renderStatuses(['needs_review', 'needs_review'])
    expect(unconfirm()).toBeNull()
  })

  it('is hidden when every confirmed row is locked: unlock comes first', () => {
    renderStatuses(['approved', 'needs_review'], [true, false])
    expect(unconfirm()).toBeNull()
  })

  it('counts only the selected rows the filter shows', () => {
    renderStatuses(['approved', 'needs_review'], [false, false], [2])
    expect(unconfirm()).toBeNull()
  })

  it('sends the selection and says what happened to each row', async () => {
    mockBulk.mockResolvedValue({ applied: [1], skipped: [{ id: 2, reason: 'unchanged' }, { id: 3, reason: 'locked' }] })
    renderStatuses(['approved', 'needs_review', 'approved'])
    await userEvent.click(unconfirm()!)
    await waitFor(() => expect(mockToast).toHaveBeenCalledWith('Unconfirmed 1 segment · 1 not confirmed · 1 locked'))
    expect(mockBulk).toHaveBeenCalledWith(1, 'unconfirm', [1, 2, 3])
  })
})

// Join on the bar joins the selected rows, or says why it cannot.
describe('SegmentSelectionBar join', () => {
  it('joins the selected rows', () => {
    const onJoin = vi.fn()
    renderBar({ ...translator, onJoin, joinRefusal: null }, [false, false])
    fireEvent.click(screen.getByTestId('segment-bulk-join'))
    expect(onJoin).toHaveBeenCalledTimes(1)
  })

  it('says why the selected rows cannot be joined, and does nothing', async () => {
    const onJoin = vi.fn()
    renderBar({ ...translator, onJoin, joinRefusal: 'Select rows that follow each other.' }, [false, false])
    const join = screen.getByTestId('segment-bulk-join')
    expect(join.getAttribute('aria-disabled')).toBe('true')
    fireEvent.click(join)
    expect(onJoin).not.toHaveBeenCalled()
    fireEvent.focus(join)
    expect(await screen.findByText('Select rows that follow each other.')).toBeTruthy()
  })

  it('is not offered when the task takes no edits', () => {
    renderBar(translator, [false, false])
    expect(screen.queryByTestId('segment-bulk-join')).toBeNull()
  })
})

describe('SegmentSelectionBar Pre-translate', () => {
  it('offers Apply TM and Apply MT on the selection', async () => {
    renderBar({ ...manager, canPretranslate: true }, [false])
    await userEvent.click(screen.getByTestId('segment-bulk-pretranslate'))
    expect(await screen.findByTestId('segment-bulk-apply-tm')).toBeInTheDocument()
    expect(screen.getByTestId('segment-bulk-apply-mt')).toBeInTheDocument()
  })

  // The server refuses Apply MT without a router, so the selection menu says so
  // up front, like the toolbar menu.
  it('disables Apply MT and says why when the project has no MT router', async () => {
    renderBar({ ...manager, canPretranslate: true }, [false], [1], undefined, null)
    await userEvent.click(screen.getByTestId('segment-bulk-pretranslate'))
    const mt = await screen.findByTestId('segment-bulk-apply-mt')
    expect(mt).toHaveAttribute('data-disabled')
    expect(mt).toHaveTextContent('No MT router')
  })

  it('names the router Apply MT uses', async () => {
    renderBar({ ...manager, canPretranslate: true }, [false])
    await userEvent.click(screen.getByTestId('segment-bulk-pretranslate'))
    const mt = await screen.findByTestId('segment-bulk-apply-mt')
    expect(mt).toHaveTextContent('with “Default MT router”')
    expect(mt).not.toHaveAttribute('data-disabled')
  })

  it("offers a vendor's member Apply TM only: the server refuses them machine translation", async () => {
    renderBar({ ...translator, canPretranslate: true }, [false], [1], { role: 'admin', tenant_kind: 'vendor' })
    await userEvent.click(screen.getByTestId('segment-bulk-pretranslate'))
    expect(await screen.findByTestId('segment-bulk-apply-tm')).toBeInTheDocument()
    expect(screen.queryByTestId('segment-bulk-apply-mt')).toBeNull()
  })
})

// A check that finds the target language has no spell check turns Spell check
// off here too, with the toolbar's reason.
describe('SegmentSelectionBar spell check', () => {
  it('is off, with the reason, once a check finds the target language has no spell check', async () => {
    const onSpellCheck = vi.fn()
    renderBar({ ...manager, onSpellCheck, targetLanguage: 'tr' }, [false])
    // The button re-mounts inside its reason's tooltip, so it is looked up again.
    const button = () => screen.getByTestId('segment-bulk-spellcheck')
    expect(button()).not.toHaveAttribute('aria-disabled')

    act(() => recordSpellLanguage({ requested: 'tr', used: '', status: 'unsupported' }))
    await waitFor(() => expect(button()).toHaveAttribute('aria-disabled', 'true'))
    await userEvent.hover(button())
    expect(await screen.findByText('Spell check is not available for Turkish.', undefined, { timeout: 3000 })).toBeInTheDocument()
    await userEvent.click(button())
    expect(onSpellCheck).not.toHaveBeenCalled()
  })

  it('opens the dialog for a language with spell check', async () => {
    const onSpellCheck = vi.fn()
    renderBar({ ...manager, onSpellCheck, targetLanguage: 'es' }, [false])
    act(() => recordSpellLanguage({ requested: 'es', used: 'es', status: 'exact' }))
    await userEvent.click(screen.getByTestId('segment-bulk-spellcheck'))
    expect(onSpellCheck).toHaveBeenCalledOnce()
  })
})

describe('SegmentSelectionBar Run QA', () => {
  it('says how many selected segments the QA scope left out', async () => {
    renderBar(translator, [false, false])
    fireEvent.click(screen.getByTestId('segment-bulk-qa'))
    await waitFor(() => expect(mockToast).toHaveBeenCalledWith('QA on 1 segment: 1 issue(s) found; 1 segment left out by the QA scope'))
  })
})
