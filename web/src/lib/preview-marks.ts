/**
 * Reads the marks the server puts around every segment's text in a document
 * preview (internal/preview/marks.go):
 *
 *   U+E000 <id> U+E001 text U+E002 <id> U+E003
 *
 * where <id> is the segment id with each digit d written as U+E010+d. The
 * resolver wraps each marked text slice in a `<span data-seg>` (a `<tspan>`
 * in SVG text, which a drawing shows and a span is not) and returns every
 * element that shows a segment, by segment id.
 */

const OPEN = 0xe000
const OPEN_END = 0xe001
const CLOSE = 0xe002
const CLOSE_END = 0xe003
const DIGIT_0 = 0xe010
const DIGIT_9 = 0xe019

/** Every code point of the marks' block. */
const MARK_CHARS = /[\uE000-\uE01F]/g
const HAS_MARK = /[\uE000-\uE01F]/

/** The attribute that names the segments an element shows (space separated). */
const SEGMENT_ATTR = 'data-seg'
/** Class of the spans the resolver makes. */
const SEGMENT_CLASS = 'ol-seg'

const SVG_NS = 'http://www.w3.org/2000/svg'

export const stripMarks = (s: string) => s.replace(MARK_CHARS, '')

type Token =
  | { kind: 'text'; text: string }
  | { kind: 'open' | 'close'; id: number; index: number }

/** Splits a string into text and mark tokens. A broken mark is dropped. */
function tokenize(s: string, counter: { n: number }): Token[] {
  const out: Token[] = []
  let text = ''
  let i = 0
  while (i < s.length) {
    const c = s.charCodeAt(i)
    if (c === OPEN || c === CLOSE) {
      const end = c === OPEN ? OPEN_END : CLOSE_END
      let j = i + 1
      let id = 0
      while (j < s.length && s.charCodeAt(j) >= DIGIT_0 && s.charCodeAt(j) <= DIGIT_9) {
        id = id * 10 + (s.charCodeAt(j) - DIGIT_0)
        j++
      }
      if (j > i + 1 && j < s.length && s.charCodeAt(j) === end) {
        if (text) out.push({ kind: 'text', text })
        text = ''
        out.push({ kind: c === OPEN ? 'open' : 'close', id, index: counter.n++ })
        i = j + 1
        continue
      }
    }
    if (c < 0xe000 || c > 0xe01f) text += s[i]
    i++
  }
  if (text) out.push({ kind: 'text', text })
  return out
}

/** Pairs open and close marks by id in document order; an unpaired mark is
 *  left out. Returns the indexes of the marks that have a partner. */
function pairMarks(tokens: Token[]): Set<number> {
  const paired = new Set<number>()
  const stack: { id: number; index: number }[] = []
  for (const t of tokens) {
    if (t.kind === 'open') stack.push({ id: t.id, index: t.index })
    else if (t.kind === 'close') {
      const at = stack.map(o => o.id).lastIndexOf(t.id)
      if (at < 0) continue
      paired.add(stack[at].index)
      paired.add(t.index)
      stack.splice(at)
    }
  }
  return paired
}

function isInBody(node: Node, body: HTMLElement): boolean {
  const parent = node.parentElement
  if (!parent || !body.contains(parent)) return false
  // Text there is not shown as text, so it cannot hold a span.
  return !parent.closest('style, script, textarea, title, option, select, desc, metadata')
}

/**
 * Turns the marks in doc into `<span data-seg>` elements and returns every
 * element that shows a segment, by segment id: those spans, plus elements
 * the server already gave a `data-seg` (a workbook's cells). Marks where no
 * span can go (attributes, a title) are removed.
 */
export function resolvePreviewMarks(doc: Document): Map<number, HTMLElement[]> {
  const body = doc.body
  for (const el of Array.from(doc.querySelectorAll('*'))) {
    for (const attr of Array.from(el.attributes)) {
      if (HAS_MARK.test(attr.value)) el.setAttribute(attr.name, stripMarks(attr.value))
    }
  }

  const walker = doc.createTreeWalker(doc.documentElement, NodeFilter.SHOW_TEXT)
  const nodes: { node: Text; tokens: Token[] }[] = []
  const counter = { n: 0 }
  // Every shown text node: a range may run through nodes with no mark of their own.
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    const text = n as Text
    if (!body || !isInBody(text, body)) {
      if (HAS_MARK.test(text.data)) text.data = stripMarks(text.data)
      continue
    }
    nodes.push({ node: text, tokens: HAS_MARK.test(text.data) ? tokenize(text.data, counter) : [{ kind: 'text', text: text.data }] })
  }
  const paired = pairMarks(nodes.flatMap(n => n.tokens))

  // Open ranges, innermost last; a range that wrote no text yet gets an empty
  // span at its close, so live text has somewhere to go.
  const open: { id: number; wrote: boolean }[] = []
  for (const { node, tokens } of nodes) {
    // A node outside every range and without marks stays as it is.
    if (open.length === 0 && tokens.length === 1 && tokens[0].kind === 'text') continue
    const frag = doc.createDocumentFragment()
    for (const t of tokens) {
      if (t.kind === 'text') {
        const top = open[open.length - 1]
        if (top) {
          frag.appendChild(segmentSpan(doc, top.id, t.text, node.parentElement))
          top.wrote = true
        } else {
          frag.appendChild(doc.createTextNode(t.text))
        }
      } else if (paired.has(t.index)) {
        if (t.kind === 'open') open.push({ id: t.id, wrote: false })
        else {
          const at = open.map(o => o.id).lastIndexOf(t.id)
          if (at >= 0) {
            if (!open[at].wrote) frag.appendChild(segmentSpan(doc, t.id, '', node.parentElement))
            open.splice(at)
          }
        }
      }
    }
    node.replaceWith(frag)
  }
  return collectSegments(doc)
}

/** A span for a segment's text: a `<tspan>` inside SVG, else a `<span>`. */
function segmentSpan(doc: Document, id: number, text: string, parent: Element | null): HTMLElement {
  // An SVG <tspan> is no HTMLElement, but the callers only use what both have.
  const span = (parent?.namespaceURI === SVG_NS ? doc.createElementNS(SVG_NS, 'tspan') : doc.createElement('span')) as HTMLElement
  span.setAttribute('class', SEGMENT_CLASS)
  span.setAttribute(SEGMENT_ATTR, String(id))
  span.textContent = text
  return span
}

/** Every element with a data-seg, by each segment id it names, in document order. */
export function collectSegments(doc: Document): Map<number, HTMLElement[]> {
  const out = new Map<number, HTMLElement[]>()
  for (const el of Array.from(doc.querySelectorAll<HTMLElement>(`[${SEGMENT_ATTR}]`))) {
    for (const part of (el.getAttribute(SEGMENT_ATTR) ?? '').split(/\s+/)) {
      const id = Number(part)
      if (!part || !Number.isSafeInteger(id)) continue
      const list = out.get(id)
      if (list) list.push(el)
      else out.set(id, [el])
    }
  }
  return out
}

/** The first segment id an element (or its nearest ancestor) shows. */
export function segmentAt(target: EventTarget | null): number | null {
  const el = (target as Element | null)?.closest?.(`[${SEGMENT_ATTR}]`)
  if (!el) return null
  const id = Number((el.getAttribute(SEGMENT_ATTR) ?? '').split(/\s+/)[0])
  return Number.isSafeInteger(id) && id > 0 ? id : null
}

/**
 * Shows text in a segment's place: in its first element, emptying the rest
 * (a range that crossed formatting runs). A cell or span keeps its own style.
 */
export function setSegmentText(elements: readonly HTMLElement[], text: string): void {
  elements.forEach((el, i) => { el.textContent = i === 0 ? text : '' })
}
