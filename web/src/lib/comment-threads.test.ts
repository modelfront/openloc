import { describe, it, expect } from 'vitest'
import type { SegmentComment } from '@/api'
import { canDeleteComment, groupCommentThreads } from './comment-threads'

function comment(id: number, over: Partial<SegmentComment> = {}): SegmentComment {
  return {
    id, translation_id: 1, parent_id: null, user_id: 7, author_name: 'Ann', author_email: null,
    content: `c${id}`, created_at: '2026-11-16T10:00:00Z', deleted: false, resolved_at: null,
    resolved_by_name: null, mentions: [], anchor_side: null, anchor_start: null,
    anchor_end: null, anchor_quote: null, internal: false, ...over,
  }
}

describe('groupCommentThreads', () => {
  it('puts each reply under its thread, oldest first, and splits off resolved threads', () => {
    const list = [
      comment(1),
      comment(2, { resolved_at: '2026-11-16T11:00:00Z' }),
      comment(3, { parent_id: 1 }),
      comment(4, { parent_id: 2 }),
      comment(5, { parent_id: 1 }),
    ]
    const { open, resolved } = groupCommentThreads(list)
    expect(open.map(t => [t.root.id, t.replies.map(r => r.id)])).toEqual([[1, [3, 5]]])
    expect(resolved.map(t => [t.root.id, t.replies.map(r => r.id)])).toEqual([[2, [4]]])
  })

  it('shows a reply whose thread is missing as a thread of its own', () => {
    const { open } = groupCommentThreads([comment(9, { parent_id: 99 })])
    expect(open.map(t => t.root.id)).toEqual([9])
  })
})

describe('canDeleteComment', () => {
  it('allows your own comment and an AI one, never someone else\'s or a deleted placeholder', () => {
    expect(canDeleteComment(comment(1, { user_id: 7 }), 7)).toBe(true)
    expect(canDeleteComment(comment(1, { user_id: null }), 7)).toBe(true)
    expect(canDeleteComment(comment(1, { user_id: 8 }), 7)).toBe(false)
    expect(canDeleteComment(comment(1, { user_id: null, deleted: true }), 7)).toBe(false)
  })
})
