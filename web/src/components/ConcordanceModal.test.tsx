import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, act, fireEvent } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import ConcordanceModal from './ConcordanceModal'
import type { ConcordanceResponse } from '../api'
import { chipVariants } from '@/components/ui/chip'
import { cn } from '@/lib/utils'
import { HIGHLIGHT_TINT } from '../lib/text-highlight'
import { markTexts } from '../test/text-marks'

vi.mock('../api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../api')>()),
  concordanceSearch: vi.fn(),
}))

const { concordanceSearch } = await import('../api')
const mockSearch = vi.mocked(concordanceSearch)

function tmHit(source: string, target: string, targetRich?: string, sourceRich?: string): ConcordanceResponse {
  return {
    tm_matches: [{
      id: 1,
      source_language: 'en',
      target_language: 'de',
      source_text: source,
      target_text: target,
      source_rich_text: sourceRich,
      target_rich_text: targetRich,
      tm_name: 'Default TM',
    }],
    term_matches: [],
  } as unknown as ConcordanceResponse
}

// Arbitrary — the API is mocked, so the id only has to be non-null. Named so the
// call-args assertion below reads as "the project we passed in", not as magic 7.
const PROJECT_ID = 42
const SOURCE_LANG = 'en'
const TARGET_LANG = 'de'

function renderModal(initialQuery: string, overrides: Partial<{
  projectId: number | null
  sourceLanguage: string
  targetLanguage: string
  onInsert: (text: string) => void
  plainText: boolean
}> = {}) {
  return render(
    <ConcordanceModal
      open
      onClose={() => {}}
      // `??` won't do: null is a meaningful override (missing project context).
      projectId={overrides.projectId !== undefined ? overrides.projectId : PROJECT_ID}
      sourceLanguage={overrides.sourceLanguage ?? SOURCE_LANG}
      targetLanguage={overrides.targetLanguage ?? TARGET_LANG}
      onInsert={overrides.onInsert ?? (() => {})}
      plainText={overrides.plainText}
      initialQuery={initialQuery}
    />,
  )
}

describe('ConcordanceModal', () => {
  // Block body on purpose: `() => mockSearch.mockReset()` returns the mock, and
  // vitest treats a returned value as an async hook and waits on it.
  beforeEach(() => { mockSearch.mockReset() })

  // A work modal the user reads the grid behind, so it opts into dragging.
  // The drag itself is covered in ui/dialog.test.tsx.
  it('can be moved by its header', async () => {
    renderModal('')
    const header = (await screen.findByText('Concordance search')).closest('[data-slot="dialog-header"]')
    expect(header).toHaveAttribute('data-draggable', 'true')
  })

  it('auto-searches the phrase it was opened with', async () => {
    mockSearch.mockResolvedValue(tmHit('Reset your password.', 'Passwort zurücksetzen.'))
    renderModal('password')

    expect(await screen.findByText('Passwort zurücksetzen.')).toBeInTheDocument()
    expect(mockSearch).toHaveBeenCalledWith(PROJECT_ID, SOURCE_LANG, TARGET_LANG, 'password', { wholeWord: false, scope: 'both' })
  })

  it('does not fire a search when opened without a selection', async () => {
    renderModal('')
    await waitFor(() => expect(screen.getByPlaceholderText(/search tm/i)).toHaveValue(''))
    expect(mockSearch).not.toHaveBeenCalled()
    // No "No matches found" either — an empty box shouldn't look like a failed search.
    expect(screen.queryByText(/no matches found/i)).not.toBeInTheDocument()
  })

  // The linguist-role bug: the CAT editor couldn't resolve the project, so the
  // modal opened prefilled and did absolutely nothing — no request, no message.
  // Missing context must be visible, never silent.
  it('says so when project context is missing instead of silently doing nothing', async () => {
    renderModal('password', { projectId: null })

    expect(await screen.findByRole('alert')).toHaveTextContent(/missing its project context/i)
    expect(mockSearch).not.toHaveBeenCalled()
    expect(screen.queryByText(/no matches found/i)).not.toBeInTheDocument()
  })

  it('treats a missing language pair the same way', async () => {
    renderModal('password', { sourceLanguage: '' })

    expect(await screen.findByRole('alert')).toHaveTextContent(/missing its project context/i)
    expect(mockSearch).not.toHaveBeenCalled()
  })

  // A failed request and an empty TM are different answers — don't render the
  // second when the first happened.
  it('reports a failed request rather than showing "no matches"', async () => {
    // Deferred rejection, not mockRejectedValue / an async throw: those settle
    // the promise before the component's `await` attaches, and vitest counts the
    // gap as an unhandled rejection — failing the test even though the component
    // handles the error correctly. Rejecting after render puts the consumer first.
    let rejectSearch: (e: Error) => void = () => {}
    mockSearch.mockImplementation(() => new Promise<never>((_, rej) => { rejectSearch = rej }))
    renderModal('password')
    rejectSearch(new Error('network down'))

    expect(await screen.findByRole('alert')).toHaveTextContent(/search failed/i)
    expect(screen.queryByText(/no matches found/i)).not.toBeInTheDocument()
  })

  // The auto-search on open races whatever the user types next. If the slow
  // first response were allowed to land last, the linguist would watch their
  // results get replaced by the phrase they'd already moved on from.
  it('discards a superseded response that resolves after a newer search', async () => {
    const user = userEvent.setup()
    let releaseAutoSearch: (v: ConcordanceResponse) => void = () => {}
    mockSearch
      .mockImplementationOnce(() => new Promise<ConcordanceResponse>(res => { releaseAutoSearch = res }))
      .mockResolvedValueOnce(tmHit('Enable Two-Factor Authentication.', 'Zwei-Faktor-Authentifizierung aktivieren.'))

    renderModal('password')

    // Second, manual search resolves first. Enter is the path that reaches this
    // — the Search button is disabled while a request is in flight, so only the
    // keyboard can start a second search before the first has answered.
    const input = screen.getByPlaceholderText(/search tm/i)
    await user.clear(input)
    await user.type(input, 'authentication{Enter}')
    expect(await screen.findByText('Zwei-Faktor-Authentifizierung aktivieren.')).toBeInTheDocument()

    // Now the stale auto-search finally answers. `act` is load-bearing: it
    // flushes the promise's continuation and the resulting render. A bare
    // `waitFor(() => expect(stale).not.toBeInTheDocument())` passes on its first
    // synchronous check — the stale text was never rendered — so the assertion
    // would hold even with the seq guards removed.
    await act(async () => {
      releaseAutoSearch(tmHit('Reset your password.', 'Passwort zurücksetzen.'))
    })

    expect(screen.queryByText('Passwort zurücksetzen.'), 'stale response must not paint').not.toBeInTheDocument()
    expect(screen.getByText('Zwei-Faktor-Authentifizierung aktivieren.')).toBeInTheDocument()
  })

  // Reopening while a search is in flight bumps searchSeq, which orphans that
  // request's seq-guarded `finally` — nothing else would ever clear `loading`.
  it('does not leave the Search button stuck on "Searching…" after a reopen', async () => {
    mockSearch.mockImplementation(() => new Promise<ConcordanceResponse>(() => {}))
    const { rerender } = renderModal('password')

    // In flight: button is disabled and reads "Searching…".
    await waitFor(() => expect(screen.getByRole('button', { name: /searching/i })).toBeDisabled())

    // Reopen with no selection — the reset runs, and runSearch('') early-returns.
    rerender(
      <ConcordanceModal
        open
        onClose={() => {}}
        projectId={PROJECT_ID}
        sourceLanguage={SOURCE_LANG}
        targetLanguage={TARGET_LANG}
        onInsert={() => {}}
        initialQuery=""
      />,
    )

    const search = await screen.findByRole('button', { name: /^search$/i })
    expect(search, 'a typed query must be searchable again').toBeDisabled() // empty query
    await userEvent.setup().type(screen.getByPlaceholderText(/search tm/i), 'password')
    expect(screen.getByRole('button', { name: /^search$/i })).toBeEnabled()
  })

  // runSearch's identity changes with projectId/language. If the reset effect
  // depended on it, a prop change mid-session would wipe what the user typed.
  it('keeps the typed query when a language prop changes while open', async () => {
    mockSearch.mockResolvedValue(tmHit('Reset your password.', 'Passwort zurücksetzen.'))
    const { rerender } = renderModal('password')
    await screen.findByText('Passwort zurücksetzen.')

    const input = screen.getByPlaceholderText(/search tm/i)
    await userEvent.setup().clear(input)
    await userEvent.setup().type(input, 'authentication')

    rerender(
      <ConcordanceModal
        open
        onClose={() => {}}
        projectId={PROJECT_ID}
        sourceLanguage={SOURCE_LANG}
        targetLanguage="fr"
        onInsert={() => {}}
        initialQuery="password"
      />,
    )

    expect(input, 'the language change must not reset the query').toHaveValue('authentication')
  })

  it('shows a term status as the shared chip in its status colour', async () => {
    mockSearch.mockResolvedValue({
      tm_matches: [],
      term_matches: [{ id: 1, source_term: 'password', target_term: 'Kennwort', status: 'forbidden', notes: '', term_base_name: 'Glossary' }],
    })
    renderModal('password')
    await userEvent.click(await screen.findByRole('tab', { name: /^Terminology/ }))

    const label = await screen.findByText('Forbidden')
    expect(label).toHaveAttribute('data-slot', 'chip')
    expect(label.className).toBe(cn(chipVariants({ color: 'red', size: 'small' })))
  })

  it('marks a pending TM entry, and only that one', async () => {
    const res = tmHit('Reset your password.', 'Passwort zurücksetzen.')
    res.tm_matches = [
      { ...res.tm_matches[0], id: 1, status: 'pending' },
      { ...res.tm_matches[0], id: 2, target_text: 'Kennwort zurücksetzen.', status: 'confirmed' },
    ]
    mockSearch.mockResolvedValue(res)
    renderModal('Reset your password.')

    await screen.findByText('Kennwort zurücksetzen.')
    expect(screen.getAllByTestId('tm-entry-pending')).toHaveLength(1)
    expect(screen.getByTestId('tm-entry-pending').closest('[class*="rounded-lg"]')).toHaveTextContent('Passwort zurücksetzen.')
  })

  it('marks a TM entry from the reverse language pair, and only that one', async () => {
    const res = tmHit('Reset your password.', 'Passwort zurücksetzen.')
    res.tm_matches = [
      { ...res.tm_matches[0], id: 1, reversed: true },
      { ...res.tm_matches[0], id: 2, target_text: 'Kennwort zurücksetzen.' },
    ]
    mockSearch.mockResolvedValue(res)
    renderModal('Reset your password.')

    await screen.findByText('Kennwort zurücksetzen.')
    expect(screen.getAllByTestId('tm-entry-reversed')).toHaveLength(1)
    expect(screen.getByTestId('tm-entry-reversed').closest('[class*="rounded-lg"]')).toHaveTextContent('Passwort zurücksetzen.')
  })

  // A plain-text file stores no tags, so a match's XLIFF markup would land as
  // literal text and be exported.
  describe('inserting a tagged match', () => {
    const rich = '<g id="1" ctype="bold">Passwort</g> zurücksetzen.'
    for (const [plainText, want] of [[false, rich], [true, 'Passwort zurücksetzen.']] as const) {
      it(`inserts ${plainText ? 'the plain target in a plain-text file' : 'the rich target'}`, async () => {
        mockSearch.mockResolvedValue(tmHit('Reset your password.', 'Passwort zurücksetzen.', rich))
        const onInsert = vi.fn()
        renderModal('Reset your password.', { onInsert, plainText })
        fireEvent.click(await screen.findByText('Source', { selector: 'p' }))
        expect(onInsert).toHaveBeenCalledWith(want)
      })
    }
  })

  // A tagged entry renders its tags as chips; the searched phrase is still
  // marked in the source and in the target.
  it('marks the searched phrase in a tagged source and target', async () => {
    mockSearch.mockResolvedValue(tmHit(
      'Turn Bluetooth on.', 'Bluetooth einschalten.',
      '<g id="1" ctype="bold">Bluetooth</g> einschalten.',
      'Turn <g id="1" ctype="bold">Bluetooth</g> on.',
    ))
    renderModal('bluetooth')
    const sourceColumn = (await screen.findByText('Source', { selector: 'p' })).parentElement!
    const targetColumn = screen.getByText(/^Target/, { selector: 'p' }).parentElement!
    await waitFor(() => expect(sourceColumn.querySelector('.xliff-tag')).not.toBeNull())
    expect(targetColumn.querySelector('.xliff-tag')).not.toBeNull()
    expect(markTexts(sourceColumn, `span.${HIGHLIGHT_TINT}`)).toEqual(['Bluetooth'])
    expect(markTexts(targetColumn, `span.${HIGHLIGHT_TINT}`)).toEqual(['Bluetooth'])
  })

  describe('Whole words', () => {
    const marked = () => [...document.querySelectorAll('mark')].map(m => m.textContent)

    it('is off by default; turning it on re-runs the search and marks only whole words', async () => {
      mockSearch.mockResolvedValue(tmHit('Keep your chin up while watching', 'Ánimo'))
      renderModal('chin')
      await screen.findByText('Ánimo')
      expect(screen.getByRole('checkbox', { name: 'Whole words' })).not.toBeChecked()
      // Substring mode marks "chin" inside "watching" too.
      expect(marked()).toEqual(['chin', 'chin'])

      await userEvent.click(screen.getByRole('checkbox', { name: 'Whole words' }))

      await waitFor(() => expect(mockSearch).toHaveBeenLastCalledWith(PROJECT_ID, SOURCE_LANG, TARGET_LANG, 'chin', { wholeWord: true, scope: 'both' }))
      await waitFor(() => expect(marked()).toEqual(['chin']))
    })

    it('re-runs when ticked while the first search is still running, and drops the stale reply', async () => {
      let resolveFirst!: (v: ConcordanceResponse) => void
      mockSearch.mockImplementationOnce(() => new Promise(r => { resolveFirst = r }))
      mockSearch.mockResolvedValueOnce(tmHit('Keep your chin up', 'Ánimo'))
      renderModal('chin')
      await waitFor(() => expect(mockSearch).toHaveBeenCalledTimes(1))

      await userEvent.click(screen.getByRole('checkbox', { name: 'Whole words' }))

      await waitFor(() => expect(mockSearch).toHaveBeenCalledTimes(2))
      expect(mockSearch.mock.calls[1][4]).toEqual({ wholeWord: true, scope: 'both' })
      expect(await screen.findByText('Ánimo')).toBeInTheDocument()
      await act(async () => resolveFirst(tmHit('Continue watching', 'Seguir viendo')))
      expect(screen.queryByText('Seguir viendo')).not.toBeInTheDocument()
    })

    it('marks the hit when the typed query has spaces around it', async () => {
      mockSearch.mockResolvedValue(tmHit('Keep your chin up', 'Ánimo'))
      renderModal('')
      await userEvent.click(screen.getByRole('checkbox', { name: 'Whole words' }))
      await userEvent.type(screen.getByPlaceholderText(/search tm/i), ' chin {Enter}')
      await screen.findByText('Ánimo')
      expect(mockSearch).toHaveBeenLastCalledWith(PROJECT_ID, SOURCE_LANG, TARGET_LANG, 'chin', { wholeWord: true, scope: 'both' })
      expect(marked()).toEqual(['chin'])
    })

    it('stays on for the next searches while the dialog is open', async () => {
      mockSearch.mockResolvedValue(tmHit('Keep your chin up', 'Ánimo'))
      renderModal('')
      await userEvent.click(screen.getByRole('checkbox', { name: 'Whole words' }))
      expect(mockSearch).not.toHaveBeenCalled()

      const input = screen.getByPlaceholderText(/search tm/i)
      await userEvent.type(input, 'chin{Enter}')
      await screen.findByText('Ánimo')
      await userEvent.clear(input)
      await userEvent.type(input, 'up{Enter}')

      await waitFor(() => expect(mockSearch).toHaveBeenCalledTimes(2))
      expect(mockSearch.mock.calls.map(c => c[4])).toEqual([{ wholeWord: true, scope: 'both' }, { wholeWord: true, scope: 'both' }])
      expect(screen.getByRole('checkbox', { name: 'Whole words' })).toBeChecked()
    })
  })

  describe('Search in', () => {
    const scopeOption = (name: string) => screen.getByRole('radio', { name })
    const columns = async () => ({
      source: (await screen.findByText('Source', { selector: 'p' })).parentElement!,
      target: screen.getByText(/^Target/, { selector: 'p' }).parentElement!,
    })
    const marks = (el: HTMLElement) => [...el.querySelectorAll('mark')].map(m => m.textContent)

    it('is Both by default; each choice re-runs the search and marks only the searched side', async () => {
      mockSearch.mockResolvedValue(tmHit('A piece of cake', 'Ein piece Kuchen'))
      renderModal('piece')
      const { source, target } = await columns()
      expect(scopeOption('Both')).toBeChecked()
      expect([marks(source), marks(target)]).toEqual([['piece'], ['piece']])

      await userEvent.click(scopeOption('Source'))
      await waitFor(() => expect(mockSearch).toHaveBeenLastCalledWith(PROJECT_ID, SOURCE_LANG, TARGET_LANG, 'piece', { wholeWord: false, scope: 'source' }))
      expect([marks(source), marks(target)]).toEqual([['piece'], []])

      await userEvent.click(scopeOption('Target'))
      await waitFor(() => expect(mockSearch).toHaveBeenLastCalledWith(PROJECT_ID, SOURCE_LANG, TARGET_LANG, 'piece', { wholeWord: false, scope: 'target' }))
      expect([marks(source), marks(target)]).toEqual([[], ['piece']])
    })

    it('marks only the searched side on the Terminology tab', async () => {
      mockSearch.mockResolvedValue({
        tm_matches: [],
        term_matches: [{ id: 1, source_term: 'centerpiece', target_term: 'piece', status: 'approved', notes: '', term_base_name: 'Glossary' }],
      })
      renderModal('piece')
      await userEvent.click(await screen.findByRole('tab', { name: /^Terminology/ }))
      await userEvent.click(scopeOption('Target'))
      const source = screen.getByText('Source term').parentElement!
      const target = screen.getByText(/^Target term/).parentElement!
      await waitFor(() => expect([marks(source), marks(target)]).toEqual([[], ['piece']]))
    })

    it('combines with Whole words, and both stay for the next search', async () => {
      mockSearch.mockResolvedValue(tmHit('A piece of cake', 'Ein Kuchen'))
      renderModal('')
      await userEvent.click(scopeOption('Source'))
      await userEvent.click(screen.getByRole('checkbox', { name: 'Whole words' }))
      // Nothing searched yet, so there is nothing to run again.
      expect(mockSearch).not.toHaveBeenCalled()

      await userEvent.type(screen.getByPlaceholderText(/search tm/i), 'piece{Enter}')
      await screen.findByText('Ein Kuchen')
      expect(mockSearch.mock.calls.map(c => c[4])).toEqual([{ wholeWord: true, scope: 'source' }])
    })

    it('re-runs when changed while the first search is still running, and drops the stale reply', async () => {
      let resolveFirst!: (v: ConcordanceResponse) => void
      mockSearch.mockImplementationOnce(() => new Promise(r => { resolveFirst = r }))
      mockSearch.mockResolvedValueOnce(tmHit('A piece of cake', 'Ein Kuchen'))
      renderModal('piece')
      await waitFor(() => expect(mockSearch).toHaveBeenCalledTimes(1))

      await userEvent.click(scopeOption('Source'))

      expect(await screen.findByText('Ein Kuchen')).toBeInTheDocument()
      await act(async () => resolveFirst(tmHit('Start now', 'Empiece ya')))
      expect(screen.queryByText('Empiece ya')).not.toBeInTheDocument()
    })
  })
})
