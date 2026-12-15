import type { SegmentComment } from '@/api'

/** A thread: its first comment, then its replies, oldest first. */
export interface CommentThread {
  root: SegmentComment
  replies: SegmentComment[]
}

/**
 * Groups a segment's comments (oldest first, as the server lists them) into
 * threads, open ones and resolved ones apart, each oldest first. A reply whose
 * thread is not in the list is shown as a thread of its own, so no comment is
 * ever hidden.
 */
export function groupCommentThreads(comments: readonly SegmentComment[]): { open: CommentThread[]; resolved: CommentThread[] } {
  const byRoot = new Map<number, CommentThread>()
  const threads: CommentThread[] = []
  for (const c of comments) {
    if (c.parent_id == null) {
      const t = { root: c, replies: [] }
      byRoot.set(c.id, t)
      threads.push(t)
    }
  }
  for (const c of comments) {
    if (c.parent_id == null) continue
    const t = byRoot.get(c.parent_id)
    if (t) t.replies.push(c)
    else threads.push({ root: c, replies: [] })
  }
  return {
    open: threads.filter(t => !t.root.resolved_at),
    resolved: threads.filter(t => !!t.root.resolved_at),
  }
}

/** The thread a comment is in: as its first comment or as a reply. */
export function findCommentThread(threads: readonly CommentThread[], commentId: number): CommentThread | undefined {
  return threads.find(t => t.root.id === commentId || t.replies.some(r => r.id === commentId))
}

/** A person may delete their own comment, and anyone may delete an AI one. */
export function canDeleteComment(c: SegmentComment, meId: number | null | undefined): boolean {
  if (c.deleted) return false
  return c.user_id == null || c.user_id === meId
}

/** Who wrote a comment. No user is an AI comment; a person with no name left
 *  (a deleted vendor org's work) is "Someone". A reviewer without an account,
 *  whose comment came in with a review file, is named with "(external
 *  review)". */
export function commentAuthor(c: SegmentComment): string {
  if (c.external_author) return `${c.external_author} (external review)`
  return c.author_name || c.author_email || (c.user_id == null ? 'AI' : 'Someone')
}

/** Who imported an external reviewer's comment, for the author's tooltip. */
export function importedBy(c: SegmentComment): string | undefined {
  if (!c.external_author) return undefined
  const who = c.author_name || c.author_email
  return who ? `Imported by ${who}` : undefined
}
