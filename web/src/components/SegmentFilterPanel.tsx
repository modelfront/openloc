import type { ReactNode } from 'react'
import { MessageSquare, NotepadText } from 'lucide-react'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { MultiCombobox } from '@/components/ui/combobox'
import { DateTimePicker } from '@/components/ui/date-picker'
import { Input } from '@/components/ui/input'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useEditorEdits } from '../hooks/useEditorRows'
import type { EditorId } from '../lib/editor-scope'
import type { LockFilter, QAFilter, RepetitionFilter, SegmentFilters } from '../lib/segment-filters'

const STATUS_OPTIONS = [
  { value: 'untranslated', label: 'Untranslated' },
  { value: 'pre_translated', label: 'Pretranslated' },
  { value: 'needs_review', label: 'Draft' },
  { value: 'approved', label: 'Approved' },
  { value: 'auto_approved', label: 'Auto-approved' },
]

// Origin is the sticky automation-lineage value (tm | mt | ape |
// file_import). Human edits and propagation never set it (it stays the last
// automation source).
const ORIGIN_OPTIONS = [
  { value: 'tm', label: 'TM' },
  { value: 'mt', label: 'MT' },
  { value: 'ape', label: 'APE' },
  { value: 'file_import', label: 'File import' },
]

const QA_OPTIONS: { value: QAFilter; label: string }[] = [
  { value: 'has_errors', label: 'Errors' },
  { value: 'has_warnings', label: 'Warnings' },
  { value: 'has_info', label: 'Info' },
  { value: 'no_issues', label: 'No issues' },
  { value: 'ignored', label: 'Ignored' },
]

const MATCH_MAX = 101

/** Adds the value to the list, or removes it when it is already there. */
function toggleIn<T>(list: T[], value: T): T[] {
  return list.includes(value) ? list.filter(v => v !== value) : [...list, value]
}

/** A typed percentage: empty is no bound, anything else is clamped to 0–101. */
function parseBound(raw: string): number | null {
  if (raw.trim() === '') return null
  const n = Math.round(Number(raw))
  return Number.isFinite(n) ? Math.min(MATCH_MAX, Math.max(0, n)) : null
}

// Each group passes the classes of its on state: status blue, origin purple,
// QA red; Commented takes the blue of the row's comment indicator,
// Has note the grey of the row's note chip. Both are icon-only, named
// by their label and explained by their tooltip, so the filter row fits on one line.
const PILL_OFF = 'bg-white dark:bg-gray-800 border-gray-200 dark:border-gray-700 text-gray-500 dark:text-gray-400 hover:bg-gray-50 dark:hover:bg-gray-700'

function Pill({ on, onClass, onClick, disabled, title, label, children, testId }: {
  on: boolean
  /** The classes of the on state. */
  onClass: string
  onClick: () => void
  disabled?: boolean
  title?: string
  /** The name of an icon-only pill. */
  label?: string
  children: ReactNode
  testId?: string
}) {
  const button = (
    // eslint-disable-next-line no-restricted-syntax -- filter pill toggle, not an action button
    <button
      type="button"
      onClick={onClick}
      aria-pressed={on}
      disabled={disabled}
      aria-label={label}
      data-testid={testId}
      className={`flex items-center gap-1 px-1.5 py-0.5 text-[10px] rounded border transition-colors disabled:opacity-50 disabled:cursor-not-allowed ${
        disabled ? '' : 'cursor-pointer'
      } ${on ? onClass : PILL_OFF}`}
    >
      {children}
    </button>
  )
  if (!title) return button
  // The span takes the pointer while the button is disabled, so the reason still shows.
  return (
    <Tooltip>
      <TooltipTrigger render={<span className="inline-flex" />}>{button}</TooltipTrigger>
      <TooltipContent className="max-w-xs">{title}</TooltipContent>
    </Tooltip>
  )
}

/** One labelled group of the panel. */
function Group({ label, children }: { label: string; children: ReactNode }) {
  return (
    <>
      <span className="text-[11px] text-muted-foreground">{label}</span>
      <div className="flex items-center gap-1 flex-wrap">{children}</div>
    </>
  )
}

interface PillGroupProps {
  filters: SegmentFilters
  onChange: (patch: Partial<SegmentFilters>) => void
  statusCounts?: Record<string, number>
  commentCountsUnavailable?: boolean
  qaReportUnavailable?: boolean
}

export function StatusPills({ filters, onChange, statusCounts }: PillGroupProps) {
  return STATUS_OPTIONS.map(opt => (
    <Pill key={opt.value} onClass="bg-blue-100 dark:bg-blue-900 border-blue-300 dark:border-blue-600 text-blue-700 dark:text-blue-300" on={filters.statuses.includes(opt.value)}
      onClick={() => onChange({ statuses: toggleIn(filters.statuses, opt.value) })}>
      {opt.label}{statusCounts && ` (${(statusCounts[opt.value] ?? 0).toLocaleString()})`}
    </Pill>
  ))
}

export function OriginPills({ filters, onChange }: PillGroupProps) {
  return ORIGIN_OPTIONS.map(opt => (
    <Pill key={opt.value} onClass="bg-purple-100 dark:bg-purple-900 border-purple-300 dark:border-purple-600 text-purple-700 dark:text-purple-300" on={filters.origins.includes(opt.value)}
      onClick={() => onChange({ origins: toggleIn(filters.origins, opt.value) })}>
      {opt.label}
    </Pill>
  ))
}

export function QAPills({ filters, onChange, qaReportUnavailable }: PillGroupProps) {
  return QA_OPTIONS.map(opt => (
    <Pill key={opt.value} onClass="bg-red-100 dark:bg-red-900 border-red-300 dark:border-red-600 text-red-700 dark:text-red-300" on={filters.qaFilters.includes(opt.value)}
      onClick={() => onChange({ qaFilters: toggleIn(filters.qaFilters, opt.value) })}
      disabled={qaReportUnavailable}
      title={qaReportUnavailable ? "QA findings couldn't be loaded — reload to try again" : undefined}>
      {opt.label}
    </Pill>
  ))
}

export function CommentPill({ filters, onChange, commentCountsUnavailable }: PillGroupProps) {
  return (
    <Pill onClass="bg-blue-100 dark:bg-blue-900 border-blue-300 dark:border-blue-600 text-blue-700 dark:text-blue-300" on={filters.hasComments}
      onClick={() => onChange({ hasComments: !filters.hasComments })}
      disabled={commentCountsUnavailable}
      title={commentCountsUnavailable ? "Comment counts couldn't be loaded — reload to try again" : 'Show only segments with comments'}
      label="Commented" testId="segment-filter-comments">
      <MessageSquare className="size-3" />
    </Pill>
  )
}

export function NotePill({ filters, onChange }: PillGroupProps) {
  return (
    <Pill onClass="bg-gray-200 dark:bg-gray-700 border-gray-400 dark:border-gray-500 text-gray-800 dark:text-gray-100" on={filters.hasNotes}
      onClick={() => onChange({ hasNotes: !filters.hasNotes })}
      title="Show only segments with a note from the file"
      label="Has note" testId="segment-filter-notes">
      <NotepadText className="size-3" />
    </Pill>
  )
}

interface Props {
  editorId: EditorId
  filters: SegmentFilters
  onChange: (patch: Partial<SegmentFilters>) => void
}

/**
 * The filters behind the editor's More filters button, one labelled group per
 * row. Mounted only while the popover is open, so the job's edits load only
 * then.
 */
export function SegmentFilterPanel({ editorId, filters, onChange }: Props) {
  const edits = useEditorEdits(editorId, true)
  const editsTitle = edits.isLoadingError ? "Edits couldn't be loaded — reload to try again" : undefined
  const matchInvalid = filters.tmMatchMin !== null && filters.tmMatchMax !== null && filters.tmMatchMin > filters.tmMatchMax

  return (
    <div className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-2 items-center" data-testid="segment-filter-panel">
      <Group label="Repetitions">
        <ChoiceToggle<RepetitionFilter>
          size="sm"
          aria-label="Repetitions"
          value={filters.repetitions}
          onChange={repetitions => onChange({ repetitions })}
          options={[
            { value: 'all', label: 'All' },
            { value: 'first', label: 'First occurrences' },
            { value: 'repeats_only', label: 'Repetitions only' },
            { value: 'unique', label: 'Unique only' },
            { value: 'repeated', label: 'Repeated' },
            { value: 'hide_repeats', label: 'All except repeats' },
          ]}
          data-testid="segment-filter-repetitions"
        />
      </Group>

      <Group label="Locked">
        <ChoiceToggle<LockFilter>
          size="sm"
          aria-label="Locked"
          value={filters.locked}
          onChange={locked => onChange({ locked })}
          options={[
            { value: 'all', label: 'All' },
            { value: 'locked', label: 'Locked' },
            { value: 'unlocked', label: 'Unlocked' },
          ]}
          data-testid="segment-filter-locked"
        />
      </Group>

      <Group label="TM match %">
        <Input
          type="number"
          min={0}
          max={MATCH_MAX}
          value={filters.tmMatchMin ?? ''}
          onChange={e => onChange({ tmMatchMin: parseBound(e.target.value) })}
          placeholder="0"
          aria-label="TM match from"
          aria-invalid={matchInvalid}
          className="w-14 h-6"
          inputClassName="text-xs"
          data-testid="segment-filter-match-min"
        />
        <span className="text-[10px] text-muted-foreground">to</span>
        <Input
          type="number"
          min={0}
          max={MATCH_MAX}
          value={filters.tmMatchMax ?? ''}
          onChange={e => onChange({ tmMatchMax: parseBound(e.target.value) })}
          placeholder={String(MATCH_MAX)}
          aria-label="TM match to"
          aria-invalid={matchInvalid}
          className="w-14 h-6"
          inputClassName="text-xs"
          data-testid="segment-filter-match-max"
        />
      </Group>

      <Group label="Edited by">
        <MultiCombobox
          options={(edits.data?.editors ?? []).map(e => ({ value: String(e.id), label: e.name }))}
          value={filters.editedBy.map(String)}
          onChange={ids => onChange({ editedBy: ids.map(Number) })}
          placeholder={edits.isPending ? 'Loading…' : 'Anyone'}
          emptyText="Nobody has edited a segment yet"
          disabled={!edits.data}
          aria-label="Edited by"
          className="w-full h-6 min-h-6 text-xs"
          data-testid="segment-filter-edited-by"
        />
      </Group>

      <Group label="Edited">
        <DateTimePicker
          value={filters.editedFrom === null ? null : new Date(filters.editedFrom)}
          onChange={d => onChange({ editedFrom: d?.getTime() ?? null })}
          defaultTime="00:00"
          placeholder="From"
          disabled={!edits.data}
          title={editsTitle}
          aria-label="Edited from"
          className="w-36 h-6 text-xs"
          data-testid="segment-filter-edited-from"
        />
        <span className="text-[10px] text-muted-foreground">to</span>
        <DateTimePicker
          value={filters.editedTo === null ? null : new Date(filters.editedTo)}
          // The picker counts in minutes: the bound takes in the whole minute.
          onChange={d => onChange({ editedTo: d ? d.getTime() + 59_999 : null })}
          defaultTime="23:59"
          placeholder="To"
          disabled={!edits.data}
          title={editsTitle}
          aria-label="Edited to"
          className="w-36 h-6 text-xs"
          data-testid="segment-filter-edited-to"
        />
      </Group>
    </div>
  )
}
