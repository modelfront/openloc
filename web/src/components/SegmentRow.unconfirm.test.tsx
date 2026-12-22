// Unconfirm on the open segment takes a confirmation back and leaves the text.
// It shows only on a confirmed segment the user may edit. With unsaved typing
// in the editor, the draft save takes the approval away, so Unconfirm saves
// the draft and sends nothing else.

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, cleanup, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

// Stubs from web/src/lib/__mocks__: the real extensions need browser APIs jsdom lacks.
vi.mock('../lib/tiptap-spellcheck')
vi.mock('../lib/tiptap-whitespace')

const mockUnconfirm = vi.fn()
const mockSaveDraft = vi.fn()
vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return {
    ...actual,
    unconfirmTranslation: (...args: unknown[]) => mockUnconfirm(...args),
    saveTranslationDraft: (...args: unknown[]) => mockSaveDraft(...args),
    lookupTerms: vi.fn().mockResolvedValue([]),
    runTranslationQA: vi.fn().mockResolvedValue([]),
  }
})
const mockToastError = vi.hoisted(() => vi.fn())
vi.mock('sonner', () => ({
  toast: { success: vi.fn(), error: mockToastError, info: vi.fn(), warning: vi.fn() },
}))

import { ApiError } from '../api/request'
import { editorText, renderSegmentRow, rowTranslation } from '../test/segment-row'
import type { EditorRow } from '../api'
import { queryKeys } from '../lib/query-keys'

const JOB_ID = 7 // renderSegmentRow's job
const approved = rowTranslation({ status: 'approved', updated_at: '2026-10-01T10:00:00Z' })
const unconfirmed = { ...approved, status: 'needs_review', updated_at: '2026-10-01T10:00:05Z' }
const button = () => screen.queryByTestId('unconfirm-translation-btn')

beforeEach(() => {
  mockUnconfirm.mockReset().mockResolvedValue({ translation: unconfirmed, taskReopened: false })
  mockSaveDraft.mockReset().mockImplementation((_f: number, _id: number, text: string) => Promise.resolve({
    translation: { ...unconfirmed, active_text: text }, taskReopened: false,
  }))
  mockToastError.mockReset()
})
afterEach(cleanup)

describe('SegmentRow — Unconfirm on the open segment', () => {
  it.each(['approved', 'auto_approved'])('is offered on a segment that is %s', status => {
    renderSegmentRow({ translation: rowTranslation({ status }) })
    expect(button()).toHaveTextContent('Unconfirm')
  })

  it.each([
    ['not confirmed', { translation: rowTranslation() }],
    ['not open', { translation: approved, isActive: false }],
    ['not the user\'s to edit', { translation: approved, readOnly: true }],
    ['locked', { translation: { ...approved, locked: true } }],
    ['held by someone else', { translation: approved, heldByName: 'Ana' }],
  ])('is not offered on a segment that is %s', (_name, props) => {
    renderSegmentRow(props)
    expect(button()).not.toBeInTheDocument()
  })

  it('takes the confirmation back, keeps the text and puts the answered row into the page', async () => {
    const r = renderSegmentRow({ translation: approved, projectId: 3 })
    const pageKey = queryKeys.job.editorPage(JOB_ID, 0, String(approved.segment_id))
    r.queryClient.setQueryData<EditorRow[]>(pageKey, [
      { segment: { id: approved.segment_id } as EditorRow['segment'], translation: approved, previous_step_text: null, placeables: [] },
    ])
    r.queryClient.setQueryData(queryKeys.job.detail(JOB_ID), { cached: true })
    await waitFor(() => expect(editorText()).toBe('Hallo Welt'))

    await userEvent.click(button()!)

    await waitFor(() => expect(mockUnconfirm).toHaveBeenCalledWith(11, approved.id))
    await waitFor(() => expect(r.queryClient.getQueryData<EditorRow[]>(pageKey)?.[0].translation?.status).toBe('needs_review'))
    // The job's counts moved, so they are fetched again.
    expect(r.queryClient.getQueryState(queryKeys.job.detail(JOB_ID))?.isInvalidated).toBe(true)
    expect(editorText()).toBe('Hallo Welt')
    expect(mockSaveDraft).not.toHaveBeenCalled()
  })

  // The unconfirm moved the row's version. An edit after it must name that
  // version, or the server refuses it as a conflict with the user's own write.
  it('the next save names the version the unconfirm left', async () => {
    const r = renderSegmentRow({ translation: approved })
    await waitFor(() => expect(editorText()).toBe('Hallo Welt'))
    await userEvent.click(button()!)
    await waitFor(() => expect(mockUnconfirm).toHaveBeenCalled())

    act(() => r.insertRef.current.replaceAll!('Hallo, Welt'))
    await waitFor(() => expect(editorText()).toBe('Hallo, Welt'))
    await act(() => r.flushDraftRef.current())

    expect(mockSaveDraft.mock.calls[0][5]).toBe(unconfirmed.updated_at)
  })

  it('with unsaved typing, saves the draft, which takes the approval away, and sends no unconfirm', async () => {
    const r = renderSegmentRow({ translation: approved })
    await waitFor(() => expect(editorText()).toBe('Hallo Welt'))
    act(() => r.insertRef.current.replaceAll!('Hallo, Welt'))
    await waitFor(() => expect(editorText()).toBe('Hallo, Welt'))

    await userEvent.click(button()!)

    await waitFor(() => expect(mockSaveDraft).toHaveBeenCalledTimes(1))
    expect(mockSaveDraft.mock.calls[0][2]).toBe('Hallo, Welt')
    expect(mockUnconfirm).not.toHaveBeenCalled()
  })

  it('says why when the server refuses, and leaves the row as it was', async () => {
    mockUnconfirm.mockRejectedValue(new ApiError(409, 'Segment is locked.'))
    const r = renderSegmentRow({ translation: approved })
    await waitFor(() => expect(editorText()).toBe('Hallo Welt'))

    await userEvent.click(button()!)

    await waitFor(() => expect(mockToastError).toHaveBeenCalledWith('Unconfirm failed: Segment is locked.'))
    expect(r.dirtyRef.current).toBe(false)
    expect(button()).toBeInTheDocument()
  })
})
