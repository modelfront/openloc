import { useState } from 'react'
import { CircleCheck, Lock, Reply, RotateCcw, Share2 } from 'lucide-react'
import type { SegmentComment } from '@/api'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { formatDateTime } from '@/lib/datetime-format'
import { DeleteButton } from '@/components/ui/delete-button'
import { canDeleteComment, commentAuthor, importedBy, type CommentThread } from '@/lib/comment-threads'
import { mentionLabel, splitMentions, type CommentMention } from '@/lib/comment-mentions'
import { anchorSideLabel, commentAnchor, locateAnchor, type AnchorText, type CommentAnchor } from '@/lib/comment-anchors'
import { CommentComposer } from './CommentComposer'
import type { CommentMutations } from './useCommentMutations'
import { Hint } from '@/components/ui/tooltip'
import ConfirmDialog from '@/components/ConfirmDialog'

interface Props {
  thread: CommentThread
  meId: number | null | undefined
  /** Who a reply may mention: in an internal thread, the viewer's vendor only. */
  people: readonly CommentMention[]
  /** Set for a member of a vendor organization who may share: the client an
   *  internal thread can be shared with. */
  clientName?: string | null
  /** The viewer's reply stays in their vendor organization, also in a thread
   *  the client reads. */
  replyInternal?: boolean
  /** Typing @ in the reply box: load `people` now. */
  onMentionStart?: () => void
  mutations: CommentMutations
  /** The open segment's text, where the thread's words are found again. */
  text: AnchorText
  /** Marks the thread's words in the segment, or clears the mark (null). */
  onShowAnchor?: (at: Omit<CommentAnchor, 'quote'> | null) => void
}

/** One comment thread on a segment: its first comment, the replies, and
 *  Reply and Resolve (or Reopen). Anyone who may open the segment may
 *  resolve or reopen; a reply to a resolved thread reopens it. A thread a
 *  vendor's member started is internal to the vendor, and marked so, until
 *  one of its people shares it with the client, which cannot be undone. A
 *  reply only the vendor reads, in a thread the client reads, is marked the
 *  same way. */
export function CommentThreadCard({ thread, meId, people, clientName, replyInternal, onMentionStart, mutations, text, onShowAnchor }: Props) {
  const [replying, setReplying] = useState(false)
  const [sharing, setSharing] = useState(false)
  const { root, replies } = thread
  const anchor = commentAnchor(root)
  const found = anchor ? locateAnchor(text[anchor.side], anchor) : null
  const mark = anchor && found && onShowAnchor ? () => onShowAnchor({ side: anchor.side, ...found }) : undefined
  const unmark = mark ? () => onShowAnchor?.(null) : undefined
  const resolved = !!root.resolved_at
  const busy = mutations.setResolved.isPending && mutations.setResolved.variables?.commentId === root.id

  return (
    <div data-testid="comment-thread" data-thread-id={root.id} data-resolved={resolved || undefined} className="text-xs border border-border rounded p-2 bg-muted"
      onMouseEnter={mark} onMouseLeave={unmark} onFocusCapture={mark} onBlurCapture={unmark}>
      {anchor && (
        <div className="mb-1 flex items-start gap-1.5" data-testid="comment-anchor">
          <Hint label={`On the ${anchorSideLabel(anchor.side)}`}><p className="min-w-0 flex-1 line-clamp-2 border-l-2 border-border pl-1.5 italic text-muted-foreground">“{anchor.quote}”</p></Hint>
          {!found && <Chip size="small" color="yellow" data-testid="comment-anchor-changed">Text changed</Chip>}
        </div>
      )}
      {root.internal && (
        <div className="mb-1">
          <InternalChip tooltip="Only your organization reads this thread." testId="comment-internal" />
        </div>
      )}
      <CommentItem comment={root} meId={meId} onDelete={id => mutations.remove.mutate(id)} />
      {replies.length > 0 && (
        <div className="mt-1.5 ml-1 space-y-1.5 border-l border-border pl-2">
          {replies.map(r => (
            <CommentItem key={r.id} comment={r} meId={meId} onDelete={id => mutations.remove.mutate(id)} internal={r.internal && !root.internal} />
          ))}
        </div>
      )}
      {replying ? (
        <div className="mt-1.5">
          <CommentComposer
            placeholder={root.internal || replyInternal ? 'Reply internally...' : 'Reply...'}
            submitLabel="Reply"
            people={people}
            onMentionStart={onMentionStart}
            autoFocus
            pending={mutations.create.isPending}
            onSubmit={content => mutations.create.mutateAsync({ content, parentId: root.id }).then(() => setReplying(false))}
            onCancel={() => setReplying(false)}
            testIdPrefix="comment-reply"
            footer={replyInternal && !root.internal && (
              <p className="text-[10px] text-muted-foreground" data-testid="comment-reply-internal-hint">Only your organization reads your reply.</p>
            )}
          />
        </div>
      ) : (
        <div className="mt-1 flex items-center gap-1">
          <Button variant="ghost" size="xs" startIcon={<Reply />} onClick={() => setReplying(true)} data-testid="comment-reply">
            Reply
          </Button>
          <Button
            variant="ghost"
            size="xs"
            startIcon={resolved ? <RotateCcw /> : <CircleCheck />}
            loading={busy}
            onClick={() => mutations.setResolved.mutate({ commentId: root.id, resolved: !resolved })}
            data-testid={resolved ? 'comment-reopen' : 'comment-resolve'}
          >
            {resolved ? 'Reopen' : 'Resolve'}
          </Button>
          {root.internal && clientName && (
            <Button
              variant="ghost"
              size="xs"
              startIcon={<Share2 />}
              loading={mutations.share.isPending && mutations.share.variables === root.id}
              onClick={() => setSharing(true)}
              tooltip={`Share with ${clientName}`}
              data-testid="comment-share"
            >
              Share
            </Button>
          )}
          {resolved && (
            <span className="ml-auto text-[10px] text-muted-foreground" data-testid="comment-resolved-by">
              {root.resolved_by_name ? `Resolved by ${root.resolved_by_name}` : 'Resolved'}
            </span>
          )}
        </div>
      )}
      {clientName && (
        <ConfirmDialog
          open={sharing}
          onOpenChange={setSharing}
          title={`Share with ${clientName}?`}
          description={`${clientName} will read this thread and every reply in it. This cannot be undone.`}
          actionLabel="Share"
          variant="default"
          onConfirm={() => mutations.share.mutate(root.id)}
          testId="comment-share-confirm"
        />
      )}
    </div>
  )
}

/** The mark of a thread or a reply only the viewer's vendor organization reads. */
function InternalChip({ tooltip, testId }: { tooltip: string; testId: string }) {
  return <Chip size="small" icon={<Lock />} tooltip={tooltip} data-testid={testId}>Internal</Chip>
}

interface ItemProps {
  comment: SegmentComment
  meId: number | null | undefined
  onDelete: (id: number) => void
  /** A reply only the viewer's vendor organization reads, in a thread others read. */
  internal?: boolean
}

function CommentItem({ comment: c, meId, onDelete, internal }: ItemProps) {
  if (c.deleted) {
    return <p className="italic text-muted-foreground" data-testid="comment-deleted">Comment deleted</p>
  }
  return (
    <div data-testid="comment" data-comment-id={c.id}>
      <div className="flex justify-between items-start">
        <span className="flex items-center gap-1.5">
          <Hint label={importedBy(c)}><span className="font-medium text-gray-700 dark:text-gray-300">{commentAuthor(c)}</span></Hint>
          {c.from_segment && (
            <Chip size="small" data-testid="comment-from-segment">From segment {c.from_segment}</Chip>
          )}
          {internal && <InternalChip tooltip="Only your organization reads this reply." testId="comment-reply-internal" />}
        </span>
        {canDeleteComment(c, meId) && (
          <DeleteButton
            size="icon-xs"
            onClick={() => onDelete(c.id)}
            data-testid="comment-delete"
            aria-label="Delete comment"
            tooltip="Delete comment"
          />
        )}
      </div>
      <p className="text-gray-600 dark:text-gray-400 mt-0.5 whitespace-pre-wrap"><CommentText comment={c} meId={meId} /></p>
      <span className="text-[9px] text-gray-400 dark:text-gray-600 mt-1 block">
        {formatDateTime(c.created_at)}
      </span>
    </div>
  )
}

/** A comment's text with each mention as a chip: blue when it is you. */
function CommentText({ comment: c, meId }: { comment: SegmentComment; meId: number | null | undefined }) {
  return splitMentions(c.content, c.mentions ?? []).map((part, i) =>
    'text' in part
      ? <span key={i}>{part.text}</span>
      : (
        <Chip key={i} size="small" color={part.mention.kind === 'user' && part.mention.id === meId ? 'blue' : 'grey'}
          className="align-baseline" data-testid="comment-mention">
          {mentionLabel(part.mention)}
        </Chip>
      ),
  )
}
