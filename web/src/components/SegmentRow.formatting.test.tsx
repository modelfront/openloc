// Formatting added in the editor (bold, italic, superscript, subscript) is an
// edit even when the words stay the same: it autosaves like typing, a newer
// version of the row does not replace it, and the echo of the row's own save
// leaves the editor as it is: caret, tags and formatting.

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, cleanup, waitFor } from '@testing-library/react'
import type { Editor } from '@tiptap/core'

// Stubs from web/src/lib/__mocks__: the real extensions need browser APIs jsdom lacks.
vi.mock('../lib/tiptap-spellcheck')
vi.mock('../lib/tiptap-whitespace')

const mockSaveDraft = vi.fn()
vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return {
    ...actual,
    saveTranslationDraft: (...args: unknown[]) => mockSaveDraft(...args),
    lookupTerms: vi.fn().mockResolvedValue([]),
    runTranslationQA: vi.fn().mockResolvedValue([]),
  }
})
vi.mock('sonner', () => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() },
}))

import { editorText, renderSegmentRow, rowTranslation } from '../test/segment-row'
import type { Translation } from '../api'

const v1 = rowTranslation({ id: 801, active_text: 'first approval', status: 'approved', updated_at: '2026-10-01T10:00:00Z' })
const theirs = { ...v1, active_text: 'their text', updated_at: '2026-10-01T10:00:09Z' }

// TipTap keeps its instance on the editor's DOM node.
const editor = () => (document.querySelector('.ProseMirror') as HTMLElement & { editor: Editor }).editor
const editorHTML = () => document.querySelector('.ProseMirror')!.innerHTML

// Bold on the first word, "first" (document positions 1–6).
const boldFirstWord = () => act(() => { editor().chain().setTextSelection({ from: 1, to: 6 }).toggleBold().run() })

// The server stores what the save sends.
const savedFrom = (call: unknown[]): Translation => ({
  ...v1,
  active_text: call[2] as string,
  active_rich_text: call[4] as string | undefined,
  status: 'needs_review',
  updated_at: '2026-10-01T10:00:20Z',
})

beforeEach(() => {
  mockSaveDraft.mockReset().mockImplementation((...call: unknown[]) => Promise.resolve({ translation: savedFrom(call), taskReopened: false }))
})
afterEach(cleanup)

describe('SegmentRow — formatting on unchanged words', () => {
  it('autosaves a formatting-only change without leaving the row', async () => {
    renderSegmentRow({ translation: v1 })
    await waitFor(() => expect(editorText()).toBe('first approval'))

    boldFirstWord()

    await waitFor(() => expect(mockSaveDraft).toHaveBeenCalledTimes(1), { timeout: 4500 })
    expect(mockSaveDraft.mock.calls[0][2]).toBe('<strong>first</strong> approval')
  })

  it('keeps a formatting-only change, and its baseline, when a newer version of the row arrives', async () => {
    const row = renderSegmentRow({ translation: v1 })
    await waitFor(() => expect(editorText()).toBe('first approval'))
    boldFirstWord()

    row.rerender({ translation: theirs })

    expect(editorHTML()).toContain('<strong>first</strong>')
    await act(() => row.flushDraftRef.current())
    expect(mockSaveDraft.mock.calls[0][2]).toBe('<strong>first</strong> approval')
    expect(mockSaveDraft.mock.calls[0][5]).toBe(v1.updated_at)
  })

  it('the echo of its own save leaves the caret where it is', async () => {
    const row = renderSegmentRow({ translation: v1 })
    await waitFor(() => expect(editorText()).toBe('first approval'))
    boldFirstWord()
    act(() => { editor().commands.setTextSelection(3) })

    await act(() => row.flushDraftRef.current())
    row.rerender({ translation: savedFrom(mockSaveDraft.mock.calls[0]) })

    expect(editorHTML()).toContain('<strong>first</strong>')
    expect(editor().state.selection.from).toBe(3)
  })

  it('follows a newer version that moves only the tags', async () => {
    const tagged = { ...v1, active_text: 'first approval', active_rich_text: 'first<ph id="1"/> approval' }
    const row = renderSegmentRow({ translation: tagged })
    await waitFor(() => expect(editorText()).toMatch(/^first\S+ approval$/))
    // An edit that changes nothing: the editor has reported its text.
    boldFirstWord()
    boldFirstWord()

    row.rerender({ translation: { ...tagged, active_rich_text: '<ph id="1"/>first approval', updated_at: '2026-10-01T10:00:09Z' } })

    await waitFor(() => expect(editorText()).toMatch(/^\S+first approval$/))
  })

  it('the echo of its own save keeps the formatting on a row with tags', async () => {
    const tagged = { ...v1, active_text: 'first approval', active_rich_text: 'first<ph id="1"/> approval' }
    const row = renderSegmentRow({ translation: tagged })
    await waitFor(() => expect(editorText()).toMatch(/^first\S+ approval$/))
    boldFirstWord()

    await act(() => row.flushDraftRef.current())
    const saved = savedFrom(mockSaveDraft.mock.calls[0])
    expect(saved.active_rich_text, 'the save sends the tag').toContain('<ph id="1"/>')
    row.rerender({ translation: saved })

    expect(editorHTML()).toContain('<strong>first</strong>')
  })
})
