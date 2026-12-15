import { useCallback, useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'
import { getMe, listComments, listMentionable } from '../api'
import { queryKeys } from '../lib/query-keys'
import { commentsReachClient, isVendorOrg } from '../lib/roles'
import { drawAttention } from '../lib/attention'
import { findCommentThread, groupCommentThreads, type CommentThread } from '../lib/comment-threads'
import type { CommentMention } from '../lib/comment-mentions'
import { anchorSideLabel, type AnchorText, type CommentAnchor, type CommentAnchorActions } from '../lib/comment-anchors'
import { TextQuote, X } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '@/components/ui/button'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import { CommentComposer } from './comments/CommentComposer'
import { CommentThreadCard } from './comments/CommentThreadCard'
import { useCommentMutations } from './comments/useCommentMutations'

interface Props {
  translationId: number | null
  /** The open segment's plain source and translation, where a thread's
   *  words are found again. */
  sourceText?: string
  targetText?: string
  /** The open segment's selection and highlight; without it, comments are
   *  on the whole segment only. */
  anchors?: CommentAnchorActions
}

const NO_PEOPLE: CommentMention[] = []

export default function CommentPanel({ translationId, sourceText = '', targetText = '', anchors }: Props) {
  if (!translationId) {
    return <p className="text-xs text-gray-400">Select a segment to view comments.</p>
  }
  return <CommentThreads translationId={translationId} text={{ source: sourceText, target: targetText }} anchors={anchors} />
}

/** A segment's comment threads: the open ones, then the resolved ones behind
 *  a toggle, then the box that starts a new thread. A link with
 *  ?comment=<comment id> (a mention or reply notice) scrolls to that comment
 *  and rings it. A member of a vendor organization starts a thread internal
 *  to the vendor unless they tick Share with the client; an internal thread
 *  may mention the vendor only. A member whose comments may not reach the
 *  client (commentsReachClient) has no way to share, and their reply in a
 *  thread the client reads stays in the vendor. */
function CommentThreads({ translationId, text, anchors }: { translationId: number; text: AnchorText; anchors?: CommentAnchorActions }) {
  // The words the next new thread is about, picked with Comment on selection.
  const [pendingAnchor, setPendingAnchor] = useState<CommentAnchor | null>(null)
  const [searchParams, setSearchParams] = useSearchParams()
  // The comment a link names (?comment=). The panel rings it and drops the
  // parameter, so a parameter still in the URL is a ring still to do: a link
  // followed again, even to the same comment, rings it again. focusId outlives
  // the parameter, so a resolved thread's list stays open after the ring.
  const linked = Number(searchParams.get('comment')) || null
  const [focusId, setFocusId] = useState(linked)
  if (linked !== null && linked !== focusId) setFocusId(linked)
  // null until the user toggles the resolved list: open when the linked
  // thread is resolved, else closed.
  const [showResolved, setShowResolved] = useState<boolean | null>(null)
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const { data: comments } = useQuery({
    queryKey: queryKeys.comments.byTranslation(translationId),
    queryFn: () => listComments(translationId),
  })
  // Who may be mentioned: loaded the first time someone types @ on this
  // segment, not for every segment opened. The list fills in when it lands.
  const [mentioning, setMentioning] = useState(false)
  const startMention = useCallback(() => setMentioning(true), [])
  const { data: people = NO_PEOPLE } = useQuery({
    queryKey: queryKeys.comments.mentionable(translationId),
    queryFn: () => listMentionable(translationId),
    enabled: mentioning,
    staleTime: 60_000,
  })
  const vendorMember = isVendorOrg(me)
  // The client this member can share an internal thread with: null outside a
  // vendor org, and for a member whose comments may not reach the client.
  const clientName = vendorMember && commentsReachClient(me) ? me?.client_org_name ?? 'your client' : null
  // Whatever this member writes stays in their vendor.
  const vendorOnly = vendorMember && clientName == null
  const { data: internalPeople = NO_PEOPLE } = useQuery({
    queryKey: queryKeys.comments.mentionable(translationId, true),
    queryFn: () => listMentionable(translationId, true),
    enabled: mentioning && vendorMember,
    staleTime: 60_000,
  })
  // A vendor member's new thread: shared with the client, or internal.
  const [shareNew, setShareNew] = useState(false)
  const internalNew = vendorMember && !shareNew
  const { open, resolved } = useMemo(() => groupCommentThreads(comments ?? []), [comments])
  const mutations = useCommentMutations(translationId)
  const threadCard = (t: CommentThread) => (
    <CommentThreadCard key={t.root.id} thread={t} meId={me?.id} people={t.root.internal || vendorOnly ? internalPeople : people}
      clientName={clientName} replyInternal={vendorOnly}
      onMentionStart={startMention} mutations={mutations} text={text} onShowAnchor={anchors?.show} />
  )
  const threadOf = (id: number | null) => (id == null ? undefined : findCommentThread([...open, ...resolved], id))
  const focusThread = threadOf(focusId)
  const linkedThread = threadOf(linked)
  // A link to a resolved thread opens the resolved list again, even after the
  // user closed it.
  if (linkedThread?.root.resolved_at && showResolved !== null) setShowResolved(null)
  const resolvedShown = showResolved ?? !!focusThread?.root.resolved_at

  useEffect(() => {
    if (!linkedThread) return
    // A reply is rung on its own, so a long thread scrolls to it. A deleted
    // reply shows no text to point at: its thread is rung. The sections above
    // the comments are still loading when a link opens the editor, and the
    // grid scrolls to the segment at the same time: follow the target.
    const reply = linkedThread.replies.find(r => r.id === linked && !r.deleted)
    drawAttention({
      target: reply ? `[data-comment-id="${reply.id}"]` : `[data-thread-id="${linkedThread.root.id}"]`,
      follow: true,
    })
    setSearchParams(prev => {
      const next = new URLSearchParams(prev)
      next.delete('comment')
      return next
    }, { replace: true })
  }, [linkedThread, linked, setSearchParams])
  // A thread's words stay marked only while it is pointed at.
  useEffect(() => () => anchors?.show(null), [anchors])

  const pickSelection = () => {
    const a = anchors?.get() ?? null
    if (a) setPendingAnchor(a)
    else toast.info('Select words in the source or the translation first.')
  }

  return (
    <div className="space-y-2">
      {open.length === 0 && resolved.length === 0 ? (
        <p className="text-xs text-gray-400 dark:text-gray-500">No comments yet</p>
      ) : (
        <div className="space-y-2 max-h-[320px] overflow-y-auto">
          {open.map(threadCard)}
          {open.length === 0 && <p className="text-xs text-gray-400 dark:text-gray-500">No open comments</p>}
          {resolved.length > 0 && (
            <>
              <DisclosureToggle open={resolvedShown} onToggle={() => setShowResolved(!resolvedShown)} controls="comment-resolved-threads" data-testid="comment-show-resolved">
                Resolved ({resolved.length})
              </DisclosureToggle>
              {resolvedShown && (
                <div id="comment-resolved-threads" className="space-y-2">
                  {resolved.map(threadCard)}
                </div>
              )}
            </>
          )}
        </div>
      )}

      {anchors && (
        pendingAnchor ? (
          <div className="flex items-center gap-1 text-xs text-muted-foreground" data-testid="comment-pending-anchor">
            <span className="min-w-0 truncate">On the {anchorSideLabel(pendingAnchor.side)}: “{pendingAnchor.quote}”</span>
            <Button variant="ghost" size="icon-xs" aria-label="Comment on the whole segment" tooltip="Comment on the whole segment"
              onClick={() => setPendingAnchor(null)} data-testid="comment-pending-anchor-clear"><X /></Button>
          </div>
        ) : (
          <Button variant="ghost" size="xs" startIcon={<TextQuote />} onClick={pickSelection} data-testid="comment-on-selection">
            Comment on selection
          </Button>
        )
      )}
      <CommentComposer
        placeholder={internalNew ? 'Add an internal comment...' : 'Add a comment...'}
        submitLabel="Add"
        people={internalNew ? internalPeople : people}
        onMentionStart={startMention}
        pending={mutations.create.isPending && mutations.create.variables?.parentId == null}
        onSubmit={content => mutations.create.mutateAsync({ content, anchor: pendingAnchor ?? undefined, share: clientName != null ? shareNew : undefined })
          .then(() => { setPendingAnchor(null); setShareNew(false) })}
        testIdPrefix="comment"
        footer={clientName != null && (
          <CheckboxField size="compact" checked={shareNew} onChange={setShareNew} label={`Share with ${clientName}`} data-testid="comment-share-new" />
        )}
      />
    </div>
  )
}
