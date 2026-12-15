import { describe, it, expect, vi } from 'vitest'
import { act, render, screen } from '@testing-library/react'
import type { Editor } from '@tiptap/react'
import { MentionTextField } from './MentionTextField'
import { typeIntoTiptap } from '@/test/tiptap'
import type { CommentMention } from '@/lib/comment-mentions'

const people: CommentMention[] = [{ kind: 'user', id: 42, name: 'Lena Ling' }]

describe('MentionTextField', () => {
  // The people load with a request of their own; someone quick types @ first.
  it('fills the open @ list once the people arrive', () => {
    const view = render(<MentionTextField value="" onChange={() => {}} people={[]} data-testid="field" />)
    typeIntoTiptap(screen.getByTestId('field'), 'Ask @le')
    expect(screen.queryByTestId('mention-option')).not.toBeInTheDocument()

    view.rerender(<MentionTextField value="" onChange={() => {}} people={people} data-testid="field" />)
    expect(screen.getByTestId('mention-option')).toHaveTextContent('Lena Ling')
  })
})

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

describe('MentionTextField with a destroyed editor', () => {
  // In the dev server a section that suspends hides the field and cleans up
  // its effects; TipTap destroys the editor a moment later, and React can run
  // the field's effects again before it renders the field anew, so the value
  // sync meets the destroyed editor. It must leave it alone.
  it('does not read a destroyed editor when the value changes', () => {
    const view = render(<MentionTextField value="Hello" onChange={() => {}} people={people} data-testid="field" />)
    act(() => editors.last!.destroy())
    expect(() =>
      view.rerender(<MentionTextField value="Changed" onChange={() => {}} people={people} data-testid="field" />),
    ).not.toThrow()
  })
})
