import { describe, it, expect } from 'vitest'
import { useEffect } from 'react'
import { render } from '@testing-library/react'
import { useEditor, EditorContent, type Editor } from '@tiptap/react'
import StarterKit from '@tiptap/starter-kit'
import { waitForEditorDestroys } from './editor-teardown'

function Ed({ onEditor }: { onEditor: (editor: Editor) => void }) {
  const editor = useEditor({ extensions: [StarterKit], content: '<p>x</p>', immediatelyRender: true })
  useEffect(() => { if (editor) onEditor(editor) }, [editor, onEditor])
  return <EditorContent editor={editor} />
}

describe('waitForEditorDestroys', () => {
  it('outlasts the timer Tiptap destroys an unmounted editor on', async () => {
    const editors: Editor[] = []
    const { unmount } = render(<Ed onEditor={e => editors.push(e)} />)
    expect(editors).toHaveLength(1)
    unmount()
    // Not yet: the destroy waits for Tiptap's timer, which is what can land
    // after a file's teardown.
    expect(editors[0].isDestroyed).toBe(false)

    await waitForEditorDestroys()
    expect(editors[0].isDestroyed).toBe(true)
  })
})
