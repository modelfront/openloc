// The task matrix grid (the Tasks tab's Expand view): workflow steps across,
// jobs down, every task of every job.
//
// One <table> in one scroll container, a sticky header row and a sticky first
// column; rows are virtualized with spacer rows above and below, so a project
// with thousands of jobs renders only what is on screen. Rows share one fixed
// height, so the virtualizer never measures them.
//
// A split task's parts follow its job's row, one row each with the part's
// segments, and its linguist, due date and words under the task's step.
//
// Selection: click selects a cell's tasks, Ctrl/Cmd+click adds or removes a
// cell. A row header or number selects its row and a step header its column,
// with the same keys. Escape clears.

import { Fragment, useCallback, useEffect, useLayoutEffect, useMemo, useRef } from 'react'
import { useReactTable, getCoreRowModel, flexRender, type ColumnDef } from '@tanstack/react-table'
import { useVirtualizer } from '@tanstack/react-virtual'

import type { Job } from '@/api'
import { cn } from '@/lib/utils'
import { splitPartRows } from '@/lib/split-part-rows'
import {
  applySelection,
  cellSelection,
  cellTaskIds,
  columnTaskIds,
  rowHasNotes,
  languageLabelRows,
  languageRuns,
  rowTaskIds,
  selectedTasks,
  selectModeFor,
  stepLabel,
  type MatrixCell,
  type MatrixColumn,
  type MatrixRow,
  type TaskMatrix as TaskMatrixModel,
} from '@/lib/task-matrix'
import { EditableTitle } from '@/components/list/EditableTitle'
import { STEP_TYPE_CHIPS } from '@/components/ui/chip-presets'
import { LanguageCode } from '@/components/ui/language-code'
import { OpenJobButton, type OpenBlocked } from './OpenJobButton'
import { TaskMatrixCell } from './TaskMatrixCell'
import { MatrixPartRow, PART_ROW_HEIGHT } from './MatrixPartRow'
import { useColumnSizing } from './column-sizing'
import { ColumnResizeHandle } from '@/components/ui/column-resize-handle'
import { useProjectRefreshOnReturn } from './refresh-on-return'
import { stepFitWidth } from './step-fit-width'
import { useTaskStateView } from './task-state-display'
import { Hint } from '@/components/ui/tooltip'

// Per row: two lines (assignee; deadline + words), three when one of its cells
// has a note (lib/task-matrix cellHasNote). Heights are computed, never
// measured, so the virtualizer knows each row before it renders it.
const TWO_LINES = 52
const EXTRA_LINE = 20
// The language and file columns together are 310px, each step 190px. The
// language column holds only a code. File names truncate to a tooltip.
// Columns never stretch: an empty filler column takes the space they leave.
// These are the defaults: every column but # is resizable by dragging its
// header's right edge (column-sizing.ts remembers the widths), within
// [minWidth, MAX_COLUMN_WIDTH]. A step whose cells carry a vendor answer
// chip starts wider, up to MAX_FIT_WIDTH, so the chip's text fits
// (step-fit-width.ts).
const HEAD_WIDTH = 310
const STEP_WIDTH = 190
const LANGUAGE_COLUMN_WIDTH = 100
const MIN_WIDTH = { language: 48, name: 80, step: 120 }
const MAX_COLUMN_WIDTH = 800
const MAX_FIT_WIDTH = 360

/** The sticky columns before the steps. */
type HeadColumnId = 'language' | 'file'
interface HeadColumn { id: HeadColumnId; label: string; width: number; minWidth: number }

const clampWidth = (w: number, min: number) => Math.min(MAX_COLUMN_WIDTH, Math.max(min, w))

// The row-number gutter: as wide as the largest number needs. Pixels, not
// `ch`, because the sticky name column is offset by exactly this much.
const DIGIT_PX = 7
const numberColumnWidth = (rows: number) => Math.max(2, String(rows).length) * DIGIT_PX + 12

type SelectEvent = React.MouseEvent | React.KeyboardEvent

interface Props {
  projectId: number
  matrix: TaskMatrixModel
  selected: ReadonlySet<number>
  onSelectedChange: (next: Set<number>) => void
  openBlocked?: OpenBlocked
  /** Sizes the scroll container. */
  className?: string
}

export function TaskMatrix({ projectId, matrix, selected, onSelectedChange, openBlocked, className }: Props) {
  const scrollRef = useRef<HTMLDivElement>(null)

  // Open starts the editor in a new tab. Armed here, not in the row: a
  // virtualized row can unmount while the user is away.
  const refreshOnReturn = useProjectRefreshOnReturn(projectId)

  // Handlers read the latest matrix + selection through a ref, so their
  // identity stays stable and memoized cells skip re-rendering.
  const stateRef = useRef({ matrix, selected, onSelectedChange })
  useLayoutEffect(() => {
    stateRef.current = { matrix, selected, onSelectedChange }
  })

  const selectIds = useCallback((ids: number[], e: SelectEvent) => {
    const { selected, onSelectedChange } = stateRef.current
    onSelectedChange(applySelection(selected, ids, selectModeFor(e)))
  }, [])

  const onCellSelect = useCallback((cell: MatrixCell, e: SelectEvent) => {
    selectIds(cellTaskIds(cell), e)
  }, [selectIds])

  const numberWidth = numberColumnWidth(matrix.rows.length)
  const [columnSizing, setColumnSizing] = useColumnSizing()
  const headSpec = useMemo<HeadColumn[]>(() => [
    { id: 'language', label: 'Language', width: LANGUAGE_COLUMN_WIDTH, minWidth: MIN_WIDTH.language },
    { id: 'file', label: 'File', width: HEAD_WIDTH - LANGUAGE_COLUMN_WIDTH, minWidth: MIN_WIDTH.name },
  ], [])
  // The same clamp TanStack applies to getSize(), computed from the sizing
  // state so the widths are plain values the memos below can depend on.
  const headColumns = useMemo(() => {
    let left = numberWidth
    return headSpec.map(c => {
      const width = clampWidth(columnSizing[c.id] ?? c.width, c.minWidth)
      const col = { ...c, width, left }
      left += width
      return col
    })
  }, [headSpec, columnSizing, numberWidth])
  const { answerViewer } = useTaskStateView()
  const stepDefaults = useMemo(
    () => new Map(matrix.columns.map(c => [c.stepId, stepFitWidth(matrix, c.stepId, answerViewer, STEP_WIDTH, MAX_FIT_WIDTH)])),
    [matrix, answerViewer],
  )
  const stepWidths = useMemo(
    () => new Map(matrix.columns.map(c => [c.stepId, clampWidth(columnSizing[`step-${c.stepId}`] ?? stepDefaults.get(c.stepId) ?? STEP_WIDTH, MIN_WIDTH.step)])),
    [matrix.columns, columnSizing, stepDefaults],
  )
  const tableWidth = numberWidth
    + headColumns.reduce((n, c) => n + c.width, 0)
    + [...stepWidths.values()].reduce((n, w) => n + w, 0)
  const runs = useMemo(() => languageRuns(matrix.rows), [matrix.rows])

  const columns = useMemo<ColumnDef<MatrixRow>[]>(() => [
    { id: 'number', header: '#', size: numberWidth, enableResizing: false, meta: { sticky: 'number' } },
    ...headSpec.map((c): ColumnDef<MatrixRow> => ({
      id: c.id, header: c.label, size: c.width, minSize: c.minWidth, maxSize: MAX_COLUMN_WIDTH, meta: { sticky: 'row' },
    })),
    ...matrix.columns.map((col): ColumnDef<MatrixRow> => ({
      id: `step-${col.stepId}`,
      header: () => <StepHeader matrix={matrix} column={col} />,
      size: stepDefaults.get(col.stepId) ?? STEP_WIDTH, minSize: MIN_WIDTH.step, maxSize: MAX_COLUMN_WIDTH,
      meta: { column: col },
    })),
  ], [matrix, headSpec, numberWidth, stepDefaults])

  const table = useReactTable({
    data: matrix.rows,
    columns,
    getCoreRowModel: getCoreRowModel(),
    getRowId: r => r.key,
    state: { columnSizing },
    onColumnSizingChange: setColumnSizing,
    enableColumnResizing: true,
    columnResizeMode: 'onChange',
  })
  const rows = table.getRowModel().rows

  // A drag that ends over its header must not also click it (select the step).
  const suppressHeaderClick = useRef(false)
  const startResize = (handler: (e: unknown) => void) => (e: React.MouseEvent | React.TouchEvent) => {
    e.stopPropagation()
    if ('button' in e) e.preventDefault() // no text selection while dragging
    suppressHeaderClick.current = true
    window.addEventListener('mouseup', () => setTimeout(() => { suppressHeaderClick.current = false }), { once: true })
    handler(e)
  }

  const stepIds = useMemo(() => matrix.columns.map(c => c.stepId), [matrix.columns])
  const partRows = useMemo(() => matrix.rows.map(r => splitPartRows(r, stepIds)), [matrix.rows, stepIds])
  const jobHeights = useMemo(
    () => matrix.rows.map(r => TWO_LINES + (rowHasNotes(r) ? EXTRA_LINE : 0)),
    [matrix.rows],
  )
  // One virtual item is a job's row and its part rows together, so the
  // language runs and the row numbers keep counting jobs.
  const rowHeights = useMemo(
    () => jobHeights.map((h, i) => h + partRows[i].length * PART_ROW_HEIGHT),
    [jobHeights, partRows],
  )
  // Each item's first aria row index: the header is row 1.
  const ariaRows = useMemo(() => {
    let next = 2
    return partRows.map(parts => { const at = next; next += 1 + parts.length; return at })
  }, [partRows])
  const ariaRowCount = 1 + matrix.rows.length + partRows.reduce((n, p) => n + p.length, 0)
  const labelRows = useMemo(() => languageLabelRows(runs, rowHeights), [runs, rowHeights])
  const virtualizer = useVirtualizer({
    count: rows.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: i => rowHeights[i] ?? TWO_LINES,
    overscan: 8,
  })
  // The size cache survives an option change, so re-measure when it flips.
  useEffect(() => { virtualizer.measure() }, [virtualizer, rowHeights])
  const items = virtualizer.getVirtualItems()
  const padTop = items.length > 0 ? items[0].start : 0
  const padBottom = items.length > 0 ? virtualizer.getTotalSize() - items[items.length - 1].end : 0
  const colSpan = matrix.columns.length + headColumns.length + 2

  return (
    <div
      ref={scrollRef}
      className={cn('overflow-auto rounded-lg border border-gray-200 bg-card dark:border-gray-800', className)}
      // Shift+click would stretch the page's text highlight across the grid.
      onMouseDown={e => { if (e.shiftKey) e.preventDefault() }}
      onKeyDown={e => {
        // Only a selection the user can see counts; with none, Escape carries
        // on to whatever else it closes (the full-screen modal).
        if (e.key !== 'Escape' || selectedTasks(matrix, selected).length === 0) return
        e.stopPropagation()
        onSelectedChange(new Set())
      }}
      data-testid="task-matrix"
    >
      <table
        role="grid"
        aria-multiselectable="true"
        aria-rowcount={ariaRowCount}
        className="w-full table-fixed border-separate border-spacing-0"
        style={{ minWidth: tableWidth }}
      >
        <colgroup>
          <col style={{ width: numberWidth }} />
          {headColumns.map(c => <col key={c.id} style={{ width: c.width }} data-testid={`task-matrix-col-${c.id}`} />)}
          {matrix.columns.map(c => (
            <col key={c.stepId} style={{ width: stepWidths.get(c.stepId) }} data-testid={`task-matrix-col-step-${c.stepId}`} />
          ))}
          <col />
        </colgroup>
        <thead className="sticky top-0 z-20">
          {table.getHeaderGroups().map(group => (
            <tr key={group.id} className="bg-muted text-left text-xs font-medium text-gray-500 dark:text-gray-400">
              {group.headers.map(header => {
                const meta = header.column.columnDef.meta as { column?: MatrixColumn; sticky?: 'number' | 'row' } | undefined
                const col = meta?.column
                const head = headColumns.find(c => c.id === header.column.id)
                return (
                  <Hint key={header.id} label={col ? 'Select this step' : undefined}>
                    <th
                      scope="col"
                      style={head ? { left: head.left } : undefined}
                      className={cn(
                        'relative border-b border-r border-gray-200 bg-muted py-2 font-medium dark:border-gray-800',
                        col && 'cursor-pointer px-2.5 hover:bg-primary/10',
                        meta?.sticky === 'number' && 'sticky left-0 z-10 px-1.5 text-center',
                        meta?.sticky === 'row' && 'sticky z-10 px-2',
                        head?.id === 'language' && 'text-center',
                      )}
                      onClick={col ? e => {
                        if (suppressHeaderClick.current) { suppressHeaderClick.current = false; return }
                        selectIds(columnTaskIds(matrix, col.stepId), e)
                      } : undefined}
                      data-testid={col ? `task-matrix-step-${col.stepId}` : undefined}
                    >
                      {flexRender(header.column.columnDef.header, header.getContext())}
                      {header.column.getCanResize() && (
                        // Drag to resize; double-click restores the default.
                        <ColumnResizeHandle
                          active={header.column.getIsResizing()}
                          onMouseDown={startResize(header.getResizeHandler())}
                          onTouchStart={startResize(header.getResizeHandler())}
                          onClick={e => e.stopPropagation()}
                          onDoubleClick={e => { e.stopPropagation(); header.column.resetSize() }}
                          data-testid={`task-matrix-resize-${header.column.id}`}
                        />
                      )}
                    </th>
                  </Hint>
                )
              })}
              <th aria-hidden="true" className="bg-card" />
            </tr>
          ))}
        </thead>
        <tbody>
          {padTop > 0 && <tr style={{ height: padTop }}><td colSpan={colSpan} /></tr>}
          {items.map(item => {
            const row = rows[item.index].original
            const parts = partRows[item.index]
            return (
              <Fragment key={row.key}>
              <tr style={{ height: jobHeights[item.index] }} aria-rowindex={ariaRows[item.index]} data-testid={`task-row-${row.key}`}>
                {/* Position in the current order, so it follows the filters.
                    A click selects the row, like its header. */}
                <td
                  aria-hidden="true"
                  className="sticky left-0 z-10 cursor-pointer border-b border-r border-gray-200 bg-card px-1.5 text-center align-middle text-xs tabular-nums text-gray-400 hover:bg-muted dark:border-gray-800 dark:text-gray-500"
                  onClick={e => selectIds(rowTaskIds(row), e)}
                  data-testid="task-row-number"
                >
                  {(item.index + 1).toLocaleString()}
                </td>
                {headColumns.map(c => {
                  // The language reads as one cell over its run: the code sits
                  // at the run's middle (in the row holding it, lifted above its
                  // neighbours so it may cross their line), no line inside the
                  // run, and a click selects it all.
                  const run = c.id === 'language' ? runs[item.index] : undefined
                  const labelTop = run ? labelRows.get(item.index) : undefined
                  return (
                  <th
                    key={c.id}
                    scope="row"
                    style={{ left: c.left }}
                    className={cn(
                      'sticky z-10 cursor-pointer border-b border-r border-gray-200 bg-card px-2 py-1.5 text-left font-normal dark:border-gray-800',
                      run ? labelTop != null && 'z-[11]' : 'align-middle hover:bg-muted',
                      run && (!run.end || parts.length > 0) && 'border-b-transparent dark:border-b-transparent',
                    )}
                    onClick={e => selectIds(run ? run.taskIds : rowTaskIds(row), e)}
                    // The file cell keeps the row-header id: it names the row
                    // and holds its Open button.
                    data-testid={c.id === 'language' ? `task-row-language-${row.key}` : `task-row-header-${row.key}`}
                  >
                    {c.id === 'language' ? (
                      labelTop != null && (
                        <LanguageCode
                          code={row.targetLanguage}
                          style={{ top: labelTop }}
                          className="pointer-events-none absolute inset-x-0 -translate-y-1/2 text-center whitespace-nowrap text-gray-600 dark:text-gray-400"
                        />
                      )
                    ) : (
                      <JobFileCell projectId={projectId} job={row.job} onOpen={refreshOnReturn} openBlocked={openBlocked} />
                    )}
                  </th>
                  )
                })}
                {matrix.columns.map(col => {
                  const cell = row.cells[col.stepId]
                  return cell ? (
                    <TaskMatrixCell
                      key={col.stepId}
                      cell={cell}
                      column={col}
                      selection={cellSelection(cell, selected)}
                      onSelect={onCellSelect}
                    />
                  ) : (
                    <td key={col.stepId} className="border-b border-r border-gray-200 text-center text-xs text-gray-300 dark:border-gray-800 dark:text-gray-600">
                      —
                    </td>
                  )
                })}
                <td aria-hidden="true" />
              </tr>
              {parts.map((p, i) => (
                <MatrixPartRow
                  key={p.key}
                  item={p}
                  columns={matrix.columns}
                  headColumns={headColumns}
                  ariaRowIndex={ariaRows[item.index] + 1 + i}
                  // The language run goes on under its last part.
                  languageBorder={i === parts.length - 1 && runs[item.index].end}
                />
              ))}
              </Fragment>
            )
          })}
          {padBottom > 0 && <tr style={{ height: padBottom }}><td colSpan={colSpan} /></tr>}
        </tbody>
      </table>
    </div>
  )
}

function StepHeader({ matrix, column }: { matrix: TaskMatrixModel; column: MatrixColumn }) {
  const TypeChip = STEP_TYPE_CHIPS[column.type]
  let done = 0
  let total = 0
  for (const r of matrix.rows) {
    const c = r.cells[column.stepId]
    if (c) { done += c.done; total += c.total }
  }
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <span className="truncate text-sm text-gray-900 dark:text-gray-100">{stepLabel(column.name)}</span>
      <TypeChip iconOnly />
      <span className="ml-auto shrink-0 tabular-nums">{done}/{total}</span>
    </span>
  )
}

/** A row's file: its name, and Open. */
function JobFileCell({ projectId, job, onOpen, openBlocked }: { projectId: number; job: Job; onOpen: () => void; openBlocked?: OpenBlocked }) {
  return (
    <div className="flex min-w-0 items-center gap-1.5">
      <EditableTitle name={job.file_name} canEdit={false} className="text-sm text-gray-900 dark:text-gray-100" />
      <OpenJobButton projectId={projectId} job={job} onOpen={onOpen} openBlocked={openBlocked} className="ml-auto" />
    </div>
  )
}
