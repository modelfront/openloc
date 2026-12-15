// What a task shows, shared by the matrix cell (Expand view) and the step
// tables on the Tasks tab, so the two always say the same thing.

import { Fragment, useContext } from 'react'

import { cn } from '@/lib/utils'
import { HANDOFF_NOTE_TITLE } from '@/lib/current-task'
import { deadlineChipProps } from '@/lib/deadline'
import type { CellPart, MatrixCell, MatrixColumn } from '@/lib/task-matrix'
import { count } from '@/lib/plural'
import { Chip, chipStripeClass, chipTextClass, type ChipColor, type ChipProps } from '@/components/ui/chip'
import { RowSelectCheckbox } from '@/components/list/RowSelectCheckbox'
import { OverflowChip, STEP_TYPE_PRESETS } from '@/components/ui/chip-presets'
import { CountMeta } from '@/components/ui/count-meta'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { VendorName } from '@/components/vendor-org/VendorName'
import { useTaskStateView } from './task-state-display'
import { DeadlineVerdictContext } from './VendorDeadlineVerdict'
import { ProposedDeadlineChip } from './ProposedDeadlineChip'
import { isAutomatedStep } from '@/lib/workflow-steps'
import { pipelineBadge } from '@/lib/project-logic'
import { formatDateTime, formatDayMonth } from '@/lib/datetime-format'
import { partDueLabel, partWordsLabel } from './split-part-row'
import { leadingAnswerChip, vendorAnswerDetail } from '@/lib/vendor-answer'
import { FilteredViewAssignee } from './task-cell-view'

/**
 * Where the task stands, as one chip, first match wins: a red Error (the
 * message on hover); the job's running pipeline when this is its current task,
 * the CAT editor's pulsing "Translating N / M", or the retry it waits for
 * (the last attempt's error on hover); the completed state's colour
 * with the date it was done; a vendor's handed-in task as such; a task that
 * waits for its vendor's answer, or that its vendor declined (a proposed
 * deadline opens its menu for a viewer who may answer it); else the
 * deadline's band colour. An automated step takes no deadline. `size`: small
 * in a matrix cell, default in a step table row. Every chip shrinks with a
 * narrow column, its text cut with "…".
 */
export function TaskStatus({ cell, column, size = 'small' }: { cell: MatrixCell; column: MatrixColumn; size?: ChipProps['size'] }) {
  const { display, doneLabel, answerViewer } = useTaskStateView()
  const verdictProject = useContext(DeadlineVerdictContext)
  if (cell.errors.length > 0) {
    return (
      <ErrorTip errors={cell.errors}>
        <CellChip size={size} color="red" data-testid="task-error-chip">Error</CellChip>
      </ErrorTip>
    )
  }
  // A row is one job, and its pipeline runs on the current task only.
  const current = cell.tasks.find(t => t.task.id === t.job.workflow_step?.id)
  const running = current && pipelineBadge(current.job)
  if (running) {
    const chip = (
      // An AI step's whole label is on hover. The counter's hover names the
      // phase it counts.
      <CellChip
        size={size}
        color={running.color}
        className={cn(running.pulse && 'animate-pulse')}
        tooltip={running.retryReason ? undefined : running.detail ?? running.label}
        data-testid="task-progress-chip"
      >
        {running.label}
      </CellChip>
    )
    if (!running.retryReason) return chip
    // An error is what you came to read: no hover delay.
    return <NoteTip title={running.label} lines={[running.retryReason]} delay={0}>{chip}</NoteTip>
  }
  if (cell.state === 'completed') {
    return (
      <CellChip
        size={size}
        color={display.completed.color}
        tooltip={cell.completedAt ? `${doneLabel} ${formatDateTime(cell.completedAt)}` : undefined}
        data-testid="task-done-chip"
      >
        {cell.completedAt ? `${doneLabel} ${formatDayMonth(cell.completedAt)}` : doneLabel}
      </CellChip>
    )
  }
  if (cell.state === 'handed_in') {
    return <CellChip size={size} color={display.handed_in.color} data-testid="task-handed-in-chip">{display.handed_in.label}</CellChip>
  }
  const lead = leadingAnswerChip(cell.tasks.map(t => t.task), answerViewer)
  if (lead) {
    const { chip } = lead
    if (lead.answer === 'proposed' && verdictProject !== null) {
      return <ProposedDeadlineChip projectId={verdictProject} lead={lead.task} tasks={cell.tasks.map(t => t.task)} label={chip.label} size={size} />
    }
    return (
      <NoteTip lines={[vendorAnswerDetail(lead.task, answerViewer)]} delay={0}>
        <CellChip size={size} color={chip.color} data-testid="task-vendor-answer-chip" data-answer={lead.answer}>
          {chip.label}
        </CellChip>
      </NoteTip>
    )
  }
  if (isAutomatedStep(column.type)) return null
  return <CellChip size={size} {...deadlineChipProps(cell.deadline)} />
}

/** Where a part of a split task stands, as its task's row says it: the
 *  done chip once completed, else its due date's chip. */
export function PartStatus({ part, size = 'small' }: { part: Pick<CellPart, 'completed' | 'deadline'>; size?: ChipProps['size'] }) {
  const { display, doneLabel } = useTaskStateView()
  if (part.completed) {
    return <CellChip size={size} color={display.completed.color} data-testid="task-part-done-chip">{doneLabel}</CellChip>
  }
  return <CellChip size={size} {...deadlineChipProps(part.deadline)} />
}

/** A status chip that shrinks with its column: its text ends in "…" rather
 *  than pushing the word count beside it out of the cell. */
function CellChip({ className, children, ...props }: ChipProps) {
  return (
    <Chip {...props} className={cn('min-w-0 max-w-full', className)}>
      <span className="truncate">{children}</span>
    </Chip>
  )
}

/** Notes people wrote, under an optional title, line breaks kept. */
export function NoteLines({ title, lines }: { title?: string; lines: string[] }) {
  return (
    <>
      {title && <p className="font-medium">{title}</p>}
      {lines.map(line => <p key={line} className="whitespace-pre-line">{line}</p>)}
    </>
  )
}

/** A trigger whose tooltip gives NoteLines. */
function NoteTip({ title, lines, delay, children }: {
  title?: string
  lines: string[]
  delay?: number
  children: React.ReactElement
}) {
  return (
    <Tooltip>
      <TooltipTrigger delay={delay} render={children} />
      <TooltipContent className="max-w-sm">
        {/* The tooltip lays its children out in a row: one block child keeps
            the title and the lines stacked. */}
        <div className="min-w-0">
          <NoteLines title={title} lines={lines} />
        </div>
      </TooltipContent>
    </Tooltip>
  )
}

export function ErrorTip({ errors, children }: { errors: string[]; children: React.ReactElement }) {
  // An error is what you came to read: no hover delay.
  return <NoteTip lines={errors} delay={0}>{children}</NoteTip>
}

/** A note line in the task's colour: a plain element, so a tooltip can attach to it. */
const noteLine = (color: ChipColor, text: string) => (
  <span className={cn('truncate font-medium', chipTextClass(color))}>{text}</span>
)

/** "Sent back" in the task's colour; hover shows the reviewer's reason. */
export function SentBackNote({ cell }: { cell: MatrixCell }) {
  const color = useTaskStateView().display[cell.state].color
  if (cell.sentBack === 0) return null
  const line = noteLine(color, 'Sent back')
  if (cell.rejectionReasons.length === 0) return line
  return <NoteTip lines={cell.rejectionReasons}>{line}</NoteTip>
}

/** "Comment" in the task's colour; hover shows the comment the step before left. */
export function CommentNote({ cell }: { cell: MatrixCell }) {
  const color = useTaskStateView().display[cell.state].color
  if (cell.handoffNotes.length === 0) return null
  return <NoteTip title={HANDOFF_NOTE_TITLE} lines={cell.handoffNotes}>{noteLine(color, 'Comment')}</NoteTip>
}

/** Who has the task: "Automated" on an automated step, else the assignee or "Unassigned". */
export function TaskAssignee({ cell, column }: { cell: MatrixCell; column: MatrixColumn }) {
  if (isAutomatedStep(column.type)) {
    const Icon = STEP_TYPE_PRESETS[column.type].Icon
    return (
      <span className="inline-flex items-center gap-1 text-gray-500 dark:text-gray-400">
        <Icon className="size-3" aria-hidden="true" /> Automated
      </span>
    )
  }
  if (cell.view) return <FilteredViewAssignee view={cell.view} />
  if (cell.parts) {
    return <SplitAssignee parts={cell.parts} />
  }
  const people = cell.assignees
  if (people.length === 0) {
    return <span className="text-gray-400 italic dark:text-gray-500">Unassigned</span>
  }
  // With unassigned tasks, those lead ("3 unassigned") and "+N" counts the
  // people; otherwise the first person leads and "+N" counts the rest.
  const lead = cell.unassigned > 0
    ? `${cell.unassigned} unassigned`
    : people[0].vendor ? <VendorName name={people[0].name} size="small" /> : people[0].name
  const more = cell.unassigned > 0 ? people.length : people.length - 1
  const line = (
    <span className="flex min-w-0 items-center gap-1" data-testid="task-cell-assignee">
      <span
        className={cell.unassigned > 0
          ? 'truncate text-gray-400 italic dark:text-gray-500'
          : 'truncate font-medium text-gray-900 dark:text-gray-100'}
      >
        {lead}
      </span>
      {more > 0 && <OverflowChip count={more} size="small" />}
    </span>
  )
  if (more === 0) return line
  // "+N" hides people, so hovering lists everyone with their share of tasks.
  return (
    <Tooltip>
      <TooltipTrigger render={line} />
      <TooltipContent className="max-w-sm">
        <span className="grid grid-cols-[1fr_auto] gap-x-3 gap-y-0.5" data-testid="task-cell-assignees">
          {people.map(p => (
            <Fragment key={p.name}>
              <span>{p.name}</span>
              <CountMeta items={[{ count: p.count, noun: 'task' }]} className="text-right opacity-70" />
            </Fragment>
          ))}
          {cell.unassigned > 0 && (
            <>
              <span className="italic">Unassigned</span>
              <CountMeta items={[{ count: cell.unassigned, noun: 'task' }]} className="text-right opacity-70" />
            </>
          )}
        </span>
      </TooltipContent>
    </Tooltip>
  )
}

/** A split task: a chip counting the parts and the done ones, and no single
 *  linguist. Its hover lists each part's segments, words, linguist and due
 *  date. */
function SplitAssignee({ parts }: { parts: CellPart[] }) {
  const done = parts.filter(p => p.completed).length
  return (
    <span className="flex min-w-0 items-center" data-testid="task-cell-assignee">
      <Chip
        size="small"
        className="shrink-0"
        tooltip={<SplitPartList parts={parts} />}
        data-testid="task-cell-parts"
      >
        {count(parts.length, 'part')} · {done} done
      </Chip>
    </span>
  )
}

/** The hover of a split task's chip: each part's segments, words, linguist,
 *  and Completed or its due date. Mounted only while the hover is open. */
function SplitPartList({ parts }: { parts: CellPart[] }) {
  return (
    <span className="grid grid-cols-[auto_auto_1fr_auto] gap-x-3 gap-y-0.5" data-testid="task-cell-part-list">
      {parts.map(p => (
        <Fragment key={p.from}>
          <span className="tabular-nums opacity-70">{p.to == null ? `From ${p.from}` : p.from === p.to ? p.from : `${p.from}–${p.to}`}</span>
          <span className="text-right tabular-nums opacity-70">{partWordsLabel(p)}</span>
          <span className={p.name ? undefined : 'italic'}>{p.name ?? 'Unassigned'}</span>
          <span className="text-right opacity-70">{partDueLabel(p)}</span>
        </Fragment>
      ))}
    </span>
  )
}

/** A step table row's first cell: its state's stripe on the row's left edge
 *  (the column's cell is `relative`), the state as text for screen readers,
 *  then the row's box when it has one. */
export function StateSelectCell({ color, label, labelProps, select }: {
  color: ChipColor
  label: string
  /** Test hooks on the state text. */
  labelProps?: { 'data-testid'?: string; 'data-state'?: string }
  select?: { checked: boolean; onToggle: () => void; label: string; testId: string } | null
}) {
  return (
    // A flex box centres the box; inline, it sits on the text baseline.
    <span className="flex items-center">
      <span
        aria-hidden="true"
        className={cn('pointer-events-none absolute inset-y-0 left-0 w-0.5 before:absolute before:inset-0', chipStripeClass(color))}
      />
      {/* The colour carries the state; screen readers get it as text. */}
      <span className="sr-only" {...labelProps}>{label}</span>
      {select && <RowSelectCheckbox checked={select.checked} onChange={select.onToggle} aria-label={select.label} data-testid={select.testId} />}
    </span>
  )
}
