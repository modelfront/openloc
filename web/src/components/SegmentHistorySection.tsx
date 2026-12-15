import { memo, useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Undo2 } from 'lucide-react'
import { listSegmentHistory } from '../api'
import { queryKeys } from '../lib/query-keys'
import { timeAgo } from '../lib/time-ago'
import { fromImport, groupHistoryRows, importLabel, restorableRows, restoreText, type HistoryRowModel } from '../lib/segment-history-group'
import { EditorSidebarSection } from './EditorSidebarSection'
import { HISTORY_KIND_CHIP_COLORS, HISTORY_KIND_LABELS, historyKindColor, OUTCOME_LABELS, SegmentText } from './SegmentRow.shared'
import { Chip } from '@/components/ui/chip'
import { Button } from '@/components/ui/button'
import { SegmentStepStatuses } from './SegmentStepStatuses'
import { formatDateTime } from '@/lib/datetime-format'
import { Hint } from '@/components/ui/tooltip'

interface Props {
  /** null when no segment is active — the empty state says so. */
  translationId: number | null
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Puts a past version back into the open segment. Undefined when the
   *  segment can't be edited: then no row offers Restore. */
  onRestore?: (text: string) => void
  /** The segment's saved text and tagged form; the row that holds them offers
   *  no Restore. */
  currentText?: string | null
  currentRichText?: string | null
  /** The file's strings are plain text: Restore puts back no tags. */
  plainText?: boolean
  /** Undoes the join that made the segment. Offered on the newest row while
   *  it is that join; undefined when the segment can't be edited. */
  onUndoJoin?: () => void
}

const NO_ROWS = new Set<number>()

/**
 * Every recorded change to the active segment, newest first — the read surface
 * over `translation_history`.
 *
 * Open by default, like every other sidebar section. The query is still gated
 * on `open`, so collapsing it stops the per-segment fetch.
 *
 * Records text changes and status changes (approved / auto-approved /
 * unconfirmed). A draft autosave writes no text, but does record the
 * `unconfirmed` row when it takes an approval away. Locks, TM no-matches and
 * failed MT calls leave nothing at all, so this is not a complete activity
 * log — see the ADR. The one lock change shown is the one Update from file made:
 * on the row of its new text or status, or as the chip of a row for a lock
 * alone.
 *
 * A person's saves in one step are one row with their last text; machine
 * events keep a row each (lib/segment-history-group.ts). Each row marks what
 * changed since the row before it — added words highlighted, removed words
 * struck through — and the first text, or the first after a clear, is not
 * marked. That is display only, and every event stays in the table.
 *
 * Restore on a row puts its text back into the open segment, which saves it
 * as a draft like any edit (lib/segment-history-group.ts says which rows).
 */
function SegmentHistorySection({
  translationId, open, onOpenChange, onRestore, currentText = null, currentRichText = null, plainText = false, onUndoJoin,
}: Props) {
  const { data: events = [], isLoading, isError } = useQuery({
    queryKey: queryKeys.segmentHistory.byTranslation(translationId ?? 0),
    queryFn: () => listSegmentHistory(translationId!),
    enabled: open && translationId != null,
    staleTime: 30_000,
  })
  const rows = useMemo(() => groupHistoryRows(events), [events])
  const restorable = useMemo(
    () => onRestore ? restorableRows(rows, { text: currentText, richText: currentRichText }, plainText) : NO_ROWS,
    [rows, currentText, currentRichText, plainText, onRestore],
  )

  return (
    <EditorSidebarSection
      data-testid="segment-history-section"
      title="History"
      open={open}
      onToggle={() => onOpenChange(!open)}
      // Counts the rows the panel draws, not raw events: a run is one row, and
      // absorbed events are not drawn at all. A raw total would never add up
      // on screen.
      meta={open && rows.length > 0 && <span data-testid="segment-history-count">{rows.length}</span>}
      bodyClassName="space-y-1"
    >
      {!translationId && <p className="text-[10px] text-gray-400 px-1">Select a segment</p>}
      {translationId && isLoading && <p className="text-[10px] text-gray-400 px-1">Loading…</p>}
      {translationId && isError && (
        <p className="text-[10px] text-red-600 dark:text-red-400 px-1">Could not load history.</p>
      )}
      {translationId && !isLoading && !isError && events.length === 0 && (
        <p className="text-[10px] text-gray-400 px-1" data-testid="segment-history-empty">
          No recorded changes yet
        </p>
      )}
      {translationId && <SegmentStepStatuses translationId={translationId} />}
      {rows.map((row, i) => (
        <HistoryRow
          key={row.status.id}
          row={row}
          onRestore={onRestore && restorable.has(row.status.id) ? () => onRestore(restoreText(row.shown, plainText)) : undefined}
          // A join can be undone while it is the segment's last change.
          onUndoJoin={i === 0 && events[0]?.kind === 'joined' && events[0].undoable ? onUndoJoin : undefined}
        />
      ))}
    </EditorSidebarSection>
  )
}

function HistoryRow({ row, onRestore, onUndoJoin }: { row: HistoryRowModel; onRestore?: () => void; onUndoJoin?: () => void }) {
  const { shown, status } = row

  // Update from file writes under the importer's name, so the row says it came
  // from the import, and which lock it changed. When it changed only the
  // lock, the row keeps the status it found, and the chip names the lock.
  const imported = fromImport(shown)
  const importLock = !imported ? null
    : shown.details?.unlocked === true ? 'Unlocked'
    : shown.details?.locked === true ? 'Locked'
    : null
  const lockOnly = importLock != null && shown.details?.lock_only === true

  const label = lockOnly ? importLock
    : shown.kind === 'tm' && shown.tm_match_percent != null ? `${shown.tm_match_percent}%`
    : HISTORY_KIND_LABELS[shown.kind] ?? shown.kind

  // One source line per kind: which TM matched, which engine translated, who
  // edited. Falls back to the email when a user has no display name.
  const source = shown.kind === 'tm' ? shown.tm_name
    : shown.kind === 'mt' || shown.kind === 'ape' ? shown.mt_engine_name
    : shown.created_by_name || shown.created_by_email

  const outcome = typeof shown.details?.predict_outcome === 'string'
    ? shown.details.predict_outcome
    : null

  // The machine's approval is a chip, never words: `Auto-approved` stands
  // alone when nothing was rewritten, and sits beside `APE` when the rewrite
  // was approved. One visual means "approved by the pipeline" either way.
  const apeApproved = shown.kind === 'ape' && outcome === 'ape_approved'
  // On those two kinds the chip carries the outcome on its own — an `ape` row
  // is either approved or waiting for a human, so the absent chip says the
  // rest. Any other kind that records an outcome still spells it out.
  const outcomeText = outcome && shown.kind !== 'auto_approved' && shown.kind !== 'ape'
    ? OUTCOME_LABELS[outcome] ?? outcome
    : null

  // Whether the row ended approved is read from its newest event: a plain
  // `human` row is an edit someone confirmed, an `approved` one a confirm
  // without changes, and `propagation` approves the siblings it copies to.
  //
  // The step handoff writes `human` rows too, for text delivered without a
  // confirm, and those say nothing: since every confirm is labelled, a `human`
  // row with no label is the handoff. The panel never has to state a negative,
  // and the status column can't stand in for either — it describes the segment
  // now, not what happened at this event. A row that is itself an `approved`
  // event already says so in its chip.
  const fromHandoff = status.details?.source === 'step_handoff'
  const confirmed = shown.kind !== 'approved' && (
    status.kind === 'approved'
    || (!fromHandoff && (status.kind === 'human' || status.kind === 'propagation')))

  // A join moves the removed row's history here and labels each event with
  // that row's number; a split labels the row it cut. The join itself lists
  // the rows it put together.
  const fromSegment = typeof shown.details?.from_segment === 'string' ? shown.details.from_segment : null
  const joined = Array.isArray(shown.details?.joined_segments)
    ? `Segments ${(shown.details.joined_segments as unknown[]).join(' + ')}`
    : null

  const meta = [
    confirmed ? 'Approved' : null,
    outcomeText,
    joined,
    importLabel(shown),
    lockOnly ? null : importLock,
    shown.step_name,
  ].filter(Boolean)

  return (
    <div
      data-testid="segment-history-row"
      data-kind={shown.kind}
      className="rounded border border-gray-200 dark:border-gray-700 px-2 py-1.5"
    >
      <div className="flex items-center gap-1.5 mb-0.5">
        <Chip size="small" color={lockOnly ? 'grey' : historyKindColor(shown.kind, shown.tm_match_percent)} className="shrink-0">
          {label}
        </Chip>
        {apeApproved && (
          <Chip size="small" color={HISTORY_KIND_CHIP_COLORS.auto_approved} className="shrink-0">
            {HISTORY_KIND_LABELS.auto_approved}
          </Chip>
        )}
        {fromSegment && (
          <Chip size="small" className="shrink-0" data-testid="history-from-segment">
            From segment {fromSegment}
          </Chip>
        )}
        {source && <span className="text-[10px] text-gray-500 dark:text-gray-400 truncate">{source}</span>}
        <Hint label={formatDateTime(status.created_at)}>
          <span
            className="text-[10px] text-gray-400 ml-auto shrink-0"
          >
            {timeAgo(status.created_at)}
          </span>
        </Hint>
        {onUndoJoin && (
          <Button
            variant="outline"
            size="xs"
            startIcon={<Undo2 />}
            onClick={onUndoJoin}
            tooltip="Bring back the segments as they were before this join"
            data-testid="segment-history-undo-join"
            className="shrink-0"
          >
            Undo join
          </Button>
        )}
        {onRestore && (
          <Button
            variant="outline"
            size="xs"
            startIcon={<Undo2 />}
            onClick={onRestore}
            tooltip="Put this version back into the segment as a draft"
            data-testid="segment-history-restore"
            className="shrink-0"
          >
            Restore
          </Button>
        )}
      </div>
      {/* Status events carry no text, and the row stays compact — the chip,
          who and when is the whole event. `cleared` is the one text-less kind
          that still needs a line, because "the translation is gone" is not
          something the chip alone conveys. */}
      {shown.text && (
        <div className="text-[11px] text-gray-700 dark:text-gray-300 whitespace-pre-wrap break-words">
          <SegmentText text={shown.text} richText={shown.rich_text} changesFrom={row.previousText} />
        </div>
      )}
      {!shown.text && shown.kind === 'cleared' && (
        <p className="text-[11px] italic text-gray-400">Translation removed</p>
      )}
      {meta.length > 0 && (
        <p className="text-[10px] text-gray-400 mt-0.5">{meta.join(' · ')}</p>
      )}
    </div>
  )
}

// The sidebar re-renders on every keystroke in the active segment; nothing here
// depends on the edited text. currentText is the saved text, and onRestore is
// stable while the segment stays editable.
export default memo(SegmentHistorySection, (prev, next) =>
  prev.translationId === next.translationId && prev.open === next.open
  && prev.onRestore === next.onRestore && prev.currentText === next.currentText
  && prev.currentRichText === next.currentRichText && prev.plainText === next.plainText)
