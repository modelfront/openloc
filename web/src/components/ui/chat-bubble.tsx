import type { ComponentProps, ReactNode } from 'react'
import { Reply, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

/**
 * A chat between two sides. `end` is the viewer's side, on the right in the
 * primary tint; `start` is the other side, on the left on a card. Every
 * bubble is 85% of the chat's width, short or long, so the text has room and
 * the two sides still read apart. One line
 * over the text names the author, with the time (and any chip) at its right
 * end. `internal` is a note one side keeps to itself: a dashed frame. `onReply` shows a Reply button beside the bubble, on hover or
 * focus, and always on a touch screen.
 */
export function ChatBubble({ align, internal, author, quote, meta, onReply, children, className, ...props }:
  Omit<ComponentProps<'div'>, 'title'> & {
    align: 'start' | 'end'
    internal?: boolean
    /** Who wrote it, "You" included. */
    author?: ReactNode
    /** The message this one answers: a `ChatQuote`. */
    quote?: ReactNode
    /** The time and any chips, right of the author. */
    meta?: ReactNode
    onReply?: () => void
  }) {
  const end = align === 'end'
  return (
    <div className={cn('group/bubble flex items-center gap-1', end ? 'flex-row-reverse' : 'flex-row', className)} {...props}>
      <div
        data-slot="chat-bubble"
        data-align={align}
        className={cn(
          'w-[85%] min-w-0 rounded-xl px-2.5 py-1 text-sm',
          end ? 'rounded-tr-sm bg-primary-faded text-foreground' : 'rounded-tl-sm border border-border bg-card',
          internal && 'border border-dashed border-muted-foreground/50',
        )}
      >
        {(author || meta) && (
          <div className="flex flex-wrap items-baseline justify-between gap-x-3 text-xs leading-5">
            {/* On the primary tint, the accent and muted greys fall under 4.5:1: use the text colour. */}
            {author && (
              <span className={cn('font-medium', end ? 'text-foreground' : 'text-primary-ink')} data-slot="chat-bubble-author">{author}</span>
            )}
            {meta && (
              <span className={cn('ml-auto flex items-center gap-1.5 text-[11px]', end ? 'text-foreground/80' : 'text-muted-foreground')}>{meta}</span>
            )}
          </div>
        )}
        {quote}
        <div className="min-w-0 space-y-1.5 break-words">{children}</div>
      </div>
      {onReply && (
        <Button variant="ghost" size="icon-xs" color="muted" aria-label="Reply" tooltip="Reply" onClick={onReply}
          className="shrink-0 opacity-0 transition-opacity focus-visible:opacity-100 group-hover/bubble:opacity-100 pointer-coarse:opacity-100"
          data-testid="chat-bubble-reply">
          <Reply />
        </Button>
      )}
    </div>
  )
}

/**
 * The message a reply answers, inside the reply's bubble or above the box
 * being typed in: its author and the start of its text, two lines at most.
 * `onOpen` makes it a link to the message; `missing` says it is gone.
 * `onCancel` adds an X (the box being typed in).
 */
export function ChatQuote({ author, text, onOpen, onCancel, missing, className, ...props }:
  Omit<ComponentProps<'div'>, 'children'> & {
    author?: ReactNode
    text?: ReactNode
    onOpen?: () => void
    onCancel?: () => void
    missing?: boolean
  }) {
  const body = (
    <>
      {!missing && author && <span className="block truncate text-xs font-medium text-foreground">{author}</span>}
      <span className={cn('line-clamp-2 text-xs text-foreground/80', missing && 'italic')}>
        {missing ? 'This message is no longer here.' : text}
      </span>
    </>
  )
  const frame = 'min-w-0 flex-1 border-l-2 border-primary/60 py-0.5 pl-2 text-left'
  return (
    <div data-slot="chat-quote" className={cn('my-1 flex items-start gap-1 rounded-md bg-muted pr-1', className)} {...props}>
      {onOpen && !missing ? (
        // eslint-disable-next-line no-restricted-syntax -- a quote that scrolls to its message: a link-like block, not a Button
        <button type="button" onClick={onOpen} className={cn(frame, 'cursor-pointer rounded-md focus-visible:outline-2 focus-visible:outline-ring')}
          data-testid="chat-quote-open">
          {body}
        </button>
      ) : (
        <div className={frame}>{body}</div>
      )}
      {onCancel && (
        <Button variant="ghost" size="icon-xs" color="muted" aria-label="Cancel reply" tooltip="Cancel reply" onClick={onCancel}
          data-testid="chat-quote-cancel">
          <X />
        </Button>
      )}
    </div>
  )
}

/**
 * A line in the middle of the chat that is no one's message: a status or a
 * field changed, a text was edited. Its content may carry chips and details.
 */
export function ChatSystemLine({ className, children, ...props }: ComponentProps<'div'>) {
  return (
    <div data-slot="chat-system-line" className={cn('flex justify-center px-6', className)} {...props}>
      <div className="max-w-full rounded-lg bg-muted px-3 py-1 text-center text-xs text-muted-foreground">{children}</div>
    </div>
  )
}
