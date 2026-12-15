import { useCallback, useEffect, useRef } from 'react'
import { useLatestRef } from '@/hooks/useLatestRef'
import { chipPlainText, flattenRichText, hasXliffTags, type TipTapNode } from '@/lib/xliff-tiptap'
import { decodeEntities } from '@/lib/xliff-tag-label'
import { segmentAt, setSegmentText } from '@/lib/preview-marks'

/** The class the active segment's elements carry in the frame. */
export const ACTIVE_CLASS = 'ol-active'

const HTML_ENTITY = /^&(#\d+|#x[0-9a-f]+|[a-z][a-z0-9]*);$/i

const MARKUP_TAG = /^<[^<>]*>$/

/** A JSX expression, which the MDX preview leaves out. */
const MDX_EXPRESSION = /^\{[\s\S]*\}$/

/** Whether the preview of format draws the code a tag pattern protects: a
 *  markup tag is drawn as formatting, an MDX { } expression not at all. */
function drawsCode(markup: string, format: string | undefined): boolean {
  return !MARKUP_TAG.test(markup) && !(format === 'mdx' && MDX_EXPRESSION.test(markup))
}

/** A chip's text in the preview: a protected HTML entity (&nbsp;) is the
 *  character it renders as, the code a tag pattern protects ({{ name }}) is
 *  shown as written when the preview draws it, any other tag its plain text
 *  (chipPlainText). */
function chipText(chip: TipTapNode, format: string | undefined): string {
  const markup = decodeEntities(String(chip.attrs?.originalMarkup ?? ''))
  if (!HTML_ENTITY.test(markup)) {
    return chip.attrs?.ctype === 'x-pattern' && drawsCode(markup, format) ? markup : chipPlainText(chip.attrs)
  }
  const decoder = document.createElement('textarea')
  decoder.innerHTML = markup
  return decoder.value
}

/** Segment text as the preview of format shows it: tags dropped, their text kept. */
function previewText(text: string, format: string | undefined): string {
  return hasXliffTags(text) ? flattenRichText(text, chip => chipText(chip, format)) : text
}

/** Text compared without its no-break spaces, and with each run of other
 *  spaces as one: the editor's draft has no text for a no-break space tag
 *  (&nbsp;) that the document shows as one. */
const words = (s: string) => s.replace(/\u00a0/g, '').replace(/\s+/g, ' ').trim()

/** Whether elements already show text, so writing it would only drop their formatting. */
function shows(elements: readonly HTMLElement[], text: string): boolean {
  return words(elements.map(el => el.textContent ?? '').join('')) === words(text)
}

export interface PreviewSyncOptions {
  /** The frame's document once its segments are resolved; null while loading. */
  doc: Document | null
  segments: ReadonlyMap<number, HTMLElement[]>
  activeSegmentId: number | null
  /**
   * The open segment's text as typed, and its source for when the draft is
   * empty (an untranslated segment shows its source, as the export writes it).
   * Null on the source side, where drafts don't show.
   */
  draft: { text: string; source: string } | null
  /** Translations the editor has loaded, by segment id. One saved after the
   *  preview loaded replaces the text the preview was rendered with. Null on
   *  the source side. */
  saved: ReadonlyMap<number, string> | null
  onSelect: (segmentId: number) => void
  /** The file's format, which decides how tag-pattern code shows. */
  format?: string
}

/**
 * Keeps a rendered preview in step with the editor: the active segment
 * highlighted and scrolled into view, its draft shown live, translations saved
 * since the render shown in place, and a click on a segment opening it.
 */
export function usePreviewSync({ doc, segments, activeSegmentId, draft, saved, onSelect, format }: PreviewSyncOptions): void {
  const onSelectRef = useLatestRef(onSelect)

  // A click opens the segment under it and never follows a link: the frame
  // runs no script, but an anchor would still navigate it.
  useEffect(() => {
    if (!doc) return
    const onClick = (e: MouseEvent) => {
      e.preventDefault()
      const id = segmentAt(e.target)
      if (id !== null) onSelectRef.current(id)
    }
    doc.addEventListener('click', onClick, true)
    return () => doc.removeEventListener('click', onClick, true)
  }, [doc, onSelectRef])

  // Each segment's text as rendered, piece by piece. Text written in drops a
  // segment's formatting; when the text comes back to the rendered one (an
  // edit undone, the empty draft of an editor still loading), the rendered
  // pieces, and with them the formatting around them, come back too.
  const renderedRef = useRef(new Map<number, string[]>())
  useEffect(() => {
    renderedRef.current = new Map([...segments].map(([id, elements]) => [id, elements.map(el => el.textContent ?? '')]))
  }, [segments])
  const show = useCallback((id: number, elements: readonly HTMLElement[], plain: string) => {
    const rendered = renderedRef.current.get(id)
    if (rendered && words(rendered.join('')) === words(plain)) {
      elements.forEach((el, i) => { if (el.textContent !== rendered[i]) el.textContent = rendered[i] })
    } else if (!shows(elements, plain)) {
      setSegmentText(elements, plain)
    }
  }, [])

  // Translations saved since the render. The first text seen for a segment is
  // what the render showed; a later, different one is written in.
  const seenRef = useRef(new Map<number, string>())
  useEffect(() => { seenRef.current = new Map() }, [doc])
  useEffect(() => {
    if (!doc || !saved) return
    const seen = seenRef.current
    for (const [id, text] of saved) {
      if (!text) continue
      const before = seen.get(id)
      seen.set(id, text)
      const elements = segments.get(id)
      if (before === undefined || before === text || !elements || id === activeSegmentId) continue
      show(id, elements, previewText(text, format))
    }
  }, [doc, saved, segments, activeSegmentId, show, format])

  // The active segment's draft, live. Text the preview shows as rendered keeps
  // its formatting, so opening a segment keeps it until it is edited.
  useEffect(() => {
    if (!doc || !draft || activeSegmentId === null) return
    const elements = segments.get(activeSegmentId)
    if (!elements) return
    show(activeSegmentId, elements, previewText(draft.text || draft.source, format))
  }, [doc, segments, activeSegmentId, draft, show, format])

  // Highlight, and scroll only when the segment is out of view.
  useEffect(() => {
    if (!doc || activeSegmentId === null) return
    const elements = segments.get(activeSegmentId)
    if (!elements?.length) return
    for (const el of elements) el.classList.add(ACTIVE_CLASS)
    const view = doc.defaultView
    const first = elements[0]
    const box = first.getBoundingClientRect()
    if (view && (box.top < 0 || box.bottom > view.innerHeight || box.left < 0 || box.right > view.innerWidth)) {
      const near = Math.abs(box.top) < view.innerHeight * 2
      first.scrollIntoView({ block: 'nearest', inline: 'nearest', behavior: near ? 'smooth' : 'auto' })
    }
    return () => { for (const el of elements) el.classList.remove(ACTIVE_CLASS) }
  }, [doc, segments, activeSegmentId])
}
