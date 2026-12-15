import { act } from '@testing-library/react'
import type { Editor } from '@tiptap/core'

/** The TipTap editor behind a rendered editing surface (TipTap sets it on its DOM). */
export function tiptapEditorOf(el: Element): Editor {
  const editor = (el as Element & { editor?: Editor }).editor
  if (!editor) throw new Error('no TipTap editor on this element')
  return editor
}

/**
 * Types text at the end of a TipTap field through its commands. jsdom has no
 * layout, so a pointer or keyboard event that makes ProseMirror measure the
 * page (elementFromPoint) cannot land there.
 */
export function typeIntoTiptap(el: Element, text: string) {
  const editor = tiptapEditorOf(el)
  act(() => {
    editor.chain().focus('end').insertContent(text).run()
  })
}
