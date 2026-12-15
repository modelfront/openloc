import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expectTooltip } from '@/test/tooltip'
import { toast } from 'sonner'
import { ApiError } from '../../api/request'
import { DEFAULT_FILTERS } from '../../lib/segment-filters'
import type { EditorSearchState } from '../../hooks/useEditorRows'
import {
  NONE_SKIPPED, find, renderToolbar, findField, replaceField, btn, openStrip, search,
  stripTarget, attachStripTarget, detachStripTarget,
} from '../../test/editor-toolbar'

vi.mock('sonner', () => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() },
}))

const mockFindMatches = vi.fn()
const mockFindReplace = vi.fn()
const mockReplaceOne = vi.fn()
const mockGetEditorEdits = vi.fn()
vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  findMatches: (...args: unknown[]) => mockFindMatches(...args),
  findReplace: (...args: unknown[]) => mockFindReplace(...args),
  replaceOne: (...args: unknown[]) => mockReplaceOne(...args),
  getEditorEdits: (...args: unknown[]) => mockGetEditorEdits(...args),
}))

const OPTS = { caseSensitive: false, includeLocked: false }

beforeEach(() => {
  vi.clearAllMocks()
  mockFindMatches.mockReset()
  mockFindReplace.mockReset()
  mockReplaceOne.mockReset()
  mockGetEditorEdits.mockReset()
  attachStripTarget()
})

afterEach(detachStripTarget)

describe('Find and replace strip', () => {
  it('opens into the strip target with the Find and Replace fields and buttons', async () => {
    const user = userEvent.setup()
    renderToolbar()
    expect(screen.queryByTestId('find-replace-bar')).toBeNull()
    await openStrip(user)
    expect(stripTarget()).toContainElement(screen.getByTestId('find-replace-bar'))
    expect(findField()).toHaveAttribute('placeholder', 'Find...')
    expect(replaceField()).toBeInTheDocument()
    for (const name of ['Find', 'Find All', 'Replace', 'Replace all']) expect(btn(name)).toBeInTheDocument()
  })

  it('closing the strip keeps the search on', async () => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar()
    await search(user, 'hello')
    await openStrip(user)
    expect(screen.queryByTestId('find-replace-bar')).toBeNull()
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, searchText: 'hello' })
    await openStrip(user)
    expect(findField()).toHaveValue('hello')
  })

  it('closing the strip takes the find highlight off', async () => {
    mockFindMatches.mockResolvedValue({ matches: 1, segments: 1, translation_ids: [10] })
    const user = userEvent.setup()
    renderToolbar()
    await search(user, 'hello')
    await user.click(btn('Find All'))
    await waitFor(() => expect(find.onHighlight).toHaveBeenLastCalledWith('hello'))
    await user.click(btn('Close (the search stays on)'))
    expect(find.onHighlight).toHaveBeenLastCalledWith(null)
  })

  it('Escape in the strip closes it and keeps the search on', async () => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar()
    await search(user, 'hello')
    await user.click(findField())
    await user.keyboard('{Escape}')
    expect(screen.queryByTestId('find-replace-bar')).toBeNull()
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, searchText: 'hello' })
  })

  it('Find calls findMatches with the committed search and shows the match count', async () => {
    mockFindMatches.mockResolvedValue({ matches: 3, segments: 2, translation_ids: [10, 20] })
    const user = userEvent.setup()
    renderToolbar()
    await search(user, 'hello')
    await user.click(btn('Find'))
    await waitFor(() => expect(mockFindMatches).toHaveBeenCalledWith(42, 'hello', OPTS, undefined))
    expect(await screen.findByTestId('match-count')).toHaveTextContent('1/2')
    expect(find.onScrollToTranslation).toHaveBeenCalledWith(10)
  })

  it('Find with zero matches toasts and shows no count', async () => {
    mockFindMatches.mockResolvedValue({ matches: 0, segments: 0, translation_ids: [] })
    const user = userEvent.setup()
    renderToolbar()
    await search(user, 'nonexistent')
    await user.click(btn('Find'))
    await waitFor(() => expect(toast.info).toHaveBeenCalledWith('No matches found'))
    expect(screen.queryByTestId('match-count')).toBeNull()
  })

  it('the match count clears when the search text changes', async () => {
    mockFindMatches.mockResolvedValue({ matches: 3, segments: 2, translation_ids: [10, 20] })
    const user = userEvent.setup()
    renderToolbar()
    await search(user, 'hello')
    await user.click(btn('Find'))
    expect(await screen.findByTestId('match-count')).toBeInTheDocument()

    await user.type(findField(), 'x')
    await user.keyboard('{Enter}')
    expect(screen.queryByTestId('match-count')).toBeNull()
  })

  // The first Enter commits the search (the grid filters on it); a second
  // Enter on the same text finds the next match.
  it('the first Enter commits the search, the second finds and highlights', async () => {
    mockFindMatches.mockResolvedValue({ matches: 3, segments: 2, translation_ids: [10, 20] })
    const user = userEvent.setup()
    const { onChange } = renderToolbar()
    await search(user, 'password')
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, searchText: 'password' })
    expect(mockFindMatches).not.toHaveBeenCalled()

    await user.keyboard('{Enter}')
    await waitFor(() => expect(find.onHighlight).toHaveBeenCalledWith('password'))
    expect(await screen.findByTestId('match-count')).toHaveTextContent('1/2')
  })

  it('Match case is sent to Find', async () => {
    mockFindMatches.mockResolvedValue({ matches: 1, segments: 1, translation_ids: [10] })
    const user = userEvent.setup()
    const { onChange } = renderToolbar()
    await openStrip(user)
    const aa = screen.getByTestId('segment-search-case')
    expect(aa).toHaveAttribute('aria-pressed', 'false')
    await user.click(aa)
    expect(aa).toHaveAttribute('aria-pressed', 'true')
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, caseSensitive: true })

    await user.type(findField(), 'Hello')
    await user.keyboard('{Enter}')
    await user.click(btn('Find'))
    await waitFor(() => expect(mockFindMatches).toHaveBeenCalledWith(42, 'Hello', { ...OPTS, caseSensitive: true }, undefined))
    expect(await screen.findByTestId('match-count')).toHaveTextContent('1/1')
  })

  it('Find All highlights, deactivates the row and counts the matches', async () => {
    mockFindMatches.mockResolvedValue({ matches: 5, segments: 3, translation_ids: [10, 20, 30] })
    const user = userEvent.setup()
    renderToolbar()
    await search(user, 'hello')
    await user.click(btn('Find All'))
    await waitFor(() => expect(find.onDeactivate).toHaveBeenCalled())
    expect(find.onHighlight).toHaveBeenLastCalledWith('hello')
    // Find All does not land on a match, so there is no position.
    expect(await screen.findByTestId('match-count')).toHaveTextContent('3 matches')
  })

  it('Replace stays disabled until Find lands on a match', async () => {
    mockFindMatches.mockResolvedValue({ matches: 3, segments: 2, translation_ids: [10, 20] })
    const user = userEvent.setup()
    renderToolbar()
    await search(user, 'hello')
    expect(btn('Replace')).toBeDisabled()

    await user.click(btn('Find All'))
    expect(await screen.findByTestId('match-count')).toHaveTextContent('2 matches')
    expect(btn('Replace')).toBeDisabled()

    await user.click(btn('Find'))
    await waitFor(() => expect(btn('Replace')).toBeEnabled())
  })

  it('Enter in Replace replaces the current match only', async () => {
    mockFindMatches.mockResolvedValue({ matches: 2, segments: 2, translation_ids: [10, 20] })
    mockReplaceOne.mockResolvedValue({ ...NONE_SKIPPED, replaced: 1, segments: 1 })
    const user = userEvent.setup()
    renderToolbar()
    await search(user, 'hello')
    await user.click(btn('Find'))
    expect(await screen.findByTestId('match-count')).toHaveTextContent('1/2')

    await user.type(replaceField(), 'world')
    await user.keyboard('{Enter}')
    await waitFor(() => expect(mockReplaceOne).toHaveBeenCalledWith(42, 'hello', 'world', OPTS, 10))
    expect(mockFindReplace).not.toHaveBeenCalled()
    // The replaced match leaves the list; the next one is current.
    await waitFor(() => expect(screen.getByTestId('match-count')).toHaveTextContent('1/1'))
    expect(find.onScrollToTranslation).toHaveBeenLastCalledWith(20)
  })

  it('Replace all calls findReplace, toasts and calls onComplete, without a Find', async () => {
    mockFindReplace.mockResolvedValue({ ...NONE_SKIPPED, replaced: 2, segments: 2 })
    const user = userEvent.setup()
    renderToolbar()
    await search(user, 'hello')
    await user.type(replaceField(), 'world')
    await user.click(btn('Replace all'))
    await waitFor(() => expect(mockFindReplace).toHaveBeenCalledWith(42, 'hello', 'world', OPTS, undefined))
    await waitFor(() => expect(toast.success).toHaveBeenCalled())
    expect(find.onComplete).toHaveBeenCalled()
    expect(mockFindMatches).not.toHaveBeenCalled()
  })

  // A space is something to find and replace, for example with a
  // non-breaking space.
  it('Find and Replace all work on a search of a single space', async () => {
    mockFindMatches.mockResolvedValue({ matches: 2, segments: 1, translation_ids: [10] })
    mockFindReplace.mockResolvedValue({ ...NONE_SKIPPED, replaced: 2, segments: 1 })
    const user = userEvent.setup()
    const { onChange } = renderToolbar()
    await search(user, ' ')
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, searchText: ' ' })
    await user.click(btn('Find'))
    await waitFor(() => expect(mockFindMatches).toHaveBeenCalledWith(42, ' ', OPTS, undefined))
    await user.type(replaceField(), '\u00A0')
    await user.click(btn('Replace all'))
    await waitFor(() => expect(mockFindReplace).toHaveBeenCalledWith(42, ' ', '\u00A0', OPTS, undefined))
  })

  it('Replace all hands the reopen flag to onComplete', async () => {
    mockFindReplace.mockResolvedValue({ ...NONE_SKIPPED, replaced: 1, segments: 1, taskReopened: true })
    const user = userEvent.setup()
    renderToolbar()
    await search(user, 'old')
    await user.click(btn('Replace all'))
    await waitFor(() => expect(find.onComplete).toHaveBeenCalledWith(expect.objectContaining({ reopenedJobs: [42] })))
  })

  it('Replace all that writes nothing warns with the reasons', async () => {
    mockFindReplace.mockResolvedValue({ ...NONE_SKIPPED, replaced: 0, segments: 0, locked: 2 })
    const user = userEvent.setup()
    renderToolbar()
    await search(user, 'old')
    await user.click(btn('Replace all'))
    await waitFor(() => expect(toast.warning).toHaveBeenCalledWith('Replaced 0 occurrences in 0 segments · 2 locked'))
    expect(toast.success).not.toHaveBeenCalled()
  })

  it('a task-lock refusal goes to onTaskLocked, not a generic error toast', async () => {
    const err = new ApiError(409, 'This task has an error.', { error: { code: 'task_errored', message: 'This task has an error.' } })
    mockFindReplace.mockRejectedValue(err)
    const onTaskLocked = vi.fn()
    const user = userEvent.setup()
    renderToolbar({ findProps: { onTaskLocked } })
    await search(user, 'old')
    await user.click(btn('Replace all'))
    await waitFor(() => expect(onTaskLocked).toHaveBeenCalledWith(err, 42))
    expect(toast.error).not.toHaveBeenCalled()
    expect(find.onComplete).not.toHaveBeenCalled()
  })

  // A task that cannot be edited still searches, but offers no replace.
  it('readOnly: Find stays, the Replace field and both replace buttons are gone', async () => {
    const user = userEvent.setup()
    renderToolbar({ findProps: { readOnly: true } })
    await openStrip(user)
    expect(findField()).toBeInTheDocument()
    expect(btn('Find')).toBeInTheDocument()
    expect(btn('Find All')).toBeInTheDocument()
    expect(screen.queryByPlaceholderText('Replace...')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Replace' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Replace all' })).toBeNull()
  })
})

describe('In selection', () => {
  const box = () => screen.getByTestId('find-in-selection')

  it('is not offered without a selection', async () => {
    const user = userEvent.setup()
    renderToolbar()
    await openStrip(user)
    expect(screen.queryByTestId('find-in-selection')).toBeNull()
  })

  it('limits Find and Replace all to the selected rows', async () => {
    mockFindMatches.mockResolvedValue({ matches: 1, segments: 1, translation_ids: [20] })
    mockFindReplace.mockResolvedValue({ ...NONE_SKIPPED, replaced: 1, segments: 1 })
    const user = userEvent.setup()
    renderToolbar({ findProps: { selectedIds: [20, 30], inSelectionRequest: 1 } })
    await search(user, 'old')
    expect(box()).toBeChecked()
    expect(screen.getByText('In selection (2)')).toBeInTheDocument()
    await user.click(btn('Find'))
    await waitFor(() => expect(mockFindMatches).toHaveBeenCalledWith(42, 'old', OPTS, [20, 30]))
    await user.type(replaceField(), 'new')
    await user.click(btn('Replace all'))
    await waitFor(() => expect(mockFindReplace).toHaveBeenCalledWith(42, 'old', 'new', OPTS, [20, 30]))
  })

  it('unticking it searches the whole job again', async () => {
    mockFindMatches.mockResolvedValue({ matches: 1, segments: 1, translation_ids: [20] })
    const user = userEvent.setup()
    renderToolbar({ findProps: { selectedIds: [20], inSelectionRequest: 1 } })
    await search(user, 'old')
    await user.click(box())
    expect(box()).not.toBeChecked()
    await user.click(btn('Find'))
    await waitFor(() => expect(mockFindMatches).toHaveBeenCalledWith(42, 'old', OPTS, undefined))
  })

  it('never widens to the whole job when the selection empties', async () => {
    const user = userEvent.setup()
    const { rerender } = renderToolbar({ findProps: { selectedIds: [20], inSelectionRequest: 1 } })
    rerender({ findProps: { selectedIds: [], inSelectionRequest: 1 } })
    await search(user, 'old')
    // Still ticked and still shown, so it can be unticked.
    expect(box()).toBeChecked()
    await user.click(btn('Find'))
    await user.type(replaceField(), 'new')
    await user.click(btn('Replace all'))
    expect(mockFindMatches).not.toHaveBeenCalled()
    expect(mockFindReplace).not.toHaveBeenCalled()
    expect(toast.warning).toHaveBeenCalledWith(expect.stringMatching(/no selected segments/i))
  })

  it('is off again when the strip opens again', async () => {
    mockFindMatches.mockResolvedValue({ matches: 1, segments: 1, translation_ids: [20] })
    const user = userEvent.setup()
    renderToolbar({ findProps: { selectedIds: [20], inSelectionRequest: 1 } })
    await search(user, 'old')
    expect(box()).toBeChecked()
    await openStrip(user)
    await openStrip(user)
    expect(box()).not.toBeChecked()
    await user.click(btn('Find'))
    await waitFor(() => expect(mockFindMatches).toHaveBeenCalledWith(42, 'old', OPTS, undefined))
  })

  it('the selection bar\'s request ticks it', async () => {
    const user = userEvent.setup()
    const { rerender } = renderToolbar({ findProps: { selectedIds: [20] } })
    await openStrip(user)
    expect(box()).not.toBeChecked()
    rerender({ findProps: { selectedIds: [20], inSelectionRequest: 1 } })
    await waitFor(() => expect(box()).toBeChecked())
  })
})

// Locked segments are left out of find and replace unless the user turns
// "Include locked" on.
describe('Include locked', () => {
  const lock = () => screen.getByTestId('find-include-locked')

  it('starts off and sends includeLocked false to find and replace all', async () => {
    mockFindMatches.mockResolvedValue({ matches: 1, segments: 1, translation_ids: [10] })
    mockFindReplace.mockResolvedValue({ ...NONE_SKIPPED, replaced: 1, segments: 1 })
    const user = userEvent.setup()
    renderToolbar()
    await search(user, 'old')
    expect(lock()).toHaveAttribute('aria-pressed', 'false')
    await user.click(btn('Find'))
    await waitFor(() => expect(mockFindMatches).toHaveBeenCalledWith(42, 'old', OPTS, undefined))
    await user.type(replaceField(), 'new')
    await user.click(btn('Replace all'))
    await waitFor(() => expect(mockFindReplace).toHaveBeenCalledWith(42, 'old', 'new', OPTS, undefined))
  })

  it('is off again when the strip opens again', async () => {
    const user = userEvent.setup()
    renderToolbar({ findProps: { canReplaceLocked: true } })
    await search(user, 'old')
    await user.click(lock())
    expect(lock()).toHaveAttribute('aria-pressed', 'true')
    await openStrip(user)
    await openStrip(user)
    expect(lock()).toHaveAttribute('aria-pressed', 'false')
  })

  it('on, sends includeLocked true to find, replace and replace all', async () => {
    mockFindMatches.mockResolvedValue({ matches: 2, segments: 2, translation_ids: [10, 20] })
    mockReplaceOne.mockResolvedValue({ ...NONE_SKIPPED, replaced: 1, segments: 1 })
    mockFindReplace.mockResolvedValue({ ...NONE_SKIPPED, replaced: 1, segments: 1 })
    const user = userEvent.setup()
    renderToolbar({ findProps: { canReplaceLocked: true } })
    await search(user, 'old')
    await user.click(lock())
    expect(lock()).toHaveAttribute('aria-pressed', 'true')
    const opts = { caseSensitive: false, includeLocked: true }

    await user.click(btn('Find'))
    await waitFor(() => expect(mockFindMatches).toHaveBeenCalledWith(42, 'old', opts, undefined))
    expect(await screen.findByTestId('match-count')).toHaveTextContent('1/2')

    await user.type(replaceField(), 'new')
    await user.keyboard('{Enter}')
    await waitFor(() => expect(mockReplaceOne).toHaveBeenCalledWith(42, 'old', 'new', opts, 10))
    await user.click(btn('Replace all'))
    await waitFor(() => expect(mockFindReplace).toHaveBeenCalledWith(42, 'old', 'new', opts, undefined))
  })

  it('turning it on drops the matches found without it', async () => {
    mockFindMatches.mockResolvedValue({ matches: 2, segments: 2, translation_ids: [10, 20] })
    const user = userEvent.setup()
    renderToolbar()
    await search(user, 'old')
    await user.click(btn('Find'))
    expect(await screen.findByTestId('match-count')).toBeInTheDocument()
    await user.click(lock())
    expect(screen.queryByTestId('match-count')).toBeNull()
    expect(btn('Replace')).toBeDisabled()
  })

  it('tells a user who may not replace in locked segments that only owners and admins can', async () => {
    const user = userEvent.setup()
    renderToolbar()
    await openStrip(user)
    const label = 'Include locked (only an owner or admin can replace in them)'
    expect(lock()).toHaveAccessibleName(label)
    await user.hover(lock())
    expect(await screen.findByText(label)).toBeInTheDocument()
  })

  it('an owner or admin sees the plain label', async () => {
    const user = userEvent.setup()
    renderToolbar({ findProps: { canReplaceLocked: true } })
    await openStrip(user)
    expect(lock()).toHaveAccessibleName('Include locked')
    await user.hover(lock())
    expect(await screen.findByText('Include locked')).toBeInTheDocument()
  })
})

describe('the Find field is the grid search', () => {
  it('commits the text on Enter', async () => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar({ initial: { statuses: ['approved'] } })
    await openStrip(user)
    await user.type(findField(), 'hello')
    // Typing alone does not filter the grid.
    expect(onChange).not.toHaveBeenCalled()
    await user.keyboard('{Enter}')
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, statuses: ['approved'], searchText: 'hello' })
  })

  it('commits the text on blur', async () => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar()
    await openStrip(user)
    await user.type(findField(), 'hello')
    await user.click(document.body)
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, searchText: 'hello' })
  })

  it('✕ clears only the search text and keeps the other filters', async () => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar({ initial: { searchText: 'hello', statuses: ['approved'], caseSensitive: true } })
    await openStrip(user)
    expect(findField()).toHaveValue('hello')
    await user.click(screen.getByTestId('segment-search-clear'))
    expect(findField()).toHaveValue('')
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, searchText: '', statuses: ['approved'], caseSensitive: true })
  })

  it('the ✕ stays out of the tab order, like the native search clear', async () => {
    const user = userEvent.setup()
    renderToolbar({ initial: { searchText: 'hello' } })
    await openStrip(user)
    expect(screen.getByTestId('segment-search-clear')).toHaveAttribute('tabindex', '-1')
  })

  it('shows the field as invalid for a broken regex draft', async () => {
    const user = userEvent.setup()
    renderToolbar({ initial: { useRegex: true } })
    await openStrip(user)
    await user.type(findField(), '(')
    expect(findField()).toHaveAttribute('aria-invalid', 'true')
    await user.type(findField(), 'a)')
    expect(findField()).toHaveAttribute('aria-invalid', 'false')
  })

  it('with Regex on, Find, Find All, Replace and Replace all are off', async () => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar({ initial: { searchText: 'hello' } })
    await openStrip(user)
    expect(btn('Find')).toBeEnabled()
    await user.click(screen.getByTestId('segment-search-regex'))
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, searchText: 'hello', useRegex: true })
    for (const name of ['Find', 'Find All', 'Replace', 'Replace all']) expect(btn(name)).toBeDisabled()
  })

  it('searching the source only turns Find, Find All, Replace and Replace all off', async () => {
    mockFindMatches.mockResolvedValue({ matches: 1, segments: 1, translation_ids: [10] })
    const user = userEvent.setup()
    renderToolbar({ initial: { searchText: 'hello' } })
    await openStrip(user)
    await user.click(screen.getByTestId('segment-search-target'))
    for (const name of ['Find', 'Find All', 'Replace', 'Replace all']) expect(btn(name)).toBeDisabled()
    // Enter still commits, but no longer runs a find in the translations.
    await user.click(findField())
    await user.keyboard('{Enter}')
    expect(mockFindMatches).not.toHaveBeenCalled()
  })

  it('the language-code toggles show the job\'s codes and keep at least one side on', async () => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar()
    await openStrip(user)
    const source = screen.getByTestId('segment-search-source')
    const target = screen.getByTestId('segment-search-target')
    expect(source).toHaveTextContent('en')
    expect(target).toHaveTextContent('de')
    expect(source).toHaveAttribute('aria-pressed', 'true')
    expect(target).toHaveAttribute('aria-pressed', 'true')

    await user.click(target)
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, searchTarget: false })
    expect(target).toHaveAttribute('aria-pressed', 'false')
    expect(source).toHaveAccessibleName('Searching the source only (EN-US)')

    // The source is the last side on: it stays on.
    onChange.mockClear()
    await user.click(source)
    expect(onChange).not.toHaveBeenCalled()
    expect(source).toHaveAttribute('aria-pressed', 'true')

    await user.click(target)
    expect(onChange).toHaveBeenLastCalledWith(DEFAULT_FILTERS)
  })

  it('shows whole locales when both sides share a base language', async () => {
    const user = userEvent.setup()
    renderToolbar({ sourceLanguage: 'en-US', targetLanguage: 'en-GB' })
    await openStrip(user)
    expect(screen.getByTestId('segment-search-source')).toHaveTextContent('en-US')
    expect(screen.getByTestId('segment-search-target')).toHaveTextContent('en-GB')
  })
})

describe('focus requests', () => {
  it('a Find request opens the strip and focuses the Find field', async () => {
    const { rerender } = renderToolbar({ initial: { searchText: 'hello' } })
    expect(screen.queryByTestId('find-replace-bar')).toBeNull()
    rerender({ initial: { searchText: 'hello' }, focusRequest: { field: 'find', n: 1 } })
    await waitFor(() => expect(findField()).toHaveFocus())
    expect(stripTarget()).toContainElement(findField())
  })

  it('a Replace request opens the strip and focuses the Replace field', async () => {
    const { rerender } = renderToolbar()
    rerender({ focusRequest: { field: 'replace', n: 1 } })
    await waitFor(() => expect(replaceField()).toHaveFocus())
  })
})

describe('filter pills', () => {
  const pill = (name: string) => screen.getByRole('button', { name })
  const comments = () => screen.getByTestId('segment-filter-comments')

  it('Commented toggles on and off without disturbing other filters', async () => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar({ initial: { statuses: ['approved'] } })
    expect(comments()).toHaveAccessibleName('Commented')
    expect(comments().textContent).toBe('')
    expect(comments()).toHaveAttribute('aria-pressed', 'false')
    await user.click(comments())
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, statuses: ['approved'], hasComments: true })
    expect(comments()).toHaveAttribute('aria-pressed', 'true')
    await user.click(comments())
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, statuses: ['approved'], hasComments: false })
  })

  it('Has note toggles on and off without disturbing other filters, and is not counted on the More filters icon', async () => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar({ initial: { statuses: ['approved'] } })
    const notes = () => screen.getByTestId('segment-filter-notes')
    expect(notes()).toHaveAccessibleName('Has note')
    expect(notes().textContent).toBe('')
    expect(notes()).toHaveAttribute('aria-pressed', 'false')
    await user.click(notes())
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, statuses: ['approved'], hasNotes: true })
    expect(notes()).toHaveAttribute('aria-pressed', 'true')
    expect(screen.queryByTestId('segment-filter-count')).toBeNull()
    await user.click(notes())
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, statuses: ['approved'], hasNotes: false })
  })

  it('Commented is disabled and explains itself when comment counts failed to load', async () => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar({ commentCountsUnavailable: true })
    expect(comments()).toBeDisabled()
    // The reason shows on hover although the button itself takes no pointer.
    await user.hover(comments().parentElement!)
    expect(await screen.findByText(/couldn't be loaded/i)).toBeInTheDocument()
    await user.click(comments())
    expect(onChange).not.toHaveBeenCalled()
  })

  // Nothing checks that QA_OPTIONS lists every QAFilter value, so only this
  // test stops a pill disappearing.
  it.each([
    ['Errors', 'has_errors'],
    ['Warnings', 'has_warnings'],
    ['Info', 'has_info'],
    ['No issues', 'no_issues'],
    ['Ignored', 'ignored'],
  ] as const)('the %s pill selects %s', async (name, value) => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar()
    expect(pill(name)).toHaveAttribute('aria-pressed', 'false')
    await user.click(pill(name))
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, qaFilters: [value] })
  })

  it('a second QA pick adds to the first, and unpicking removes only that one', async () => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar({ initial: { qaFilters: ['has_errors'] } })
    expect(pill('Errors')).toHaveAttribute('aria-pressed', 'true')
    await user.click(pill('Warnings'))
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, qaFilters: ['has_errors', 'has_warnings'] })
    await user.click(pill('Errors'))
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, qaFilters: ['has_warnings'] })
    expect(pill('Errors')).toHaveAttribute('aria-pressed', 'false')
    expect(pill('Warnings')).toHaveAttribute('aria-pressed', 'true')
  })

  it('QA pills are disabled and explain themselves when the report failed to load', async () => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar({ qaReportUnavailable: true })
    expect(pill('Errors')).toBeDisabled()
    await expectTooltip(pill('Errors'), /couldn't be loaded/i)
    await user.click(pill('Errors'))
    expect(onChange).not.toHaveBeenCalled()
  })

  it('QA pills stay enabled when the report loaded', () => {
    renderToolbar()
    expect(pill('Errors')).toBeEnabled()
  })

  it('status pills show how many segments each status holds', () => {
    renderToolbar({ statusCounts: { untranslated: 0, pre_translated: 4, needs_review: 28, approved: 3, auto_approved: 0 } })
    expect(pill('Draft (28)')).toBeInTheDocument()
    expect(pill('Approved (3)')).toBeInTheDocument()
    expect(pill('Untranslated (0)')).toBeInTheDocument()
  })

  it('Clear resets every filter, the search included', async () => {
    const user = userEvent.setup()
    const { onChange } = renderToolbar({
      initial: { searchText: 'dry', statuses: ['approved'], origins: ['mt'], qaFilters: ['has_errors', 'ignored'], hasComments: true, hasNotes: true, locked: 'locked' },
    })
    await user.click(screen.getByTestId('segment-filter-clear'))
    expect(onChange).toHaveBeenLastCalledWith(DEFAULT_FILTERS)
    expect(screen.queryByTestId('segment-filter-clear')).toBeNull()
    expect(comments()).toHaveAttribute('aria-pressed', 'false')
  })

  it('groups are separated by a divider: find | status | origin | QA | Commented Has note | more', () => {
    renderToolbar()
    const row = screen.getByTestId('segment-filter-toggle').parentElement!
    const kinds = [...row.children].map(el =>
      el.getAttribute('data-slot') === 'vertical-divider' ? '|'
        : el.querySelector('[data-testid="find-strip-toggle"]') ? 'find'
          : el.textContent?.includes('Untranslated') ? 'status'
            : el.textContent?.includes('File import') ? 'origin'
              : el.textContent?.includes('No issues') ? 'qa'
                : el.querySelector('[data-testid="segment-filter-comments"]') ? 'comments'
                  : el.querySelector('[data-testid="segment-filter-notes"]') ? 'notes'
                  : el.getAttribute('data-testid') === 'segment-filter-toggle' ? 'more' : null,
    ).filter(Boolean)
    expect(kinds).toEqual(['find', '|', 'status', '|', 'origin', '|', 'qa', '|', 'comments', 'notes', '|', 'more'])
  })

  // The filters wrap inside their own box. The actions are its sibling, so a
  // wrap never moves them off the first row.
  it('renders the actions last in the row, outside the box the filters wrap in', () => {
    renderToolbar({ actions: <button type="button">Keyboard shortcuts</button> })
    const action = screen.getByRole('button', { name: 'Keyboard shortcuts' })
    const filters = screen.getByTestId('segment-filter-toggle').parentElement!
    expect(filters).not.toContainElement(action)
    expect(filters.parentElement!.lastElementChild).toContainElement(action)
  })
})

// The text search runs on the server. Its count badge must not show "0 / N"
// while the answer is on its way, or when the search could not run: both read
// as "no segment contains this".
describe('search state in the count badge', () => {
  const renderSearching = (searchState: EditorSearchState) =>
    renderToolbar({ initial: { searchText: 'dry' }, searchState, totalCount: 240, filteredCount: 0 })

  it.each([
    ['pending', 'Searching…'],
    ['failed', 'Search failed'],
  ] as const)('says %s instead of a count', (state, text) => {
    renderSearching(state)
    expect(screen.getByText(text)).toBeInTheDocument()
    expect(screen.queryByText('0 / 240')).toBeNull()
  })

  it('shows the count once the search has answered', () => {
    renderSearching(null)
    expect(screen.getByText('0 / 240')).toBeInTheDocument()
  })

  it('shows no count while no filter is on', () => {
    renderToolbar()
    expect(screen.queryByText('10 / 10')).toBeNull()
    expect(screen.queryByTestId('segment-filter-clear')).toBeNull()
  })
})

describe('More filters', () => {
  const EDITS = { segment_ids: [1], user_ids: [7], edited_at: ['2026-01-01T10:00:00Z'], editors: [{ id: 7, name: 'Ada' }] }

  it('loads the job\'s edits only when the popover opens', async () => {
    mockGetEditorEdits.mockResolvedValue(EDITS)
    const user = userEvent.setup()
    renderToolbar()
    expect(mockGetEditorEdits).not.toHaveBeenCalled()
    await user.click(screen.getByTestId('segment-filter-toggle'))
    expect(await screen.findByTestId('segment-filter-panel')).toBeInTheDocument()
    await waitFor(() => expect(mockGetEditorEdits).toHaveBeenCalledWith(42))
  })

  it('sets the filters through the panel and counts them on the icon', async () => {
    mockGetEditorEdits.mockResolvedValue(EDITS)
    const user = userEvent.setup()
    const { onChange } = renderToolbar({ initial: { statuses: ['approved'] } })
    // The pills have their own state on screen; the icon counts only its own filters.
    expect(screen.queryByTestId('segment-filter-count')).toBeNull()

    await user.click(screen.getByTestId('segment-filter-toggle'))
    await user.click(await screen.findByTestId('segment-filter-repetitions-first'))
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, statuses: ['approved'], repetitions: 'first' })
    expect(screen.getByTestId('segment-filter-count')).toHaveTextContent('1')

    await user.click(screen.getByTestId('segment-filter-locked-locked'))
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, statuses: ['approved'], repetitions: 'first', locked: 'locked' })
    expect(screen.getByTestId('segment-filter-count')).toHaveTextContent('2')

    await user.type(screen.getByTestId('segment-filter-match-min'), '70')
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ tmMatchMin: 70, repetitions: 'first', locked: 'locked' }))
    expect(screen.getByTestId('segment-filter-count')).toHaveTextContent('3')
  })
})

describe('Find and replace over several files', () => {
  const twoFiles = { jobIds: [1, 2], jobOf: (id: number) => (id < 20 ? 1 : 2) }
  const locked = () => new ApiError(409, 'The task is completed.', { error: { code: 'task_completed', message: 'The task is completed.' } })

  it('Replace all writes every file, and one locked file does not stop the others', async () => {
    const err = locked()
    mockFindReplace.mockImplementation(async (jobId: number) => {
      if (jobId === 1) throw err
      return { ...NONE_SKIPPED, replaced: 2, segments: 2, taskReopened: false }
    })
    const onTaskLocked = vi.fn()
    const user = userEvent.setup()
    renderToolbar({ findProps: { jobs: twoFiles, onTaskLocked } })
    await openStrip(user)
    await user.type(findField(), 'old')
    await user.click(btn('Replace all'))
    await waitFor(() => expect(find.onComplete).toHaveBeenCalledWith(expect.objectContaining({ writtenJobs: [2] })))
    expect(mockFindReplace.mock.calls.map(c => c[0])).toEqual([1, 2])
    expect(onTaskLocked).toHaveBeenCalledWith(err, 1)
    expect(toast.warning).toHaveBeenCalledWith('Replaced 2 occurrences in 2 segments · 1 file you cannot edit now')
  })

  it("Replace sends the open match to its own file's job", async () => {
    mockFindMatches.mockImplementation(async (jobId: number) => ({ matches: 1, segments: 1, translation_ids: jobId === 1 ? [] : [21] }))
    mockReplaceOne.mockResolvedValue({ ...NONE_SKIPPED, replaced: 1, segments: 1, taskReopened: false })
    const user = userEvent.setup()
    renderToolbar({ findProps: { jobs: twoFiles } })
    await openStrip(user)
    await user.type(findField(), 'old')
    await user.click(btn('Find'))
    await waitFor(() => expect(find.onScrollToTranslation).toHaveBeenCalledWith(21))
    await user.click(btn('Replace'))
    await waitFor(() => expect(mockReplaceOne).toHaveBeenCalledWith(2, 'old', '', expect.anything(), 21))
  })

  it('with nothing written, names a file that failed for another reason beside a locked one', async () => {
    const err = locked()
    mockFindReplace.mockImplementation(async (jobId: number) => {
      if (jobId === 1) throw err
      throw new Error('Server error')
    })
    const onTaskLocked = vi.fn()
    const user = userEvent.setup()
    renderToolbar({ findProps: { jobs: twoFiles, onTaskLocked } })
    await openStrip(user)
    await user.type(findField(), 'old')
    await user.click(btn('Replace all'))
    await waitFor(() => expect(onTaskLocked).toHaveBeenCalledWith(err, 1))
    expect(toast.error).toHaveBeenCalledWith('Server error')
    expect(find.onComplete).not.toHaveBeenCalled()
  })
})
