/**
 * The changes between two versions of a longer text, such as an issue's
 * description, as rows of lines. Lines are compared first, so an unchanged
 * paragraph stays one row; each run of changed lines is one block, which the
 * renderer marks word by word (lib/track-changes.ts). `foldRows` keeps the
 * changes and the lines next to them, and folds the rest into gaps.
 */
import { DIFF_DELETE, DIFF_INSERT, lineDiff } from './text-diff'

export type DiffRow =
  | { kind: 'same'; text: string }
  /** A run of changed lines: the text it removed and the text it added. */
  | { kind: 'change'; removed: string; added: string }
  /** Unchanged lines left out. */
  | { kind: 'gap'; lines: number }

const dropFinalBreak = (s: string) => s.replace(/\n$/, '')

/** Every line of `after`, and of `before` where it differs, in order. */
export function diffRows(before: string, after: string): DiffRow[] {
  const rows: DiffRow[] = []
  let removed = '', added = ''
  const flush = () => {
    if (removed || added) rows.push({ kind: 'change', removed: dropFinalBreak(removed), added: dropFinalBreak(added) })
    removed = added = ''
  }
  // A final line break on both sides, so a last line compares equal to the
  // same line followed by more.
  for (const [op, text] of lineDiff(`${before}\n`, `${after}\n`)) {
    if (op === DIFF_DELETE) removed += text
    else if (op === DIFF_INSERT) added += text
    else {
      flush()
      for (const line of dropFinalBreak(text).split('\n')) rows.push({ kind: 'same', text: line })
    }
  }
  flush()
  return rows
}

/**
 * `rows` with only the changes and `context` unchanged lines on each side;
 * the other unchanged lines become gaps. A gap of one line stays the line.
 */
export function foldRows(rows: DiffRow[], context = 1): DiffRow[] {
  const near = rows.map(r => r.kind !== 'same')
  rows.forEach((r, i) => {
    if (r.kind !== 'change') return
    for (let d = 1; d <= context; d++) {
      if (i - d >= 0) near[i - d] = true
      if (i + d < rows.length) near[i + d] = true
    }
  })
  const out: DiffRow[] = []
  let hidden: DiffRow[] = []
  const flush = () => {
    if (hidden.length === 1) out.push(hidden[0])
    else if (hidden.length > 1) out.push({ kind: 'gap', lines: hidden.length })
    hidden = []
  }
  rows.forEach((r, i) => {
    if (!near[i]) { hidden.push(r); return }
    flush()
    out.push(r)
  })
  flush()
  return out
}
