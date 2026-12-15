// The term quick-add takes the words selected in the translation at the
// moment its shortcut is pressed. The editor hears of a new page selection
// one task after the browser makes it, so a key pressed right after a
// double-click arrives first: the row reads the page's selection itself.

import { describe, it, expect, vi, afterEach } from 'vitest'
import { cleanup, screen, waitFor } from '@testing-library/react'
import type { Editor } from '@tiptap/core'

vi.mock('../lib/tiptap-spellcheck')
vi.mock('../lib/tiptap-whitespace')
vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return { ...actual, lookupTerms: vi.fn().mockResolvedValue([]), runTranslationQA: vi.fn().mockResolvedValue([]) }
})

import { renderSegmentRow, rowTranslation } from '../test/segment-row'

afterEach(cleanup)

const TRANSLATION = 'Setzen Sie Ihr Passwort zurück.'

/** The open row's translation editor element. */
function translationEditor(): HTMLElement {
  const el = screen.getByTestId('segment-editor').querySelector<HTMLElement>('.ProseMirror')
  if (!el) throw new Error('the row has no translation editor')
  return el
}

/** The first text node of the open row's translation. */
function translationTextNode(): Text {
  const node = translationEditor().querySelector('p')?.firstChild
  if (!(node instanceof Text)) throw new Error('the translation has no text node')
  return node
}

/** Opens a row on TRANSLATION and returns what the quick-add would take as
 *  its target, read at the moment of the call. */
async function openRow(): Promise<() => string | undefined> {
  const r = renderSegmentRow({ translation: rowTranslation({ active_text: TRANSLATION }) })
  await waitFor(() => expect(r.insertRef.current.getTermSelection).toBeTypeOf('function'))
  await waitFor(() => expect(translationTextNode().data).toBe(TRANSLATION))
  return () => r.insertRef.current.getTermSelection?.().target
}

describe('SegmentRow — the term quick-add selection', () => {
  it('is the page selection in the translation, before the editor has heard of it', async () => {
    const target = await openRow()
    const text = translationTextNode()

    document.getSelection()?.setBaseAndExtent(text, 0, text, 'Setzen'.length)

    expect(target()).toBe('Setzen')
  })

  it('is read backwards too, when the selection was dragged from right to left', async () => {
    const target = await openRow()
    const text = translationTextNode()

    document.getSelection()?.setBaseAndExtent(text, 'Setzen Sie'.length, text, 'Setzen '.length)

    expect(target()).toBe('Sie')
  })

  it("is the editor's own selection once the page selection has left the translation", async () => {
    const target = await openRow()
    const { editor } = translationEditor() as HTMLElement & { editor: Editor }
    editor.commands.setTextSelection({ from: 1, to: 1 + 'Setzen'.length })

    document.getSelection()?.selectAllChildren(document.body)

    expect(target()).toBe('Setzen')
  })

  it('is empty when the page selection is outside the translation and the editor has only a caret', async () => {
    const target = await openRow()

    document.getSelection()?.selectAllChildren(document.body)

    expect(target()).toBe('')
  })
})
