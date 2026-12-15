import type { JSONContent } from '@tiptap/core'

/**
 * Mentions in segment comments. A comment's text stores each one as a token,
 * `@[user:42]` or `@[vendor:7]`, and the server lists their names beside it
 * (`mentions`). Mirrors `internal/comments/mentions.go`.
 */
export interface CommentMention {
  kind: 'user' | 'vendor'
  id: number
  /** Empty for someone no longer in the organization. */
  name: string
}

const TOKEN = /@\[(user|vendor):(\d+)\]/g

/** The token a mention is stored as, also the mention node's id. */
export function mentionKey(m: Pick<CommentMention, 'kind' | 'id'>): string {
  return `${m.kind}:${m.id}`
}

export type CommentPart = { text: string } | { mention: CommentMention }

/** Splits a comment's text into text runs and mentions, for display. */
export function splitMentions(content: string, mentions: readonly CommentMention[]): CommentPart[] {
  const byKey = new Map(mentions.map(m => [mentionKey(m), m]))
  const parts: CommentPart[] = []
  let last = 0
  for (const m of content.matchAll(TOKEN)) {
    if (m.index > last) parts.push({ text: content.slice(last, m.index) })
    const kind = m[1] as CommentMention['kind']
    const id = Number(m[2])
    parts.push({ mention: byKey.get(`${kind}:${id}`) ?? { kind, id, name: '' } })
    last = m.index + m[0].length
  }
  if (last < content.length) parts.push({ text: content.slice(last) })
  return parts
}

/** How a mention reads: @ and the name, or "@former member". */
export function mentionLabel(m: CommentMention): string {
  return `@${m.name || 'former member'}`
}

/**
 * Plain text → a one-paragraph document whose mention tokens are mention
 * nodes and whose newlines are hard breaks (`MENTION_SERIALIZERS` writes it
 * back exactly).
 */
export function toMentionDoc(text: string, people: readonly CommentMention[]): JSONContent {
  const content: JSONContent[] = []
  text.split('\n').forEach((line, i) => {
    if (i > 0) content.push({ type: 'hardBreak' })
    for (const part of splitMentions(line, people)) {
      if ('text' in part) content.push({ type: 'text', text: part.text })
      else content.push({ type: 'mention', attrs: { id: mentionKey(part.mention), label: part.mention.name } })
    }
  })
  return { type: 'doc', content: [{ type: 'paragraph', content }] }
}

/** Serializers for `editor.getText()`: a mention emits its token, a hard break its newline. */
export const MENTION_SERIALIZERS = {
  mention: ({ node }: { node: { attrs: Record<string, unknown> } }) => `@[${node.attrs.id as string}]`,
  hardBreak: () => '\n',
}

/** The people a typed `@query` matches, by any word of their name, at most `limit`. */
export function filterMentionable(people: readonly CommentMention[], query: string, limit = 8): CommentMention[] {
  const q = query.trim().toLowerCase()
  const hits = q === '' ? people : people.filter(p => p.name.toLowerCase().split(/\s+/).some(w => w.startsWith(q)) || p.name.toLowerCase().startsWith(q))
  return hits.slice(0, limit)
}
