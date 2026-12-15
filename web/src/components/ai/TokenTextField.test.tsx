import { describe, it, expect, vi } from 'vitest'
import { act, render } from '@testing-library/react'
import type { Editor } from '@tiptap/react'
import { TokenTextField } from './TokenTextField'

// The editor the field last rendered with, so a test can destroy it.
const editors = vi.hoisted(() => ({ last: null as Editor | null }))
vi.mock('@tiptap/react', async importOriginal => {
  const actual = await importOriginal<typeof import('@tiptap/react')>()
  return {
    ...actual,
    useEditor: (...args: Parameters<typeof actual.useEditor>) => {
      const editor = actual.useEditor(...args)
      editors.last = editor
      return editor
    },
  }
})

describe('TokenTextField with a destroyed editor', () => {
  // TipTap destroys the editor a moment after the field's effects are cleaned
  // up (a section that suspends hides it), and React can run them again before
  // it renders the field anew. The effects must leave a destroyed editor alone.
  it('does not touch a destroyed editor when the value or disabled changes', () => {
    const view = render(<TokenTextField value="Hello" onChange={() => {}} />)
    act(() => editors.last!.destroy())
    expect(() => view.rerender(<TokenTextField value="Changed" onChange={() => {}} disabled />)).not.toThrow()
  })
})
