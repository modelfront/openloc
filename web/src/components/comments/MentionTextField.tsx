import { useEffect, useRef, useState, type Dispatch, type SetStateAction } from 'react'
import { useEditor, EditorContent } from '@tiptap/react'
import StarterKit from '@tiptap/starter-kit'
import Placeholder from '@tiptap/extension-placeholder'
import Mention from '@tiptap/extension-mention'
import type { SuggestionKeyDownProps, SuggestionProps } from '@tiptap/suggestion'
import { chipVariants } from '@/components/ui/chip'
import { Popover, PopoverContent } from '@/components/ui/popover'
import { controlFrameClasses, controlTextClasses } from '@/components/ui/control-box'
import { cn } from '@/lib/utils'
import { useLatestRef } from '@/hooks/useLatestRef'
import {
  MENTION_SERIALIZERS, filterMentionable, mentionKey, toMentionDoc, type CommentMention,
} from '@/lib/comment-mentions'

/** The open @ list: what was typed after the @, the highlighted row, and
 *  how to put a pick in. The rows are filtered from the latest people when
 *  shown, so a list opened before the people loaded fills in when they do. */
interface Suggestion {
  query: string
  selected: number
  pick: (m: CommentMention) => void
}

/** What the mention plugin, made once with the editor, reads and writes of
 *  the field's current state. */
interface MentionBridge {
  people: () => readonly CommentMention[]
  /** The @ list opened: the caller may load the people now. */
  opened: () => void
  current: () => Suggestion | null
  set: Dispatch<SetStateAction<Suggestion | null>>
}

/** The mention node and its @ suggestion list, driving the field's list. */
function mentionExtension(b: MentionBridge) {
  return Mention.configure({
    // ProseMirror builds DOM from a spec, with no React to render <Chip>
    // into, so the chip's classes come from chipVariants.
    HTMLAttributes: { class: cn(chipVariants({ color: 'blue', size: 'small' }), 'align-baseline') },
    renderText: ({ node }) => `@${node.attrs.label ?? ''}`,
    renderHTML: ({ options, node }) => ['span', { ...options.HTMLAttributes, 'data-mention': node.attrs.id }, `@${node.attrs.label ?? ''}`],
    suggestion: {
      char: '@',
      // The list is filtered when shown (Suggestion), not here: this runs
      // only when the typed query changes.
      items: () => [],
      command: ({ editor, range, props }) => {
        editor.chain().focus().insertContentAt(range, [
          { type: 'mention', attrs: props },
          { type: 'text', text: ' ' },
        ]).run()
      },
      render: () => {
        const show = (p: SuggestionProps<CommentMention>) => b.set(prev => ({
          query: p.query,
          selected: prev && prev.query === p.query ? prev.selected : 0,
          pick: m => p.command({ id: mentionKey(m), label: m.name }),
        }))
        return {
          onStart: p => { b.opened(); show(p) },
          onUpdate: show,
          onExit: () => b.set(null),
          onKeyDown: ({ event }: SuggestionKeyDownProps) => {
            const s = b.current()
            const items = s ? filterMentionable(b.people(), s.query) : []
            if (!s || items.length === 0) return false
            if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
              const step = event.key === 'ArrowDown' ? 1 : -1
              b.set({ ...s, selected: (s.selected + step + items.length) % items.length })
              return true
            }
            if (event.key === 'Enter' || event.key === 'Tab') {
              s.pick(items[Math.min(s.selected, items.length - 1)])
              return true
            }
            if (event.key === 'Escape') {
              b.set(null)
              return true
            }
            return false
          },
        }
      },
    },
  })
}

interface Props {
  value: string
  onChange: (next: string) => void
  /** Who may be mentioned; typing @ lists them. */
  people: readonly CommentMention[]
  placeholder?: string
  autoFocus?: boolean
  /** Escape while no suggestion list is open. */
  onEscape?: () => void
  /** Typing @ opened the list: load `people` now if they are not yet. */
  onMentionStart?: () => void
  'data-testid'?: string
}

/**
 * A comment box where typing @ lists the people who work on the segment and
 * picking one puts them in as a chip. The value is plain text: each mention is
 * its token, `@[user:42]`, which the server turns into a notice and a name.
 * Built like `TokenTextField`: TipTap with every mark and block off, one
 * paragraph of text, hard breaks and mention chips.
 */
export function MentionTextField({ value, onChange, people, placeholder, autoFocus, onEscape, onMentionStart, 'data-testid': testId }: Props) {
  const [suggestion, setSuggestion] = useState<Suggestion | null>(null)
  const anchorRef = useRef<HTMLDivElement>(null)
  // The editor's plugins are made once; they read the latest props here.
  const peopleRef = useLatestRef(people)
  const suggestionRef = useLatestRef(suggestion)
  const onEscapeRef = useLatestRef(onEscape)
  const onMentionStartRef = useLatestRef(onMentionStart)

  const editor = useEditor({
    extensions: [
      StarterKit.configure({
        bold: false, italic: false, strike: false, code: false, underline: false,
        link: false, heading: false, blockquote: false, bulletList: false,
        orderedList: false, listItem: false, codeBlock: false, horizontalRule: false,
      }),
      Placeholder.configure({ placeholder: placeholder ?? '' }),
      // The closures read the refs only when the plugin calls them, on a
      // keystroke, never during render.
      // eslint-disable-next-line react-hooks/refs
      mentionExtension({
        people: () => peopleRef.current,
        current: () => suggestionRef.current,
        set: setSuggestion,
        opened: () => onMentionStartRef.current?.(),
      }),
    ],
    content: toMentionDoc(value, people),
    autofocus: autoFocus ? 'end' : false,
    editorProps: {
      attributes: {
        class: cn('outline-none whitespace-pre-wrap', controlTextClasses),
        role: 'textbox',
        'aria-multiline': 'true',
        ...(placeholder ? { 'aria-label': placeholder } : {}),
        ...(testId ? { 'data-testid': testId } : {}),
      },
      handleKeyDown: (_view, event) => {
        if (event.key === 'Escape' && !suggestionRef.current && onEscapeRef.current) {
          onEscapeRef.current()
          return true
        }
        return false
      },
    },
    onUpdate: ({ editor: ed }) => onChange(ed.getText({ textSerializers: MENTION_SERIALIZERS })),
  })

  // Follow an outside change (the box emptied after a send), but never echo
  // the user's own typing back: that would move the caret on every key. A
  // destroyed editor is skipped: the effect can run before the field renders
  // with TipTap's next one (the field hidden by a section that suspended).
  useEffect(() => {
    if (editor && !editor.isDestroyed && value !== editor.getText({ textSerializers: MENTION_SERIALIZERS })) {
      editor.commands.setContent(toMentionDoc(value, peopleRef.current), { emitUpdate: false })
    }
  }, [editor, value, peopleRef])

  const shown = suggestion ? filterMentionable(people, suggestion.query) : []

  const selected = suggestion ? Math.min(suggestion.selected, shown.length - 1) : -1

  return (
    <div ref={anchorRef} className="flex-1 min-w-0">
      {/* One line of text is as tall as the buttons beside the box (h-8),
          with the same space above and below it. `token-field` brings the
          placeholder and the paragraph reset (index.css). */}
      <EditorContent editor={editor} className={cn('token-field', controlFrameClasses, 'h-auto py-1.25 [&_.ProseMirror]:outline-none')} />
      {/* The shared popover, portalled and anchored to the field, so a list
          opened in a reply box inside the scrolling thread list is not cut
          off. Focus stays in the editor: the keys reach the list through the
          mention plugin. */}
      <Popover open={!!suggestion && shown.length > 0} onOpenChange={open => { if (!open) setSuggestion(null) }}>
        <PopoverContent anchor={anchorRef} align="start" initialFocus={false} finalFocus={false}
          className="w-(--anchor-width) max-h-48 overflow-y-auto p-1 text-xs">
          <ul role="listbox" aria-label="People to mention" data-testid="mention-suggestions">
            {shown.map((m, i) => (
              <li key={mentionKey(m)} role="option" aria-selected={i === selected}
                data-testid="mention-option"
                className={cn('cursor-pointer rounded px-2 py-1', i === selected && 'bg-accent text-accent-foreground')}
                // mousedown, not click: a click would blur the editor first and
                // close the list before the pick lands.
                onMouseDown={e => { e.preventDefault(); suggestion?.pick(m) }}>
                {m.name}
                {m.kind === 'vendor' && <span className="ml-1.5 text-muted-foreground">Vendor</span>}
              </li>
            ))}
          </ul>
        </PopoverContent>
      </Popover>
    </div>
  )
}
