// A tag-only segment (no source text, only inline tags: a page-number field)
// is translated by its tags. Its row shows a tags-only target as chips,
// treats it as unchanged when it loads, and confirms it with no text.
//
// RED proofs (each verified by editing SegmentRow.tsx): put back
// `translation?.active_text ?` in the closed-row preview → "shows the tags"
// fails; put back the plain-text baseline (withoutXliffTags) → "is not dirty"
// fails; drop `|| tagOnly` from the empty confirm → "copies the source tags"
// fails.

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, cleanup, screen, waitFor } from '@testing-library/react'

vi.mock('../lib/tiptap-spellcheck')
vi.mock('../lib/tiptap-whitespace')

const mockUpdateHuman = vi.fn()
const mockSaveDraft = vi.fn()
const mockClear = vi.fn()
vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return {
    ...actual,
    updateTranslationHuman: (...args: unknown[]) => mockUpdateHuman(...args),
    saveTranslationDraft: (...args: unknown[]) => mockSaveDraft(...args),
    propagateTranslation: vi.fn().mockResolvedValue({ propagated: 0, siblings: [], held: 0, taskReopened: false }),
    clearTranslation: (...args: unknown[]) => mockClear(...args),
    lookupTerms: vi.fn().mockResolvedValue([]),
    runTranslationQA: vi.fn().mockResolvedValue([]),
  }
})
vi.mock('sonner', () => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() },
}))

import type { Editor } from '@tiptap/core'
import { renderSegmentRow, rowTranslation } from '../test/segment-row'

// TipTap keeps its instance on the editor's DOM node.
const editor = () => (document.querySelector('.ProseMirror') as HTMLElement & { editor: Editor }).editor
// An edit that changes nothing, so the editor reports what it holds.
const reportUnchanged = () => act(() => {
  const e = editor()
  const end = e.state.doc.content.size - 1
  e.chain().insertContentAt(end, 'a').run()
  e.chain().deleteRange({ from: end, to: end + 1 }).run()
})

const TAGS = '<x id="12"></x>'
const segment = { source_text: '', source_rich_text: TAGS }
const tagsTarget = rowTranslation({ active_text: '', active_rich_text: TAGS })

beforeEach(() => {
  mockUpdateHuman.mockReset().mockImplementation((_f: number, _id: number, text: string, _d: number, rich?: string) =>
    Promise.resolve({
      translation: rowTranslation({ active_text: text, active_rich_text: rich, status: 'approved', updated_at: '2026-10-01T10:00:05Z' }),
      updatedTmIds: [], taskReopened: false,
    }))
  mockSaveDraft.mockReset()
  mockClear.mockReset()
})
afterEach(cleanup)

describe('SegmentRow — tag-only segment', () => {
  it('shows the tags of a closed row, not an empty target', () => {
    renderSegmentRow({ translation: tagsTarget, segment, isActive: false })
    expect(screen.queryByTestId('empty-target')).toBeNull()
  })

  it('is not dirty when its tags-only target loads', async () => {
    // In the clear window an emptied target is cleared on save: the tags
    // must not read as an emptied target.
    const r = renderSegmentRow({ translation: tagsTarget, segment, inClearWindow: true })
    await waitFor(() => expect(r.insertRef.current.confirm).toBeTypeOf('function'))
    reportUnchanged()
    await act(() => r.flushDraftRef.current())
    expect(r.dirtyRef.current).toBe(false)
    expect(mockSaveDraft).not.toHaveBeenCalled()
    expect(mockClear).not.toHaveBeenCalled()
  })

  it('confirms its tags with no text', async () => {
    const r = renderSegmentRow({ translation: tagsTarget, segment })
    await waitFor(() => expect(r.insertRef.current.confirm).toBeTypeOf('function'))
    act(() => r.insertRef.current.confirm!())
    await waitFor(() => expect(mockUpdateHuman).toHaveBeenCalled())
    const [, , text, , rich] = mockUpdateHuman.mock.calls[0]
    expect(text).toBe('')
    expect(rich).toContain('id="12"')
  })

  it('copies the source tags when confirmed empty', async () => {
    const r = renderSegmentRow({ translation: rowTranslation({ active_text: null }), segment })
    await waitFor(() => expect(r.insertRef.current.confirm).toBeTypeOf('function'))
    act(() => r.insertRef.current.confirm!())
    await waitFor(() => expect(mockUpdateHuman).toHaveBeenCalled())
    const [, , text, , rich] = mockUpdateHuman.mock.calls[0]
    expect(text).toBe('')
    expect(rich).toContain('id="12"')
    expect(r.onNavigate).toHaveBeenCalledWith('next-to-confirm')
  })
})
