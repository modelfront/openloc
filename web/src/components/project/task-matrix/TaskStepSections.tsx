// The Tasks tab on the page: one collapsible section per workflow step, each
// holding the jobs whose current task is at that step (lib/task-matrix
// stepSections), all closed at first — except a lone section (a one-step
// workflow, or no workflow at all), which starts open: there is nothing to
// choose between. Jobs with no workflow tasks get a last section of their own.
// A step's header is green once every task at it is completed, and yellow
// while one is in progress (stepTones). It says "Show 3 tasks" /
// "Hide 3 tasks" by its chevron, so a closed one reads as something to open; a
// step with no current tasks says "No tasks" and does not open.
// Expand shows every task.
//
// A section's body is a plain DataTable, one value per cell: Lang, File,
// Words, Assignee, then an unnamed status column (a deadline, a done date, an
// error, or a running pipeline's "Translating N / M") and a note icon. Fixed
// widths on the short columns, File and Assignee sharing the rest and
// truncating, so it never scrolls either way — it grows the page instead; a
// long section mounts only the rows near the screen.
// Lang, File, Words and status widen by dragging their header's edge, the same
// widths in every step and remembered per browser; Assignee takes what they
// leave, and a drag stops before it gets too thin. When the table is narrow,
// Words drops out (a container query) before File and Assignee get too thin
// to read. A row's background and left stripe carry its task's state, like a
// matrix cell; the last column's icon says only what the colour and the status
// cannot — a send-back, an AI step running, the comment the task was handed —
// with the text in its tooltip. A click on the row opens the
// job in the CAT editor in a new tab, like the Tasks page (not while its AI
// step runs, which its icon explains), and the tab refreshes when the user
// comes back. Selection is the Files tab's: a checkbox column (the whole cell
// toggles) and a header box for the step. A split task's parts follow its
// row, one row each with its segments, words, linguist and due date; a
// click on one opens the editor at the part's first segment.

import { useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { Bot, CornerDownRight, MessageSquareText, Undo2, type LucideIcon } from 'lucide-react'
import type { Table } from '@tanstack/react-table'
import { SelectAllCheckbox } from '@/components/list/SelectAllCheckbox'

import {
  cellTaskIds,
  stepLabel,
  stepSections,
  type MatrixCell,
  type MatrixColumn,
  type MatrixRow,
  type TaskMatrix as TaskMatrixModel,
} from '@/lib/task-matrix'
import { cn } from '@/lib/utils'
import { partRange, splitPartRows, type SplitPartRow } from '@/lib/split-part-rows'
import { editorPath, openEditorTab } from '@/lib/editor-link'
import { HANDOFF_NOTE_TITLE } from '@/lib/current-task'
import { isAIStepQueued, isAIStepRunning } from '@/lib/project-logic'
import { SlimCollapsibleSection } from '@/components/layout/SlimCollapsibleSection'
import { EditableTitle } from '@/components/list/EditableTitle'
import { chipSurfaceClass, chipSurfaceHoverClass, type ChipColor } from '@/components/ui/chip'
import { STEP_TYPE_CHIPS } from '@/components/ui/chip-presets'
import { useTaskStateDisplay, type TaskStateDisplay } from './task-state-display'
import { DataTable, type ColumnDef, type DataTableColumnMeta } from '@/components/ui/data-table'
import { LanguageCode } from '@/components/ui/language-code'
import { SectionInfo } from '@/components/ui/section-info'
import { useStepColumnSizing } from './column-sizing'
import { useProjectRefreshOnReturn } from './refresh-on-return'
import { NoteLines, PartStatus, StateSelectCell, TaskAssignee, TaskStatus } from './task-cell-parts'
import { PartLinguist, partWordsNumber } from './split-part-row'
import { TruncatedText } from '@/components/ui/truncated-text'
import { openBlockedReason, type OpenBlocked } from './OpenJobButton'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { StepTableContext } from './task-cell-view'
import { StepViewTasks } from './StepViewTasks'
import { viewGroups } from './step-view-groups'

/** A step with a filtered view shows its files, or the view's tasks. */
type StepMode = 'files' | 'view'
const MODE_OPTIONS = [
  { value: 'files' as const, label: 'Tasks' },
  { value: 'view' as const, label: 'Views' },
]

// A section longer than this mounts only the rows near the screen, each
// ROW_HEIGHT px tall (one line of text and a chip).
const VIRTUAL_FROM = 100
const ROW_HEIGHT = 41

interface Props {
  projectId: number
  /** Rows already cut down to their current task (currentTaskMatrix). */
  matrix: TaskMatrixModel
  selected: ReadonlySet<number>
  onSelectedChange: (next: Set<number>) => void
  /** The ticked tasks of filtered views, on a step's Views list. */
  viewSelected: ReadonlySet<number>
  onViewSelectedChange: (next: Set<number>) => void
  /** Each step header's colour, by step id (stepTones over the whole matrix). */
  tones: ReadonlyMap<number, ChipColor>
  openBlocked?: OpenBlocked
}

export function TaskStepSections({ projectId, matrix, selected, onSelectedChange, viewSelected, onViewSelectedChange, tones, openBlocked }: Props) {
  const display = useTaskStateDisplay()
  const navigate = useNavigate()
  const refreshOnReturn = useProjectRefreshOnReturn(projectId)
  const [columnSizing, setColumnSizing] = useStepColumnSizing()
  const toggle = (ids: number[], on: boolean) => {
    const next = new Set(selected)
    for (const id of ids) {
      if (on) next.add(id)
      else next.delete(id)
    }
    onSelectedChange(next)
  }
  const sections = stepSections(matrix)
  // The steps showing their filtered view's tasks; every step starts on its files.
  const [viewSteps, setViewSteps] = useState<ReadonlySet<number>>(new Set())
  // The view Show views came from: its group is pointed at once it shows.
  const [attentionView, setAttentionView] = useState<number | null>(null)
  // Switching a step between Tasks and Views clears every tick, so no bar
  // stays behind for rows that are no longer on screen.
  const setMode = (stepId: number, mode: StepMode) => {
    setViewSteps(prev => {
      const next = new Set(prev)
      if (mode === 'view') next.add(stepId)
      else next.delete(stepId)
      return next
    })
    onSelectedChange(new Set())
    onViewSelectedChange(new Set())
  }

  return (
    <div data-testid="task-step-sections">
      {sections.map(({ column, matrix: section }) => {
        const TypeChip = column ? STEP_TYPE_CHIPS[column.type] : null
        const sectionId = column?.stepId ?? 'none'
        const meta: StepTableMeta = {
          projectId,
          display,
          column,
          sectionId,
          selected,
          // A joined file is ticked with its view, from the view's group row.
          visibleIds: section.rows.filter(r => !currentCell(r, column)?.view).flatMap(r => cellTaskIds(currentCell(r, column))),
          onToggle: toggle,
        }
        const hasView = column != null && section.rows.some(r => currentCell(r, column)?.view)
        const showView = hasView && viewSteps.has(column.stepId)
        // On Files, a step with a view groups each view's joined files.
        const { items, groupBy } = hasView
          ? viewGroups(
            withParts(section.rows, column),
            i => currentCell(jobRow(i), column)?.view ?? null,
            i => !isPart(i),
            viewId => { setAttentionView(viewId); setMode(column.stepId, 'view') },
            rows => <ViewSelectBox rows={rows.filter(r => !isPart(r)) as MatrixRow[]} column={column} selected={selected} onToggle={toggle} />,
          )
          : { items: withParts(section.rows, column), groupBy: undefined }
        return (
          <SlimCollapsibleSection
            key={sectionId}
            title={column ? stepLabel(column.name) : 'No workflow step'}
            size="compact"
            variant="grouped"
            tone={column ? tones.get(column.stepId) : undefined}
            disabled={section.rows.length === 0}
            toggleLabel={countLabel(section.rows.length, column ? 'task' : 'job')}
            defaultOpen={sections.length === 1}
            info={TypeChip && <TypeChip iconOnly />}
            action={hasView ? (
              <ChoiceToggle
                size="sm"
                value={showView ? 'view' : 'files'}
                onChange={mode => setMode(column.stepId, mode)}
                options={MODE_OPTIONS}
                aria-label={`Show the ${stepLabel(column.name)} step's`}
                data-testid={`task-step-mode-${sectionId}`}
              />
            ) : undefined}
            data-testid={`task-step-section-${sectionId}`}
          >
            {showView ? (
              <StepViewTasks
                projectId={projectId}
                stepId={column.stepId}
                attentionView={attentionView}
                onAttention={() => setAttentionView(null)}
                selected={viewSelected}
                onSelectedChange={onViewSelectedChange}
              />
            ) : (
              <StepTableContext.Provider value>
                {/* The group draws the line under the last row. */}
                <div className="[&_tbody_tr:last-child]:border-b-0">
                  <DataTable
                    columns={STEP_TABLE_COLUMNS}
                    data={items}
                    groupBy={groupBy}
                    meta={meta as unknown as Record<string, unknown>}
                    onRowClick={item => {
                      const { job } = jobRow(item)
                      if (openBlockedReason(job, openBlocked)) return
                      refreshOnReturn()
                      openEditorTab(editorPath(projectId, job.id, isPart(item) ? item.part.from - 1 : undefined), navigate)
                    }}
                    rowTestId={item => isPart(item) ? `task-part-row-${item.key}` : `task-row-${item.key}`}
                    virtualRows={items.length > VIRTUAL_FROM ? { rowHeight: ROW_HEIGHT } : undefined}
                    columnSizing={columnSizing}
                    onColumnSizingChange={setColumnSizing}
                    rowClassName={item => {
                      const row = jobRow(item)
                      const cell = currentCell(row, column)
                      const color = cell && display[cell.state].color
                      return cn(
                        // A part row sits on the plain background, under its task's tint.
                        !isPart(item) && color && [chipSurfaceClass(color), chipSurfaceHoverClass(color)],
                        // Hard-blocked while the AI step runs, or by the page's rule.
                        openBlockedReason(row.job, openBlocked) && 'cursor-not-allowed',
                      )
                    }}
                  />
                </div>
              </StepTableContext.Provider>
            )}
          </SlimCollapsibleSection>
        )
      })}
    </div>
  )
}

interface StepTableMeta {
  projectId: number
  display: TaskStateDisplay
  /** Null in the section of jobs with no workflow tasks. */
  column: MatrixColumn | null
  sectionId: number | 'none'
  selected: ReadonlySet<number>
  /** Every task the section shows, for the header box. */
  visibleIds: number[]
  onToggle: (ids: number[], on: boolean) => void
}

/** The one box that selects every file of a filtered view on this step. */
function ViewSelectBox({ rows, column, selected, onToggle }: {
  rows: MatrixRow[]
  column: MatrixColumn
  selected: ReadonlySet<number>
  onToggle: (ids: number[], on: boolean) => void
}) {
  const ids = rows.flatMap(r => cellTaskIds(currentCell(r, column)))
  const all = ids.length > 0 && ids.every(id => selected.has(id))
  return (
    <SelectAllCheckbox
      checked={all}
      indeterminate={ids.some(id => selected.has(id))}
      onChange={on => onToggle(ids, on)}
      aria-label={`Select the ${countLabel(rows.length, 'file').toLowerCase()} of this view`}
    />
  )
}

/** A row of a step table: a job, or one part of its split task. */
type StepItem = MatrixRow | SplitPartRow

const isPart = (item: StepItem): item is SplitPartRow => 'part' in item
const jobRow = (item: StepItem): MatrixRow => isPart(item) ? item.parent : item

/** Each job followed by the parts of its split task at this step. */
const withParts = (rows: MatrixRow[], column: MatrixColumn | null): StepItem[] =>
  column ? rows.flatMap(r => [r, ...splitPartRows(r, [column.stepId])]) : rows

const metaOf = (table: Table<StepItem>) => table.options.meta as unknown as StepTableMeta

const currentCell = (row: MatrixRow, column: MatrixColumn | null): MatrixCell | undefined =>
  column ? row.cells[column.stepId] : undefined

/** "3 tasks", "1 task", "No tasks" — the step header's toggle text. */
const countLabel = (n: number, noun: string) =>
  n === 0 ? `No ${noun}s` : `${n.toLocaleString()} ${n === 1 ? noun : `${noun}s`}`

const resizable = (minSize: number, maxSize: number) => ({ enableResizing: true, minSize, maxSize })

const NONE = <span className="text-gray-400 dark:text-gray-500">—</span>

// Module scope, so cells keep their identity across renders; what changes
// arrives through `meta`. The short columns are fixed; File and Assignee take
// what is left, half each.
const STEP_TABLE_COLUMNS: ColumnDef<StepItem>[] = [
  {
    id: 'select',
    size: 36,
    // The whole cell toggles, not just the 14px box.
    meta: {
      // Holds the row's state stripe, drawn on its left edge.
      className: 'relative',
      onCellClick: (row, table) => {
        // A part is selected with its task, a joined file with its view.
        if (isPart(row)) return
        const { column, selected, onToggle } = metaOf(table)
        if (currentCell(row, column)?.view) return
        const ids = cellTaskIds(currentCell(row, column))
        onToggle(ids, !ids.every(id => selected.has(id)))
      },
      onHeaderClick: table => {
        const { selected, visibleIds, onToggle } = metaOf(table)
        onToggle(visibleIds, !(visibleIds.length > 0 && visibleIds.every(id => selected.has(id))))
      },
    } satisfies DataTableColumnMeta<StepItem>,
    header: ({ table }) => {
      const { sectionId, selected, visibleIds, onToggle } = metaOf(table)
      if (visibleIds.length === 0) return null
      const all = visibleIds.every(id => selected.has(id))
      const some = visibleIds.some(id => selected.has(id))
      // A flex box centres the box; inline, it sits on the text baseline.
      return (
        <span className="flex items-center">
          <SelectAllCheckbox
            checked={all}
            indeterminate={some}
            onChange={on => onToggle(visibleIds, on)}
            aria-label="Select every task at this step"
            data-testid={`task-select-all-${sectionId}`}
          />
        </span>
      )
    },
    cell: ({ row, table }) => {
      if (isPart(row.original)) return null
      const { column, selected, onToggle, display } = metaOf(table)
      const cell = currentCell(row.original, column)
      // A job with no workflow tasks has nothing to select, and no state.
      if (!cell) return null
      const ids = cellTaskIds(cell)
      const { label, color } = display[cell.state]
      const checked = ids.every(id => selected.has(id))
      return (
        <StateSelectCell
          color={color}
          label={label}
          labelProps={{ 'data-testid': `task-status-${row.original.key}`, 'data-state': cell.state }}
          // A joined file is selected with its view, from the group row.
          select={ids.length > 0 && !cell.view ? {
            checked,
            onToggle: () => onToggle(ids, !checked),
            label: `Select ${row.original.fileName} (${row.original.targetLanguage})`,
            testId: `task-select-${row.original.key}`,
          } : null}
        />
      )
    },
  },
  {
    id: 'language',
    header: 'Lang',
    size: 64,
    ...resizable(48, 160),
    cell: ({ row }) => isPart(row.original) ? null : (
      <span className="block truncate" data-testid={`task-row-language-${row.original.key}`}>
        <LanguageCode code={row.original.targetLanguage} className="text-gray-600 dark:text-gray-400" />
      </span>
    ),
  },
  {
    id: 'file',
    header: 'File',
    ...resizable(120, 800),
    cell: ({ row }) => isPart(row.original) ? (
      // Its segments only: the rows follow the parts' order, and File is too
      // narrow for "Part N ·" in front.
      <span className="flex min-w-0 items-center gap-1.5 text-sm text-gray-600 dark:text-gray-400">
        <CornerDownRight className="size-3.5 shrink-0 text-gray-400 dark:text-gray-500" aria-hidden="true" />
        <TruncatedText>{partRange(row.original.part)}</TruncatedText>
      </span>
    ) : (
      <div className="flex min-w-0">
        <EditableTitle name={row.original.fileName} canEdit={false} className="text-sm text-gray-900 dark:text-gray-100" />
      </div>
    ),
  },
  {
    id: 'words',
    header: () => <span className="block text-right">Words</span>,
    size: 104,
    ...resizable(56, 200),
    // Left out on a narrow step, where the file name needs the room.
    meta: { hideBelow: 680 } satisfies DataTableColumnMeta<StepItem>,
    cell: ({ row }) => (
      <span className="block truncate text-right text-sm tabular-nums">
        {isPart(row.original) ? partWordsNumber(row.original.part) : row.original.job.word_count.toLocaleString()}
      </span>
    ),
  },
  {
    id: 'assignee',
    header: 'Assignee',
    cell: ({ row, table }) => {
      if (isPart(row.original)) {
        return <div className="flex min-w-0 text-sm"><PartLinguist part={row.original.part} /></div>
      }
      const { column } = metaOf(table)
      const cell = currentCell(row.original, column)
      return (
        <div className="flex min-w-0 text-sm">
          {cell && column ? <TaskAssignee cell={cell} column={column} /> : NONE}
        </div>
      )
    },
  },
  {
    // No header: it holds a deadline, a done date, an error or a running
    // pipeline's progress (TaskStatus).
    id: 'status',
    // Room for a default chip's longest common text, a large job's progress:
    // "Translating 12,345 / 12,345".
    size: 200,
    ...resizable(100, 360),
    cell: ({ row, table }) => {
      if (isPart(row.original)) {
        return <div className="flex min-w-0 overflow-hidden text-xs"><PartStatus part={row.original.part} size="default" /></div>
      }
      const { column } = metaOf(table)
      const cell = currentCell(row.original, column)
      return (
        <div className="flex min-w-0 overflow-hidden text-xs">
          {cell && column ? <TaskStatus cell={cell} column={column} size="default" /> : NONE}
        </div>
      )
    },
  },
  {
    id: 'note',
    // One icon, so the column is only as wide as an icon: the row's most
    // important note — a send-back, an AI step running (why the row will not
    // open), the comment the task was handed — with every note's text in its
    // tooltip. An error is the status chip's. The send-back belongs to the job, not to the
    // current cell: the step that sent the job back is a later one.
    size: 40,
    cell: ({ row, table }) => {
      if (isPart(row.original)) return null
      const cell = currentCell(row.original, metaOf(table).column)
      const notes: { key: string; label: string; icon?: LucideIcon; text: ReactNode }[] = []
      const { sentBack } = row.original
      if (sentBack) {
        notes.push({
          key: 'sent-back', label: 'Sent back', icon: Undo2,
          text: <><p className="font-medium">Sent back from {stepLabel(sentBack.stepName)}</p>{sentBack.reason && <p>{sentBack.reason}</p>}</>,
        })
      }
      if (isAIStepRunning(row.original.job)) {
        const state = isAIStepQueued(row.original.job) ? 'queued' : 'running'
        notes.push({ key: 'ai', label: `AI step ${state}`, icon: Bot, text: <p>The AI step is {state}. The job opens when it finishes.</p> })
      }
      if (cell && cell.handoffNotes.length > 0) {
        notes.push({
          key: 'comment', label: 'Comment', icon: MessageSquareText,
          text: <NoteLines title={HANDOFF_NOTE_TITLE} lines={cell.handoffNotes} />,
        })
      }
      if (notes.length === 0) return null
      const [top] = notes
      return (
        <span className="flex items-center">
          <SectionInfo
            icon={top.icon}
            label={notes.map(n => n.label).join(', ')}
            data-testid={`task-note-${top.key}-${row.original.key}`}
          >
            <div className="flex flex-col gap-1.5">{notes.map(n => <div key={n.key}>{n.text}</div>)}</div>
          </SectionInfo>
        </span>
      )
    },
  },
]
