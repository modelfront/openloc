import type { Translation } from '../api'
import { hasXliffTags } from './xliff-tiptap'

/**
 * Whether a translation has a target. active_text is null (none), text, or
 * '' for the target of a tag-only segment, whose tags are in active_rich_text.
 * The same rule as the server's (segtarget.Has, `active_text IS NOT NULL`).
 */
export function hasTarget<T extends { active_text?: string | null }>(t: T | undefined | null): t is T & { active_text: string } {
  return t?.active_text != null
}

/**
 * A tag-only segment: no source text, only inline tags (a page-number field,
 * an image anchor). Its target may be its tags alone.
 */
export function isTagOnly(text: string | null | undefined, richText: string | null | undefined): boolean {
  return (text ?? '').trim() === '' && !!richText && hasXliffTags(richText)
}

export type DisplayStatus =
  | 'untranslated'
  | 'pre_translated'
  | 'needs_review'
  | 'auto_approved'
  | 'approved'

/**
 * Derive the UI-facing segment status from a translation row.
 *
 * The DB `status` column holds three values (needs_review / auto_approved /
 * approved). Approved and Draft belong to the job's current workflow step:
 * each new step puts approved segments back to needs_review and clears every
 * edit mark; auto_approved stays. "untranslated" and
 * "pre_translated" are *derived* — this helper mirrors the predicates of
 * GetJobTranslationCounts in the Go SQL:
 *
 *   - untranslated   : no target yet (hasTarget)
 *   - pre_translated : text nobody edited in this step and no AI verdict from
 *                      this step — machine output, or an earlier step's work,
 *                      awaiting review
 *   - needs_review   : edited in this step OR given an AI verdict in it, not
 *                      yet confirmed
 *   - auto_approved  : pipeline auto-approved (predict approved)
 *   - approved       : human-confirmed
 *
 * `predictedBeforeStep` says the row's AI verdict came from an earlier step
 * (GET /jobs/{id}/step-statuses); it is history there, not work to do.
 *
 * Every status chip, color, and filter pill keys off this derived value rather
 * than the raw `status`, since the raw column cannot distinguish the first
 * three states.
 */
export function deriveDisplayStatus(
  t: Translation | undefined | null,
  opts?: { predictedBeforeStep?: boolean },
): DisplayStatus {
  return deriveStatus(t && {
    status: t.status,
    hasText: hasTarget(t),
    stepEdited: !!t.step_edited,
    predicted: !!t.predict_outcome?.valid,
  }, opts)
}

/** What the display status is derived from; the editor index carries exactly this. */
export interface StatusFacts {
  status: string
  hasText: boolean
  stepEdited: boolean
  /** The row carries an AI verdict. */
  predicted: boolean
}

/** deriveDisplayStatus over the facts alone; null means no translation row. */
export function deriveStatus(
  f: StatusFacts | undefined | null,
  opts?: { predictedBeforeStep?: boolean },
): DisplayStatus {
  if (!f) return 'untranslated'
  if (f.status === 'approved') return 'approved'
  if (f.status === 'auto_approved') return 'auto_approved'
  // Only 'needs_review' remains as a raw value; everything below derives.
  if (!f.hasText) return 'untranslated'
  const predictedThisStep = f.predicted && !opts?.predictedBeforeStep
  if (!f.stepEdited && !predictedThisStep) return 'pre_translated'
  return 'needs_review'
}

/** Status-column icon name for a segment the assistant confirmed. */
export const ASSISTANT_CONFIRMED_LABEL = 'Confirmed by assistant'

/**
 * An approved row the assistant confirmed (translations.confirmed_via). It
 * stays out of translation memory until a person confirms it, which resets
 * the marker — so the editor labels it.
 */
export function isAssistantConfirmed(t: { status: string; confirmed_via?: string } | undefined | null): boolean {
  return t?.status === 'approved' && t.confirmed_via === 'assistant'
}

export type MatchChip =
  | 'tm_repetition_source' // N%→ TM match that is also a repetition source
  | 'repetition_source' // →R  first occurrence; confirming auto-propagates
  | 'tm_repetition'     // ⇢N% repetition whose bilingual file recorded a TM match
  | 'repetition'        // ⇢R  same source appears earlier in the file
  | 'tm'                // N%  TM match with percent
  | 'ape'               // APE MT post-edited by APE (origin='ape' implies MT lineage)
  | 'mt'                // MT  raw machine translation
  | 'file'              // File bilingual file import

/**
 * The Match column shows exactly ONE provenance chip per row (mutually
 * exclusive by design — locks and QA dots stack separately). Priority:
 *
 *   TM repetition source > repetition source > TM repetition > repetition > TM % > APE > MT > File
 *
 * Repetition chips win because they change confirm behavior (propagation),
 * except over a repetition source's TM %: that is a quality signal, so the
 * row keeps it and adds the arrow. A later repetition filled from a TM shows
 * that TM % too, whether OpenLoc or the bilingual file found it; a
 * propagated text that differs marks the match edited, so the chip turns to
 * an outline. Within origin
 * lineage, `ape` outranks `mt` because it's the more specific transformation
 * (APE rewrote the MT output — the chip says so; rendering "MT" there would
 * hide the post-edit).
 */
export function deriveMatchChip(args: {
  isRepetitionSource?: boolean
  isRepetition?: boolean
  origin: string // '' when no automation lineage
}): MatchChip | null {
  if (args.isRepetitionSource) return args.origin === 'tm' ? 'tm_repetition_source' : 'repetition_source'
  if (args.isRepetition) return args.origin === 'tm' ? 'tm_repetition' : 'repetition'
  switch (args.origin) {
    case 'tm':          return 'tm'
    case 'ape':         return 'ape'
    case 'mt':          return 'mt'
    case 'file_import': return 'file'
  }
  return null
}
