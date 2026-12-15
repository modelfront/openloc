import { describe, it, expect, vi } from 'vitest'
import { renderHook, waitFor, act } from '@testing-library/react'
import { usePreviewBroadcast, usePreviewReceiver, type PreviewEditorState } from './preview-channel'

const state = (activeSegmentId: number | null, draftText = ''): PreviewEditorState => ({
  activeSegmentId, draftText, sourceText: 'Source', saved: [[4, 'Saved']],
})

describe('preview channel', () => {
  it('a preview opened after the editor gets its state at once, and every change after', async () => {
    const editor = renderHook(({ s }) => usePreviewBroadcast(new Map([[7, s]]), () => {}), { initialProps: { s: state(3) } })
    const preview = renderHook(() => usePreviewReceiver(7))
    await waitFor(() => expect(preview.result.current.state?.activeSegmentId).toBe(3))
    expect(preview.result.current.state?.saved).toEqual([[4, 'Saved']])

    editor.rerender({ s: state(5, 'Bonjour') })
    await waitFor(() => expect(preview.result.current.state).toMatchObject({ activeSegmentId: 5, draftText: 'Bonjour' }))
    editor.unmount()
    preview.unmount()
  })

  it('a click in the preview opens the segment in the editor of the same job only', async () => {
    const onSelect = vi.fn()
    const other = vi.fn()
    const editor = renderHook(() => usePreviewBroadcast(new Map([[7, state(null)]]), onSelect))
    const otherJob = renderHook(() => usePreviewBroadcast(new Map([[8, state(null)]]), other))
    const preview = renderHook(() => usePreviewReceiver(7))
    act(() => preview.result.current.select(42))
    await waitFor(() => expect(onSelect).toHaveBeenCalledWith(42))
    expect(other).not.toHaveBeenCalled()
    editor.unmount()
    otherJob.unmount()
    preview.unmount()
  })

  it('a multi-file editor keeps the window of each of its files in step with that file\'s rows, and opens what any of them names', async () => {
    const onSelect = vi.fn()
    const both = (active: number) => new Map([
      [7, { ...state(active), saved: [[1, 'In seven']] as [number, string][] }],
      [8, { ...state(active), saved: [[2, 'In eight']] as [number, string][] }],
    ])
    const editor = renderHook(({ s }) => usePreviewBroadcast(s, onSelect), { initialProps: { s: both(3) } })
    const first = renderHook(() => usePreviewReceiver(7))
    const second = renderHook(() => usePreviewReceiver(8))
    await waitFor(() => expect(first.result.current.state?.saved).toEqual([[1, 'In seven']]))
    await waitFor(() => expect(second.result.current.state?.saved).toEqual([[2, 'In eight']]))
    editor.rerender({ s: both(9) })
    await waitFor(() => expect(second.result.current.state?.activeSegmentId).toBe(9))
    act(() => second.result.current.select(42))
    await waitFor(() => expect(onSelect).toHaveBeenCalledWith(42))
    editor.unmount()
    first.unmount()
    second.unmount()
  })

  it('with no editor open the preview has no state', async () => {
    const preview = renderHook(() => usePreviewReceiver(11))
    await new Promise(r => setTimeout(r, 30))
    expect(preview.result.current.state).toBeNull()
    preview.unmount()
  })
})
