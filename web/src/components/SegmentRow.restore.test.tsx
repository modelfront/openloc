// Restore on a History row puts that version back into the open row and saves
// it as a draft at once, through the same save as typing: no insert token, the
// row's optimistic-lock baseline, and a save even when only the tags differ
// (the row would not look changed to the autosave).

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, cleanup, waitFor } from '@testing-library/react'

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

import { renderSegmentRow, rowTranslation } from '../test/segment-row'

const translation = rowTranslation({ status: 'approved' })

beforeEach(() => {
  mockSaveDraft.mockReset().mockImplementation((_f: number, _id: number, text: string) =>
    Promise.resolve({
      translation: { ...translation, active_text: text, status: 'needs_review', updated_at: '2026-10-01T10:00:05Z' },
      taskReopened: false,
    }))
})
afterEach(cleanup)

describe('SegmentRow — restore a History version', () => {
  it('saves the restored text at once, as a plain draft against the row baseline', async () => {
    const { insertRef } = renderSegmentRow({ translation })
    await waitFor(() => expect(insertRef.current.restore).toBeTypeOf('function'))

    act(() => insertRef.current.restore!('Guten Tag, Welt'))

    await waitFor(() => expect(mockSaveDraft).toHaveBeenCalledTimes(1))
    const [fileId, id, text, , , expected, token] = mockSaveDraft.mock.calls[0]
    expect([fileId, id]).toEqual([11, 99])
    expect(text).toBe('Guten Tag, Welt')
    expect(expected).toBe(translation.updated_at)
    expect(token).toBeUndefined()
  })

  it('saves even when the words equal the current text', async () => {
    // Only the tags differ, so the row does not look changed.
    const { insertRef } = renderSegmentRow({ translation })
    await waitFor(() => expect(insertRef.current.restore).toBeTypeOf('function'))

    act(() => insertRef.current.restore!(translation.active_text!))

    await waitFor(() => expect(mockSaveDraft).toHaveBeenCalledTimes(1))
  })

  it.each([
    ['a read-only task', { readOnly: true }],
    ['a locked row', { translation: { ...translation, locked: true } }],
    ['a row someone else has open', { heldByName: 'Ana' }],
  ])('offers no restore on %s', async (_name, props) => {
    const { insertRef } = renderSegmentRow({ translation, ...props })
    await waitFor(() => expect(insertRef.current.selectTerm).toBeTypeOf('function'))
    expect(insertRef.current.restore).toBeUndefined()
  })
})
