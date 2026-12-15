import { useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import type { CommentMention } from '@/lib/comment-mentions'
import { MentionTextField } from './MentionTextField'

interface Props {
  placeholder: string
  submitLabel: string
  /** Who may be mentioned with @. */
  people: readonly CommentMention[]
  /** Typing @ opened the list: load `people` now. */
  onMentionStart?: () => void
  /** Sends the trimmed text; the box empties once it resolves and keeps the
   *  text when it fails. */
  onSubmit: (content: string) => Promise<unknown>
  pending: boolean
  /** Shows a Cancel button (a reply box); Escape does the same. */
  onCancel?: () => void
  autoFocus?: boolean
  testIdPrefix: string
  /** A line under the box: who reads the comment, or a choice about it. */
  footer?: ReactNode
}

/** The text box under a segment's comments: a new thread, or a reply. */
export function CommentComposer({ placeholder, submitLabel, people, onMentionStart, onSubmit, pending, onCancel, autoFocus, testIdPrefix, footer }: Props) {
  const [draft, setDraft] = useState('')
  const content = draft.trim()

  const submit = () => {
    if (!content || pending) return
    onSubmit(content).then(() => setDraft(''), () => {})
  }

  return (
    <form onSubmit={e => { e.preventDefault(); submit() }} className="space-y-1">
      <div className="flex items-start gap-1">
        <MentionTextField
          value={draft}
          onChange={setDraft}
          people={people}
          onMentionStart={onMentionStart}
          placeholder={placeholder}
          autoFocus={autoFocus}
          onEscape={onCancel}
          data-testid={`${testIdPrefix}-input`}
        />
        {onCancel && (
          <Button type="button" variant="ghost" size="sm" onClick={onCancel} className="h-8 text-xs px-2" data-testid={`${testIdPrefix}-cancel`}>
            Cancel
          </Button>
        )}
        <Button
          type="submit"
          size="sm"
          data-testid={`${testIdPrefix}-add`}
          disabled={!content || pending}
          className="h-8 text-xs px-2"
        >
          {pending ? '...' : submitLabel}
        </Button>
      </div>
      {footer}
    </form>
  )
}
