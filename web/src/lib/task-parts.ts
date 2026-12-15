// The split dialog's arithmetic. A part is stored by the segment position it
// starts at and ends where the next part starts. It is shown by segment
// number, as the editor numbers segments (position + 1), with its words.
import type { PositionWords, TaskPart } from '@/api/task-parts'

/** The most parts one task may have (the server's MaxTaskParts). */
export const MAX_TASK_PARTS = 50

export interface PartRange {
  /** Segment numbers as the editor shows them; `to` is inclusive. Null when
   *  the part holds no segment. */
  from: number
  to: number | null
  words: number
}

/** Each part's segment numbers and words, from the parts' start positions in
 *  file order. One pass over the positions plus a binary search per part, so
 *  a 100k-segment file with 50 parts stays instant. */
export function partRanges(positions: readonly PositionWords[], starts: readonly number[]): PartRange[] {
  // before[i]: the words of positions[0..i).
  const before = new Array<number>(positions.length + 1)
  before[0] = 0
  positions.forEach((p, i) => { before[i + 1] = before[i] + p.words })
  // The index of the first position at or after `pos`.
  const indexAt = (pos: number) => {
    let lo = 0
    let hi = positions.length
    while (lo < hi) {
      const mid = (lo + hi) >> 1
      if (positions[mid].position < pos) lo = mid + 1
      else hi = mid
    }
    return lo
  }
  return starts.map((start, i) => {
    const from = indexAt(start)
    const to = i + 1 < starts.length ? Math.max(from, indexAt(starts[i + 1])) : positions.length
    return {
      from: start + 1,
      to: to > from ? positions[to - 1].position + 1 : null,
      words: before[to] - before[from],
    }
  })
}

/** The starts of n parts of about the same number of words: the first part
 *  starts at 0, each other part at the position where the words before it
 *  come closest to its share. Every part keeps at least one position, so a
 *  job with fewer positions than n gets fewer parts. A job with no words is
 *  split by its number of positions. */
export function equalStarts(positions: readonly PositionWords[], n: number): number[] {
  const count = Math.min(n, positions.length)
  if (count < 1) return []
  const weights = positions.map(p => p.words)
  let total = weights.reduce((a, b) => a + b, 0)
  if (total === 0) {
    weights.fill(1)
    total = weights.length
  }
  const before = [0]
  for (const w of weights) before.push(before[before.length - 1] + w)
  const starts = [0]
  let prev = 0
  for (let k = 1; k < count; k++) {
    const target = Math.floor((total * k) / count)
    const lo = prev + 1
    const hi = positions.length - (count - k)
    let best = lo
    for (let i = lo; i <= hi; i++) {
      if (Math.abs(before[i] - target) < Math.abs(before[best] - target)) best = i
    }
    starts.push(positions[best].position)
    prev = best
  }
  return starts
}

/** Why the starts cannot be saved, or null (the server's CheckStarts): the
 *  first part starts at the beginning, each part after the one before and
 *  within the file, and every part holds a segment. */
export function startsProblem(
  positions: readonly PositionWords[],
  starts: readonly number[],
  ranges: readonly PartRange[] = partRanges(positions, starts),
): string | null {
  if (starts.length < 2) return 'Split the task into at least 2 parts.'
  if (starts.length > MAX_TASK_PARTS) return `Split the task into at most ${MAX_TASK_PARTS} parts.`
  // Segment numbers are positions + 1; the message names the first part whose
  // start is wrong, with the numbers it may take.
  const last = positions.length > 0 ? positions[positions.length - 1].position : 0
  for (let i = 1; i < starts.length; i++) {
    const s = starts[i]
    if (!Number.isInteger(s) || s <= starts[i - 1] || s > last) {
      return `Part ${i + 1} must start between segment ${starts[i - 1] + 2} and ${last + 1}.`
    }
  }
  const empty = ranges.findIndex(r => r.to == null)
  return empty === -1 ? null : `Part ${empty + 1} has no segments.`
}

/** Out-of-part rows give no detail: a part linguist does not see who holds the rest. */
export const OUTSIDE_PART_REASON = "This segment isn't in your part of the split."

/** Why a part linguist may not write the row at this position, or null when
 *  it is in one of their own open parts. */
export function partLockReason(parts: readonly TaskPart[], userId: number, position: number): string | null {
  const holder = parts.find(p => position >= p.start_position && (p.end_position == null || position < p.end_position))
  if (holder?.assigned_to !== userId) return OUTSIDE_PART_REASON
  return holder.status === 'open' ? null : 'You completed your part. A manager can reopen it.'
}

/** The due date a linguist works to on a split task: the first among their
 *  open parts (among all of them once every part is done); null when none has one. */
export function partsDue(parts: readonly Pick<TaskPart, 'deadline' | 'status'>[]): string | null {
  const open = parts.filter(p => p.status === 'open')
  const times = (open.length > 0 ? open : parts).flatMap(p => (p.deadline ? [p.deadline] : []))
  return times.reduce<string | null>((a, b) => (a === null || new Date(b) < new Date(a) ? b : a), null)
}
