import type { SegmentHistoryEvent } from '../api'
import { flattenRichText, hasXliffTags } from './xliff-tiptap'
import { UPDATE_SOURCE_LABELS } from './file-update'

/** One row in the History panel and the events it stands for. */
export interface HistoryRowModel {
  /** The event whose chip, source and text the row draws. */
  shown: SegmentHistoryEvent
  /** The event the row's time and approval come from: the newest event of a
   *  person's run, or the first appearance of a repeated machine result. */
  status: SegmentHistoryEvent
  /** Every event the row stands for, newest first. */
  events: SegmentHistoryEvent[]
  /** The text before this row, which the row's text is compared with. null
   *  when there is none — the first text, or the first after a clear — and
   *  then nothing on the row is marked. */
  previousText: string | null
}

/** A person's work in a step: their confirms, and confirms without changes. */
const PERSON_KINDS = new Set(['human', 'approved'])
const UNCONFIRMED = 'unconfirmed'
const CLEARED = 'cleared'

const isPerson = (e: SegmentHistoryEvent) => PERSON_KINDS.has(e.kind)

/** An event Update from file wrote, from an XLIFF or a Word or Excel review file. It is
 *  recorded under the importer's name but is the file's, not something they
 *  did in the editor. */
export const fromImport = (e: SegmentHistoryEvent) =>
  typeof e.details?.source === 'string' && e.details.source in UPDATE_SOURCE_LABELS

/** The `unconfirmed` event of an Unconfirm: a person took the approval back
 *  and left the text. */
const fromUnconfirm = (e: SegmentHistoryEvent) => e.kind === UNCONFIRMED && e.details?.source === 'unconfirm'

/** How a history row names the update that wrote it, with the reviewer of a
 *  review file when the import gave one. Null for an event no update wrote. */
export function importLabel(e: SegmentHistoryEvent): string | null {
  if (!fromImport(e)) return null
  const label = UPDATE_SOURCE_LABELS[e.details!.source as string]
  const reviewer = typeof e.details?.reviewer === 'string' ? e.details.reviewer.trim() : ''
  return reviewer ? `${label} (${reviewer})` : label
}

/** One person, one step assignment. The assignment id rather than the step
 *  name, so two adjacent steps that share a name stay apart. */
function sameRun(a: SegmentHistoryEvent, b: SegmentHistoryEvent): boolean {
  return a.job_step_assignment_id === b.job_step_assignment_id && a.created_by === b.created_by
}

/** Two machine events that produced the same thing — a pipeline re-run.
 *  Who triggered the run is not part of the result. */
function sameResult(a: SegmentHistoryEvent, b: SegmentHistoryEvent): boolean {
  return a.kind === b.kind
    && a.text === b.text
    && a.rich_text === b.rich_text
    && a.tm_name === b.tm_name
    && a.tm_match_percent === b.tm_match_percent
    && a.mt_engine_name === b.mt_engine_name
    && a.job_step_assignment_id === b.job_step_assignment_id
    && a.details?.predict_outcome === b.details?.predict_outcome
}

function joins(head: SegmentHistoryEvent, event: SegmentHistoryEvent): boolean {
  if (fromImport(head) || fromImport(event)) return false
  if (fromUnconfirm(head) || fromUnconfirm(event)) return false
  if (isPerson(head) || isPerson(event)) return isPerson(head) && isPerson(event) && sameRun(head, event)
  return sameResult(head, event)
}

/** The text a reader sees for an event: a tagged row renders through its
 *  chips, which show no tag content. */
function displayedText(e: SegmentHistoryEvent): string | null {
  if (e.rich_text && hasXliffTags(e.rich_text)) return flattenRichText(e.rich_text)
  return e.text
}

/**
 * Turn events into the rows the panel draws.
 *
 * A person's consecutive saves in one step are one row with their last text:
 * the steps in between are typing, not history. Every machine event — TM, MT,
 * file import, QE approval, APE, propagation, clear — keeps a row, so a hybrid
 * step reads TM → APE → the reviewer's edit. A machine result repeated by a
 * re-run is shown once, when it first appeared. Each Update from XLIFF event keeps
 * a row of its own.
 *
 * An `unconfirmed` event an edit wrote is dropped unless it is the newest
 * event: someone edited an approved segment, which the edit after it already
 * says. The newest one stays: the segment is sitting edited and unconfirmed
 * right now. One Update from XLIFF or Unconfirm wrote stays too: it lowered
 * the status, or changed only the lock, and left the text, so no later edit
 * says it. Each Unconfirm keeps a row of its own.
 *
 * Input must be newest-first, as the API returns it. This is display only:
 * every event stays in the database, and the reports count them one by one.
 */
export function groupHistoryRows(events: SegmentHistoryEvent[]): HistoryRowModel[] {
  const groups: SegmentHistoryEvent[][] = []
  for (let i = 0; i < events.length; i++) {
    const event = events[i]
    if (event.kind === UNCONFIRMED && i > 0 && !fromImport(event) && !fromUnconfirm(event)) continue
    const last = groups[groups.length - 1]
    if (last && joins(last[0], event)) last.push(event)
    else groups.push([event])
  }

  const rows = groups.map((group): HistoryRowModel => {
    if (isPerson(group[0])) {
      return { shown: group.find(e => e.text != null) ?? group[0], status: group[0], events: group, previousText: null }
    }
    const first = group[group.length - 1]
    return { shown: first, status: first, events: group, previousText: null }
  })

  let running: string | null = null
  for (let i = rows.length - 1; i >= 0; i--) {
    const row = rows[i]
    row.previousText = running
    if (row.shown.kind === CLEARED) running = null
    else if (row.shown.text != null) running = displayedText(row.shown)
  }
  return rows
}

/** Events after which older history translates a different source. */
const SOURCE_CHANGED = new Set(['split', 'joined'])

/** The segment's saved text, as the History panel compares a row with it. */
export interface SavedText {
  text: string | null
  richText: string | null
}

/** Whether a row holds what the segment holds now: its words, and in a tagged
 *  file its tags too, so a version that differs only in its tags can be put
 *  back. A row with no tagged form never differs by tags alone: restoring it
 *  would only strip them. */
function holdsSaved(e: SegmentHistoryEvent, saved: SavedText, plainText: boolean): boolean {
  if (e.text !== saved.text) return false
  return plainText || !e.rich_text || e.rich_text === saved.richText
}

/**
 * The rows the History panel offers to restore, by their `status` event id.
 * A row qualifies when it has text that is not what the segment holds now. A
 * row a join moved in from another segment never does, nor does any row older
 * than the newest split or join: those versions were written for a different
 * source. A split labels its own row with `from_segment` too, and that row is
 * this segment's text.
 */
export function restorableRows(rows: HistoryRowModel[], saved: SavedText, plainText = false): Set<number> {
  const out = new Set<number>()
  for (const row of rows) {
    const { shown } = row
    const movedIn = shown.kind !== 'split' && typeof shown.details?.from_segment === 'string'
    if (shown.text && !movedIn && !holdsSaved(shown, saved, plainText)) out.add(row.status.id)
    if (row.events.some(e => SOURCE_CHANGED.has(e.kind))) break
  }
  return out
}

/** The text a restore puts into the editor: the tagged form, unless the file
 *  is plain text. Old TM rows carry no tagged form, and restore without tags. */
export function restoreText(e: SegmentHistoryEvent, plainText: boolean): string {
  return plainText ? e.text ?? '' : e.rich_text || e.text || ''
}
