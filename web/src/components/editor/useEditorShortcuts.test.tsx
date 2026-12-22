// Ctrl+Enter and Ctrl+Alt+Enter pressed while focus is outside the open
// editor (a sidebar button, the page) reach the open row through the
// window-level listener, with the same confirm targets as inside the editor.
// Alt+Shift+T, J and G act on the open segment from its own editor, never
// from another text box such as the comment box. Alt+Shift+Enter unconfirms
// the open segment, from its editor or from outside it.

import { describe, it, expect, vi, afterEach } from 'vitest'
import { cleanup, fireEvent, renderHook } from '@testing-library/react'
import type { SegmentRowHandle } from '@/components/SegmentRow'
import { useEditorShortcuts } from './useEditorShortcuts'

afterEach(cleanup)

function setup({ unconfirmable = true } = {}) {
  const confirm = vi.fn()
  const unconfirm = vi.fn()
  const split = vi.fn()
  const joinNext = vi.fn()
  const undoJoin = vi.fn(() => true)
  const openQuickAddTerm = vi.fn(async () => {})
  const activeInsertRef = { current: { selectAndReplace: () => {}, selectTerm: () => {}, confirm, split, joinNext, undoJoin, unconfirm: unconfirmable ? unconfirm : undefined } as SegmentRowHandle }
  renderHook(() => useEditorShortcuts({
    active: { activeSegmentIdxRef: { current: 0 }, activeInsertRef },
    canEdit: true,
    tmMatches: [],
    selectionRef: { current: { selected: new Set<number>(), clear: () => {} } },
    openConcordance: () => {},
    openFindReplace: () => {},
    openJump: () => {},
    openQuickAddTerm,
    handleSidebarInsert: () => {},
  }))
  const button = document.createElement('button')
  document.body.appendChild(button)
  return { confirm, unconfirm, split, joinNext, undoJoin, openQuickAddTerm, button }
}

describe('useEditorShortcuts — confirm from outside the editor', () => {
  // jsdom is not a Mac: Mod is Ctrl.
  it('Ctrl+Enter confirms and asks for the next segment to confirm', () => {
    const { confirm, button } = setup()
    fireEvent.keyDown(button, { key: 'Enter', ctrlKey: true })
    expect(confirm).toHaveBeenCalledExactlyOnceWith('next-to-confirm')
    button.remove()
  })

  it('Ctrl+Alt+Enter confirms and asks for the next segment', () => {
    const { confirm, button } = setup()
    fireEvent.keyDown(button, { key: 'Enter', ctrlKey: true, altKey: true })
    expect(confirm).toHaveBeenCalledExactlyOnceWith('next')
    button.remove()
  })
})

/** A TipTap text box: inside the open segment's editor, or elsewhere. */
function textBox(inSegmentEditor: boolean) {
  const host = document.createElement('div')
  if (inSegmentEditor) host.dataset.testid = 'segment-editor'
  const box = document.createElement('div')
  box.className = 'ProseMirror'
  box.contentEditable = 'true'
  host.appendChild(box)
  document.body.appendChild(host)
  return { box, remove: () => host.remove() }
}

describe('useEditorShortcuts — Alt+Shift segment shortcuts', () => {
  it('split, join and add term run from the open segment editor', () => {
    const { split, joinNext, openQuickAddTerm } = setup()
    const { box, remove } = textBox(true)
    fireEvent.keyDown(box, { code: 'KeyT', altKey: true, shiftKey: true })
    fireEvent.keyDown(box, { code: 'KeyJ', altKey: true, shiftKey: true })
    fireEvent.keyDown(box, { code: 'KeyG', altKey: true, shiftKey: true })
    expect(split).toHaveBeenCalledOnce()
    expect(joinNext).toHaveBeenCalledOnce()
    expect(openQuickAddTerm).toHaveBeenCalledOnce()
    remove()
  })

  it('do nothing in another text box such as the comment box, and leave the key to it', () => {
    const { split, joinNext, openQuickAddTerm } = setup()
    const { box, remove } = textBox(false)
    const keys = ['KeyT', 'KeyJ', 'KeyG'].map(code => fireEvent.keyDown(box, { code, altKey: true, shiftKey: true }))
    expect(split).not.toHaveBeenCalled()
    expect(joinNext).not.toHaveBeenCalled()
    expect(openQuickAddTerm).not.toHaveBeenCalled()
    // fireEvent returns false when the default was prevented: the typed
    // character (Option+Shift+J on a Mac) must still go in.
    expect(keys).toEqual([true, true, true])
    remove()
  })
})

describe('useEditorShortcuts — Alt+Shift+Enter unconfirms', () => {
  const altShiftEnter = { key: 'Enter', code: 'Enter', altKey: true, shiftKey: true }

  it('runs from the open segment editor, and the key never goes in as a line break', () => {
    const { unconfirm, confirm, button } = setup()
    const { box, remove } = textBox(true)
    expect(fireEvent.keyDown(box, altShiftEnter)).toBe(false)
    expect(unconfirm).toHaveBeenCalledOnce()
    expect(confirm).not.toHaveBeenCalled()
    remove()
    button.remove()
  })

  it('runs with focus outside the editor, such as a sidebar button', () => {
    const { unconfirm, button } = setup()
    fireEvent.keyDown(button, altShiftEnter)
    expect(unconfirm).toHaveBeenCalledOnce()
    button.remove()
  })

  it('on a segment that is not confirmed it does nothing, and still adds no line break', () => {
    const { confirm, button } = setup({ unconfirmable: false })
    const { box, remove } = textBox(true)
    expect(fireEvent.keyDown(box, altShiftEnter)).toBe(false)
    expect(confirm).not.toHaveBeenCalled()
    remove()
    button.remove()
  })

  it('does nothing in another text box such as the comment box, and leaves the key to it', () => {
    const { unconfirm, button } = setup()
    const { box, remove } = textBox(false)
    expect(fireEvent.keyDown(box, altShiftEnter)).toBe(true)
    expect(unconfirm).not.toHaveBeenCalled()
    remove()
    button.remove()
  })
})

describe('useEditorShortcuts — Ctrl+Z after a join', () => {
  it('undoes the join from the open segment editor', () => {
    const { undoJoin } = setup()
    const { box, remove } = textBox(true)
    expect(fireEvent.keyDown(box, { key: 'z', code: 'KeyZ', ctrlKey: true })).toBe(false)
    expect(undoJoin).toHaveBeenCalledOnce()
    remove()
  })

  it('leaves the key to the editor when the row declines (it has typing to undo)', () => {
    const { undoJoin } = setup()
    undoJoin.mockReturnValue(false)
    const { box, remove } = textBox(true)
    expect(fireEvent.keyDown(box, { key: 'z', code: 'KeyZ', ctrlKey: true })).toBe(true)
    expect(undoJoin).toHaveBeenCalledOnce()
    remove()
  })

  it('does nothing in another text box, or with Shift (redo)', () => {
    const { undoJoin } = setup()
    const other = textBox(false)
    fireEvent.keyDown(other.box, { key: 'z', code: 'KeyZ', ctrlKey: true })
    other.remove()
    const own = textBox(true)
    fireEvent.keyDown(own.box, { key: 'Z', code: 'KeyZ', ctrlKey: true, shiftKey: true })
    own.remove()
    expect(undoJoin).not.toHaveBeenCalled()
  })
})
