import { describe, it, expect, vi, afterEach } from 'vitest'
import { useState, type ComponentProps } from 'react'
import { act, render, screen, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { toast } from 'sonner'
import SpellCheckDialog from './SpellCheckDialog'
import { buildSpellFixes } from '../lib/spellcheck-apply'
import type { SpellError } from '../lib/spellcheck-run'

// Called as the single-file editor's job endpoint is: (job, ids, signal, opts).
const mockCheck = vi.fn()

type DialogProps = ComponentProps<typeof SpellCheckDialog>

const baseProps = (): DialogProps => ({
  open: true,
  onClose: vi.fn(),
  check: (ids, signal, opts) => mockCheck(1, ids, signal, opts),
  segmentIds: [10],
  filteredIndices: [0],
  translationBySegment: new Map([[10, { id: 100, status: 'draft' }]]),
  filterActive: false,
  beforeRun: vi.fn(),
  onNavigate: vi.fn(),
  onApply: vi.fn(),
  onApplyAll: vi.fn(),
})

function renderDialog(extra: Partial<DialogProps> = {}) {
  return render(<SpellCheckDialog {...baseProps()} {...extra} />)
}

afterEach(() => {
  cleanup()
  mockCheck.mockReset()
  vi.restoreAllMocks()
})

/** A check that never answers and, like the real request, fails with an
 *  AbortError once its signal is aborted. */
const hangUntilAborted = (_job: number, _ids: number[], signal?: AbortSignal) =>
  new Promise((_, reject) => {
    signal?.addEventListener('abort', () => reject(new DOMException('signal is aborted without reason', 'AbortError')))
  })

describe('SpellCheckDialog', () => {
  // A work modal the user reads the grid behind, so it opts into dragging.
  // The drag itself is covered in ui/dialog.test.tsx.
  it('can be moved by its header', async () => {
    renderDialog()
    const dialog = await screen.findByTestId('spellcheck-dialog')
    expect(dialog.querySelector('[data-slot="dialog-header"]')).toHaveAttribute('data-draggable', 'true')
  })

  // Review only: a task that cannot be edited still walks its findings, but
  // offers no fix. The editable run is the control.
  const finding = {
    results: [{
      translation_id: 100,
      text: 'Guten Morgan',
      source_text: 'Good morning',
      matches: [{
        message: 'Possible spelling mistake', offset: 6, length: 6, replacements: [{ value: 'Morgen' }],
        rule: { id: 'SPELL', description: '', category: { id: 'TYPOS', name: 'Typos' } },
      }],
    }],
    failed: 0,
  }

  // Two findings in one segment, fixed one by one: the first fix shortens the
  // text, so the second must reach the write with its offset moved along.
  it('fixes two findings of one segment one by one without corrupting the text', async () => {
    const spell = (offset: number, length: number, value: string) => ({
      message: 'Possible spelling mistake', offset, length, replacements: [{ value }],
      rule: { id: 'SPELL', description: '', category: { id: 'TYPOS', name: 'Typos' } },
    })
    mockCheck.mockResolvedValue({
      results: [{
        translation_id: 100, text: 'Thhe quick borwn fox', source_text: 'Le renard',
        matches: [spell(0, 4, 'The'), spell(11, 5, 'brown')],
      }],
      failed: 0,
    })
    // The server's row: each write reads it fresh, as useSpellFixes does.
    let text = 'Thhe quick borwn fox'
    const onApply = vi.fn(async (error: SpellError, replacement: string) => {
      const { fixes } = buildSpellFixes([error], replacement, () => ({ active_text: text }))
      if (fixes.length === 0) return false
      text = fixes[0].human_text
      return true
    })
    renderDialog({ onApply })
    await userEvent.click(await screen.findByTestId('spellcheck-start'))
    expect(await screen.findByText('Error 1 of 2')).toBeInTheDocument()

    await userEvent.click(screen.getByTestId('spellcheck-change'))
    expect(await screen.findByText('Error 1 of 1')).toBeInTheDocument()
    await userEvent.click(screen.getByTestId('spellcheck-change'))
    await screen.findByText('Nothing left to review.')

    expect(onApply).toHaveBeenCalledTimes(2)
    expect(text).toBe('The quick brown fox')
  })

  describe('Undo of the last Change all', () => {
    const typoIn = (translationId: number) => ({
      translation_id: translationId, text: 'Guten Morgan', source_text: 'Good morning', matches: finding.results[0].matches,
    })
    const twoSegments = {
      segmentIds: [10, 20],
      filteredIndices: [0, 1],
      translationBySegment: new Map([[10, { id: 100, status: 'draft' }], [20, { id: 200, status: 'draft' }]]),
    }
    const NONE: readonly number[] = []

    /** The dialog with an editor's Undo: `run` puts `comesBack` back, as the
     *  dialog's button and the toast's both do. */
    function WithUndo({ comesBack, onNavigate, open = true }: {
      comesBack: number[]; onNavigate: (id: number) => void; open?: boolean
    }) {
      const [reverted, setReverted] = useState(NONE)
      const [count, setCount] = useState(2)
      const run = async () => { setCount(0); setReverted(comesBack) }
      return (
        <>
          <button onClick={() => void run()}>Undo in the toast</button>
          <SpellCheckDialog
            {...baseProps()} {...twoSegments} open={open} onNavigate={onNavigate}
            onApplyAll={vi.fn().mockResolvedValue(2)} undo={{ count, run, reverted }}
          />
        </>
      )
    }

    /** Runs a check that finds the typo in both segments and corrects both. */
    async function changeAllThenDone() {
      mockCheck.mockResolvedValue({ results: [typoIn(100), typoIn(200)], failed: 0 })
      await userEvent.click(await screen.findByTestId('spellcheck-start'))
      expect(await screen.findByText('Error 1 of 2')).toBeInTheDocument()
      await userEvent.click(screen.getByTestId('spellcheck-change-all'))
      await screen.findByText('Nothing left to review.')
      mockCheck.mockClear()
    }

    it('offers it while there is one, with the segments it puts back', async () => {
      const { rerender } = renderDialog({ undo: { count: 2, run: vi.fn(), reverted: NONE } })
      expect(await screen.findByRole('button', { name: 'Undo last Change all (2 segments)' })).toBeInTheDocument()

      rerender(<SpellCheckDialog {...baseProps()} undo={{ count: 0, run: vi.fn(), reverted: NONE }} />)
      expect(screen.queryByTestId('spellcheck-undo-change-all')).not.toBeInTheDocument()
    })

    it('does not offer it in a review that cannot write', async () => {
      renderDialog({ undo: { count: 2, run: vi.fn(), reverted: NONE }, readOnly: true })
      await screen.findByTestId('spellcheck-start')
      expect(screen.queryByTestId('spellcheck-undo-change-all')).not.toBeInTheDocument()
    })

    // Change all took both findings off the list. After Undo the typos are in
    // the text again, so only the segments that came back are checked once
    // more and the review goes on with what the check finds in them. Segment
    // 200 was changed since: only 100 comes back.
    it('checks the segments it put back again and returns to their findings', async () => {
      const onNavigate = vi.fn()
      render(<WithUndo comesBack={[100]} onNavigate={onNavigate} />)
      await changeAllThenDone()

      mockCheck.mockResolvedValue({ results: [typoIn(100)], failed: 0 })
      await userEvent.click(screen.getByTestId('spellcheck-undo-change-all'))

      expect(await screen.findByText('Error 1 of 1')).toBeInTheDocument()
      expect(mockCheck).toHaveBeenCalledTimes(1)
      expect(mockCheck.mock.calls[0][1]).toEqual([100])
      expect(onNavigate).toHaveBeenLastCalledWith(100)
      expect(screen.queryByTestId('spellcheck-undo-change-all')).not.toBeInTheDocument()
    })

    // The toast's Undo runs outside the dialog; the review catches up all the same.
    it('catches up with an Undo pressed in the toast', async () => {
      render(<WithUndo comesBack={[100, 200]} onNavigate={vi.fn()} />)
      await changeAllThenDone()

      mockCheck.mockResolvedValue({ results: [typoIn(100), typoIn(200)], failed: 0 })
      await userEvent.click(screen.getByRole('button', { name: 'Undo in the toast', hidden: true }))

      expect(await screen.findByText('Error 1 of 2')).toBeInTheDocument()
      expect(mockCheck.mock.calls[0][1]).toEqual([100, 200])
    })

    // The check of a segment that came back can fail: its old findings are
    // gone from the list, and the review must not point past the end of it.
    it('stays inside the list when the segments put back yield no findings', async () => {
      const onNavigate = vi.fn()
      render(<WithUndo comesBack={[200]} onNavigate={onNavigate} />)
      mockCheck.mockResolvedValue({ results: [typoIn(100), typoIn(200)], failed: 0 })
      await userEvent.click(await screen.findByTestId('spellcheck-start'))
      await userEvent.click(await screen.findByRole('button', { name: 'Ignore once' }))
      expect(await screen.findByText('Error 2 of 2')).toBeInTheDocument()

      mockCheck.mockResolvedValue({ results: [], failed: 1 })
      await userEvent.click(screen.getByRole('button', { name: 'Undo in the toast', hidden: true }))

      expect(await screen.findByText('Error 1 of 1')).toBeInTheDocument()
      expect(screen.getByTestId('spellcheck-change')).toBeInTheDocument()
      // The editor behind the dialog follows to the finding now shown.
      expect(onNavigate).toHaveBeenLastCalledWith(100)
    })

    // A large Undo means many segments to check again: the dialog shows how
    // far it is, and Cancel leaves the review as it was.
    it('shows how far the check of the segments put back is, and can be cancelled', async () => {
      const failed = vi.spyOn(toast, 'error')
      render(<WithUndo comesBack={[100, 200]} onNavigate={vi.fn()} />)
      await changeAllThenDone()

      mockCheck.mockImplementation(hangUntilAborted)
      await userEvent.click(screen.getByRole('button', { name: 'Undo in the toast', hidden: true }))
      expect(await screen.findByText('0 of 2 segments')).toBeInTheDocument()
      expect(screen.getByRole('progressbar', { name: 'Spell check progress' })).toBeInTheDocument()

      await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))

      // Cancelled: the review is where it was, and a cancel is not a failure.
      expect(await screen.findByText('Nothing left to review.')).toBeInTheDocument()
      expect(screen.queryByText('0 of 2 segments')).not.toBeInTheDocument()
      expect(failed).not.toHaveBeenCalled()
    })

    // The check still runs when the dialog closes: closing aborts it, and its
    // late answer must not put findings into the dialog opened next.
    it('drops a check that was still running when the dialog was closed', async () => {
      const { rerender } = render(<WithUndo comesBack={[100, 200]} onNavigate={vi.fn()} />)
      await changeAllThenDone()

      let release: (v: unknown) => void = () => {}
      mockCheck.mockReturnValue(new Promise(r => { release = r }))
      await userEvent.click(screen.getByRole('button', { name: 'Undo in the toast', hidden: true }))
      await screen.findByText('0 of 2 segments')

      rerender(<WithUndo comesBack={[100, 200]} onNavigate={vi.fn()} open={false} />)
      rerender(<WithUndo comesBack={[100, 200]} onNavigate={vi.fn()} />)
      await act(async () => { release({ results: [typoIn(100), typoIn(200)], failed: 0 }) })

      expect(await screen.findByTestId('spellcheck-start')).toBeInTheDocument()
      expect(screen.queryByText(/Error 1 of/)).not.toBeInTheDocument()
    })

    it('opened only to undo, it puts the segments back without a check', async () => {
      render(<WithUndo comesBack={[100]} onNavigate={vi.fn()} />)
      await userEvent.click(await screen.findByRole('button', { name: 'Undo last Change all (2 segments)' }))

      expect(screen.queryByTestId('spellcheck-undo-change-all')).not.toBeInTheDocument()
      expect(mockCheck).not.toHaveBeenCalled()
      expect(screen.getByTestId('spellcheck-start')).toBeInTheDocument()
    })
  })

  // Cancel aborts the request, which then fails with an AbortError: the user
  // asked for that, so the dialog goes back to the scope step without an error.
  it('cancels a running check without calling it a failure', async () => {
    const failed = vi.spyOn(toast, 'error')
    mockCheck.mockImplementation(hangUntilAborted)
    renderDialog()
    await userEvent.click(await screen.findByTestId('spellcheck-start'))
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel' }))

    expect(await screen.findByTestId('spellcheck-start')).toBeInTheDocument()
    expect(failed).not.toHaveBeenCalled()
  })

  // The editor's note about the spell check language shows in the dialog too.
  it('says which dictionary the check uses', () => {
    renderDialog({ languageNote: { text: 'No Spanish (US) dictionary. Spelling is checked with general Spanish.', unsupported: false } })
    expect(screen.getByTestId('spellcheck-language-note'))
      .toHaveTextContent('No Spanish (US) dictionary. Spelling is checked with general Spanish.')
  })

  // A run in a language without spell check finds nothing; it must not read
  // as clean.
  it('does not call a run in a language without spell check clean', async () => {
    mockCheck.mockResolvedValue({ results: [], failed: 0 })
    renderDialog({ languageNote: { text: 'Spell check is not available for Turkish.', unsupported: true } })
    await userEvent.click(await screen.findByTestId('spellcheck-start'))

    expect(await screen.findByTestId('spellcheck-done-summary')).toHaveTextContent('No segments were checked.')
    expect(screen.getByTestId('spellcheck-language-note')).toHaveTextContent('Spell check is not available for Turkish.')
  })

  it('calls a clean run clean', async () => {
    mockCheck.mockResolvedValue({ results: [], failed: 0 })
    renderDialog()
    await userEvent.click(await screen.findByTestId('spellcheck-start'))
    expect(await screen.findByTestId('spellcheck-done-summary')).toHaveTextContent('No spelling issues found in 1 segment.')
  })

  it.each([
    [false, true],
    [true, false],
  ])('readOnly=%s → fix buttons offered: %s', async (readOnly, fixable) => {
    mockCheck.mockResolvedValue(finding)
    renderDialog({ readOnly })
    await userEvent.click(await screen.findByTestId('spellcheck-start'))
    expect(await screen.findByText('Error 1 of 1')).toBeInTheDocument()

    expect(screen.queryByTestId('spellcheck-change') !== null).toBe(fixable)
    expect(screen.queryByTestId('spellcheck-change-all') !== null).toBe(fixable)
    expect(screen.getByRole('button', { name: /ignore once/i })).toBeInTheDocument()
  })

  // Locked segments are skipped unless the user picks "All segments
  // (includes locked)". Segment 20 is locked.
  describe('locked segments', () => {
    const actions = (canWriteLocked: boolean) => ({
      canWriteLocked, counts: async () => ({ all: 0, nonlocked: 0, locked: 0 }), applyScope: vi.fn(), ignoreInProject: vi.fn(),
    })
    const withLocked = {
      segmentIds: [10, 20],
      filteredIndices: [0, 1],
      translationBySegment: new Map([
        [10, { id: 100, status: 'draft' }],
        [20, { id: 200, status: 'draft', locked: true }],
      ]),
      spellFixActions: actions(true),
    }

    it('opens on "Non-locked segments" and offers "All segments (includes locked)"', async () => {
      renderDialog(withLocked)
      expect(await screen.findByRole('radio', { name: /non-locked segments/i })).toBeChecked()
      const all = screen.getByRole('radio', { name: /all segments \(includes locked\)/i })
      expect(all).not.toBeChecked()
      expect(all).toBeEnabled()
    })

    it('counts the filtered segments, not all of them, in the "Matches current filter" hint', async () => {
      renderDialog({ ...withLocked, filterActive: true, filteredIndices: [1] })
      expect(await screen.findByText('1 segment visible · locked ones skipped')).toBeInTheDocument()
    })

    // Writing through a lock is for owners and admins, the roles that may
    // unlock. Everyone else sees the scope in place, disabled, with the reason.
    it('offers "All segments (includes locked)" only to owners and admins', async () => {
      renderDialog({ ...withLocked, spellFixActions: actions(false) })
      expect(await screen.findByRole('radio', { name: /all segments \(includes locked\)/i })).toBeDisabled()
      expect(screen.getByText('Owners and admins only')).toBeInTheDocument()
    })

    it('opened on "All segments" by someone who may not write locked rows, it falls back to non-locked', async () => {
      mockCheck.mockResolvedValue({ results: [], failed: 0 })
      renderDialog({ ...withLocked, spellFixActions: actions(false), initialScope: 'all' })
      expect(await screen.findByRole('radio', { name: /non-locked segments/i })).toBeChecked()
      await userEvent.click(screen.getByTestId('spellcheck-start'))
      await screen.findByText('Nothing left to review.')
      expect(mockCheck.mock.calls[0][1]).toEqual([100])
      expect(mockCheck.mock.calls[0][3]).toEqual({ includeLocked: false })
    })

    it('the default run checks no locked segment and does not ask for them', async () => {
      mockCheck.mockResolvedValue({ results: [], failed: 0 })
      renderDialog(withLocked)
      await userEvent.click(await screen.findByTestId('spellcheck-start'))
      await screen.findByText('Nothing left to review.')
      expect(mockCheck).toHaveBeenCalledTimes(1)
      expect(mockCheck.mock.calls[0][1]).toEqual([100])
      expect(mockCheck.mock.calls[0][3]).toEqual({ includeLocked: false })
    })

    it('"All segments" checks the locked segment and fixes it with include_locked', async () => {
      mockCheck.mockResolvedValue({ ...finding, results: [{ ...finding.results[0], translation_id: 200 }] })
      const onApply = vi.fn().mockResolvedValue(true)
      renderDialog({ ...withLocked, onApply })
      await userEvent.click(await screen.findByRole('radio', { name: /all segments \(includes locked\)/i }))
      await userEvent.click(screen.getByTestId('spellcheck-start'))
      expect(await screen.findByText('Error 1 of 1')).toBeInTheDocument()
      expect(mockCheck.mock.calls[0][1]).toEqual([100, 200])
      expect(mockCheck.mock.calls[0][3]).toEqual({ includeLocked: true })

      await userEvent.click(screen.getByTestId('spellcheck-change'))
      expect(onApply).toHaveBeenCalledWith(expect.objectContaining({ translationId: 200 }), 'Morgen', true)
    })
  })
})
