import { flattenInlineNodes, richTextToTipTapContent } from './xliff-tiptap'

/**
 * A tag the target is missing from the source. The structure mirrors the
 * attrs of an `xliffTag` ProseMirror node; `missingTagContent` turns it into
 * the node to insert.
 */
export interface MissingTag {
  tagType: string
  tagId: string
  ctype: string
  tagNum?: number
  rawXml: string
  closing?: boolean
  /** The source element's start tag, as the source chip shows it on hover. */
  originalMarkup?: string
  /** A cross-reference's segment key, which the source chip shows as a term. */
  refKey?: string
  /**
   * The source text just before and after the tag, so tags with the same
   * label (a run of line breaks) can be told apart.
   */
  context?: TagContext
}

/** A few words on each side of a tag in the source; '' at the segment's edge. */
export interface TagContext {
  before: string
  after: string
}

type ChipAttrs = Omit<MissingTag, 'context'>

type InlineNode = ReturnType<typeof richTextToTipTapContent>

/** The tag a chip node stands for; null for any other node. */
function nodeTag(node: InlineNode): ChipAttrs | null {
  if (node.type !== 'xliffTag' || !node.attrs) return null
  return {
    tagType: String(node.attrs.tagType ?? ''),
    tagId: String(node.attrs.tagId ?? ''),
    ctype: String(node.attrs.ctype ?? ''),
    tagNum: typeof node.attrs.tagNum === 'number' ? node.attrs.tagNum : undefined,
    rawXml: String(node.attrs.rawXml ?? ''),
    closing: Boolean(node.attrs.closing),
    ...(node.attrs.originalMarkup ? { originalMarkup: String(node.attrs.originalMarkup) } : {}),
    ...(node.attrs.refKey ? { refKey: String(node.attrs.refKey) } : {}),
  }
}

/** The ProseMirror chip that inserts a missing tag. */
export function missingTagContent(tag: MissingTag) {
  const { tagType, tagId, ctype, tagNum, closing, rawXml, originalMarkup = '', refKey = '' } = tag
  return { type: 'xliffTag', attrs: { tagType, tagId, ctype, tagNum, closing, rawXml, originalMarkup, refKey } }
}

// The tags of a rich text in document order, each with where it sits in the
// flattened text (the segment's plain text unless chipText says otherwise).
// Tolerates plain text (no chips → empty list) and display shorthand like
// `<1>` typed by hand (those don't tokenize as XLIFF tags → not counted).
// `end` is where the text after the tag starts: past the newline a line-break
// tag stands for.
type PlacedChip = { tag: ChipAttrs; offset: number; end: number }

function extractChips(richText: string, chipText?: (chip: InlineNode) => string): { chips: PlacedChip[]; flat: string } {
  if (!richText) return { chips: [], flat: '' }
  const nodes = richTextToTipTapContent(richText).content?.[0]?.content ?? []
  const { flat, offsets } = flattenInlineNodes(nodes, chipText)
  const chips: PlacedChip[] = []
  nodes.forEach((node, i) => {
    const tag = nodeTag(node)
    if (tag) chips.push({ tag, offset: offsets[i], end: offsets[i + 1] ?? flat.length })
  })
  return { chips, flat }
}

/**
 * For the context a reader sees: every line-break tag separates lines, also
 * the XLIFF 1.2 form whose plain text has no break (chipPlainText).
 */
const lineBreakChipText = (chip: InlineNode) => (chip.attrs?.ctype === 'lb' ? '\n' : '')

/** Words of context shown on each side of a tag. */
const CONTEXT_WORDS = 3

/** The flattened text as the hint shows it: other line breaks as ⏎, whitespace collapsed. */
function shown(text: string): string {
  return text.replace(/\n/g, ' ⏎ ').replace(/\s+/g, ' ')
}

/**
 * The few words around a tag in the flattened source, keeping the spacing the
 * source has next to the tag, so `{x}.` stays tight. A line-break tag stands
 * between words, so it gets a space on each side.
 */
function tagContext(flat: string, { offset, end }: PlacedChip): TagContext {
  const pad = end > offset ? ' ' : ''
  const before = shown(flat.slice(0, offset) + pad)
  const after = shown(pad + flat.slice(end))
  const head = new RegExp(`(?<!\\S)(?:\\S+\\s*){0,${CONTEXT_WORDS}}$`).exec(before)!
  const tail = new RegExp(`^\\s*(?:\\S+(?:\\s+\\S+){0,${CONTEXT_WORDS - 1}})?`).exec(after)!
  return {
    before: (before.slice(0, head.index).trim() ? '…' : '') + head[0],
    after: tail[0] + (after.slice(tail[0].length).trim() ? '…' : ''),
  }
}

// Stable identity for matching: tagType + tagId + ctype + open/close.
//
// This deliberately does NOT use the chip's visible label. Labels depend on
// the editor's full-tags toggle, so keying on them
// would let source and target rendered in different modes fail to match.
// ctype and the closing flag tell the halves apart: `</g>` chips share
// tagType='g' and inherit their opening tag's id, so the pair is distinguished
// by direction rather than by display text.
export function chipKey(c: ChipAttrs): string {
  return `${c.tagType}|${c.tagId}|${c.ctype}|${c.closing ? 'close' : 'open'}`
}

/**
 * Diff source vs target as a multiset by chip identity. Returns the source
 * chips that don't have a matching counterpart in target, in source order.
 *
 * Tags are inserted from the source (F8 / Alt+F8 / click). Display shorthand (`<1>`, `{1}`, `</1>`)
 * typed by hand into target does NOT count as a tag — it has no metadata
 * and can't round-trip on export. Only real XLIFF markup
 * (`<bpt id="1">…</bpt>`, `<ph id="X"/>`, etc.) is recognized.
 */
export function getMissingTags(sourceRich: string, targetRich: string): MissingTag[] {
  const { chips: sourceChips, flat } = extractChips(sourceRich, lineBreakChipText)
  if (sourceChips.length === 0) return []

  const targetCounts = new Map<string, number>()
  for (const { tag: c } of extractChips(targetRich).chips) {
    const k = chipKey(c)
    targetCounts.set(k, (targetCounts.get(k) ?? 0) + 1)
  }

  const missing: MissingTag[] = []
  for (const placed of sourceChips) {
    const c = placed.tag
    const k = chipKey(c)
    const remaining = targetCounts.get(k) ?? 0
    if (remaining > 0) {
      targetCounts.set(k, remaining - 1)
      continue
    }
    missing.push({ ...c, context: tagContext(flat, placed) })
  }
  return missing
}

/**
 * Where each source chip sits in the flattened source text (the text the
 * reader sees, chips contributing nothing), grouped by chipKey, in source
 * order. Lets tags be ordered among other things found in that text.
 */
export function chipOffsets(sourceRich: string): Map<string, number[]> {
  const out = new Map<string, number[]>()
  for (const { tag, offset } of extractChips(sourceRich).chips) {
    const key = chipKey(tag)
    out.set(key, [...(out.get(key) ?? []), offset])
  }
  return out
}
