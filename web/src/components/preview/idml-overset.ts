import { useEffect } from 'react'

/**
 * InDesign hides the text a frame has no room for (overset text) and marks the
 * frame with a red plus. The IDML preview does the same, so a translation too
 * long for its box shows as a cut box instead of text drawn over the next one.
 */

/** On a frame (`.bx`) whose text does not fit. */
export const OVERSET_CLASS = 'ol-overset'
/** On the text box (`.tx`): the share of its height hidden at the bottom. */
const CUT_VAR = '--ol-cut'
/** The text boxes checked: the preview marks the ones it draws differently
 *  from InDesign (a whole thread in its first frame, balanced columns) with
 *  data-overset="off". */
const CHECKED = '.bx > .tx:not([data-overset="off"])'

export interface LineBox { top: number; bottom: number }

/** The lines of text, from the boxes of its inline pieces: boxes that share
 *  more than half of the shorter one's height are one line. */
export function textLines(rects: readonly LineBox[]): LineBox[] {
  const sorted = rects.filter(r => r.bottom > r.top).sort((a, b) => a.top - b.top)
  const lines: LineBox[] = []
  for (const r of sorted) {
    const last = lines[lines.length - 1]
    const overlap = last ? Math.min(last.bottom, r.bottom) - Math.max(last.top, r.top) : 0
    if (last && overlap > 0.5 * Math.min(last.bottom - last.top, r.bottom - r.top)) {
      last.top = Math.min(last.top, r.top)
      last.bottom = Math.max(last.bottom, r.bottom)
    } else {
      lines.push({ ...r })
    }
  }
  return lines
}

/**
 * The share of the text box to keep, or null when every line fits. limit is
 * the frame's bottom less its inset. A line fits when its middle lies above
 * limit: InDesign keeps a line whose baseline fits and lets the bottoms of its
 * letters hang below the frame, and a frame shorter than its one line still
 * shows it. Lines are cut whole, from the first that does not fit.
 */
export function oversetKeep(box: LineBox, limit: number, lines: readonly LineBox[]): number | null {
  const height = box.bottom - box.top
  if (height <= 0) return null
  let keep = box.top
  for (const line of lines) {
    if (line.top + 0.5 * (line.bottom - line.top) > limit + 0.5) {
      return Math.max(0, (keep - box.top) / height)
    }
    keep = line.bottom
  }
  return null
}

/** Whether a page item turns, slants or scales its frame: its lines then run
 *  across the screen at an angle, and are measured with the turn undone. */
function turned(it: HTMLElement): boolean {
  const view = it.ownerDocument.defaultView as (Window & { DOMMatrixReadOnly?: typeof DOMMatrixReadOnly }) | null
  const transform = view?.getComputedStyle(it).transform
  if (!transform || transform === 'none' || !view?.DOMMatrixReadOnly) return false
  const m = new view.DOMMatrixReadOnly(transform)
  return Math.abs(m.a - 1) > 1e-3 || Math.abs(m.b) > 1e-3 || Math.abs(m.c) > 1e-3 || Math.abs(m.d - 1) > 1e-3
}

/** The boxes of the text in el, line by line: a range over el itself would
 *  also give the box of each whole paragraph. */
function textRects(el: HTMLElement): LineBox[] {
  const doc = el.ownerDocument
  const walker = doc.createTreeWalker(el, NodeFilter.SHOW_TEXT)
  const rects: LineBox[] = []
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    if (!node.nodeValue?.trim()) continue
    const range = doc.createRange()
    range.selectNodeContents(node)
    for (const r of range.getClientRects()) rects.push({ top: r.top, bottom: r.bottom })
  }
  return rects
}

/** Measures one frame's text box and marks or clears its overset. */
function markFrame(tx: HTMLElement) {
  const doc = tx.ownerDocument
  const bx = tx.parentElement!
  // Overset text runs down from the top, whatever the frame's alignment, as
  // in InDesign: the class sets that before the lines are measured.
  bx.classList.add(OVERSET_CLASS)
  const it = tx.closest<HTMLElement>('.it')
  const undo = it && turned(it) ? it.style.transform : null
  if (undo !== null) it!.style.transform = 'none'
  const box = tx.getBoundingClientRect()
  const padBottom = parseFloat(doc.defaultView?.getComputedStyle(tx).paddingBottom ?? '') || 0
  const keep = oversetKeep(box, box.bottom - padBottom, textLines(textRects(tx)))
  if (undo !== null) it!.style.transform = undo
  if (keep === null) {
    bx.classList.remove(OVERSET_CLASS)
    tx.style.removeProperty(CUT_VAR)
    return
  }
  tx.style.setProperty(CUT_VAR, `${+((1 - keep) * 100).toFixed(2)}%`)
}

/** The text boxes of the frames holding nodes. */
function framesOf(nodes: Iterable<Node>): Set<HTMLElement> {
  const out = new Set<HTMLElement>()
  for (const node of nodes) {
    const el = node instanceof Element ? node : node.parentElement
    const tx = el?.closest<HTMLElement>(CHECKED)
    if (tx) out.add(tx)
  }
  return out
}

export interface IdmlOversetOptions {
  /** The frame's document once its segments are resolved; null while loading. */
  doc: Document | null
  format?: string
}

/** Keeps an IDML preview's overset frames marked as its text changes. */
export function useIdmlOverset({ doc, format }: IdmlOversetOptions): void {
  useEffect(() => {
    if (!doc || format !== 'idml') return
    for (const tx of doc.querySelectorAll<HTMLElement>(CHECKED)) markFrame(tx)
    // A typed draft or a saved translation changes the text, not the classes
    // and styles written here, so measuring again cannot loop. Only the frames
    // whose text changed are measured again.
    const observer = new MutationObserver(records => {
      for (const tx of framesOf(records.map(r => r.target))) markFrame(tx)
    })
    observer.observe(doc.body, { subtree: true, childList: true, characterData: true })
    return () => observer.disconnect()
  }, [doc, format])
}
