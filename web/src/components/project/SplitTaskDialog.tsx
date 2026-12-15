// Split one task (a job's workflow step) into parts, one linguist each, so
// several people work on one big file at once. The manager picks a number of
// parts and splits evenly by words, then moves a border, a linguist or a due
// date per part. Parts always cover the whole file: a part ends where the
// next one starts. A completed part keeps its segments and its linguist.
import { useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Scissors } from 'lucide-react'

import {
  getPartsLayout,
  listTaskParts,
  reopenTaskPart,
  setTaskParts,
  type TaskPart,
} from '../../api'
import { queryKeys } from '@/lib/query-keys'
import { count } from '@/lib/plural'
import { MAX_TASK_PARTS, equalStarts, partRanges, startsProblem, type PartRange } from '@/lib/task-parts'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { useOnChange } from '@/hooks/useOnChange'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Button, NOTHING_CHANGED_REASON } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import type { ComboboxOption } from '@/components/ui/combobox'
import { DeadlinePicker } from '@/components/ui/deadline-picker'
import { DataTable, type ColumnDef } from '@/components/ui/data-table'
import { Alert } from '@/components/ui/alert'
import { Chip } from '@/components/ui/chip'
import { FormField } from '@/components/ui/form-field'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LinguistPicker, useTaskPeople } from './task-holder-fields'
import { MergePartsConfirm, useMergeParts } from './MergeParts'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  projectId: number
  jobId: number
  taskId: number
  /** What is split: the file, its language and the step. */
  subject: React.ReactNode
}

/** One row of the dialog: an existing part keeps its id. */
interface DraftPart {
  id?: number
  /** The segment position the part starts at; shown as position + 1, the
   *  number the editor gives the segment. */
  start: number
  assignedTo: number | null
  deadline: string | null
  completed: boolean
}

interface RowMeta {
  /** Each row's segments and words, computed once per render. */
  ranges: PartRange[]
  people: ComboboxOption[]
  update: (index: number, change: Partial<DraftPart>) => void
  reopen: (index: number) => void
  reopening: boolean
}

const columns: ColumnDef<DraftPart>[] = [
  {
    id: 'part',
    header: 'Part',
    size: 60,
    cell: ({ row }) => row.index + 1,
  },
  {
    id: 'from',
    header: 'From segment',
    size: 130,
    cell: ({ row, table }) => {
      const m = table.options.meta as unknown as RowMeta
      // The first part always starts at the beginning of the file.
      if (row.index === 0 || row.original.completed) return row.original.start + 1
      return (
        <Input
          type="number"
          min={2}
          value={String(row.original.start + 1)}
          onChange={e => m.update(row.index, { start: Number(e.target.value) - 1 })}
          aria-label={`Part ${row.index + 1} starts at segment`}
          data-testid={`split-part-from-${row.index}`}
        />
      )
    },
  },
  {
    id: 'range',
    header: 'Segments',
    // Fits "1,421–2,840 · 26,190 words" on one line; Linguist takes the rest.
    size: 210,
    cell: ({ row, table }) => {
      const m = table.options.meta as unknown as RowMeta
      const r = m.ranges[row.index]
      const start = row.original.start
      if (!r || r.to == null || !Number.isInteger(start) || start < 0) return '—'
      return (
        <span className="whitespace-nowrap tabular-nums" data-testid={`split-part-range-${row.index}`}>
          {r.from === r.to ? r.from : `${r.from}–${r.to}`} · {count(r.words, 'word')}
        </span>
      )
    },
  },
  {
    id: 'assignee',
    header: 'Linguist',
    cell: ({ row, table }) => {
      const m = table.options.meta as unknown as RowMeta
      return (
        <LinguistPicker
          people={m.people}
          value={row.original.assignedTo}
          onChange={assignedTo => m.update(row.index, { assignedTo })}
          disabled={row.original.completed}
          label={`Linguist of part ${row.index + 1}`}
          testId={`split-part-assignee-${row.index}`}
        />
      )
    },
  },
  {
    id: 'deadline',
    header: 'Due',
    size: 150,
    cell: ({ row, table }) => {
      const m = table.options.meta as unknown as RowMeta
      if (row.original.completed) {
        // A completed part keeps its segments and linguist until reopened.
        return (
          <span className="flex items-center gap-2">
            <Chip color="green" size="small">Done</Chip>
            {row.original.id != null && (
              <Button
                variant="outline"
                size="xs"
                onClick={() => m.reopen(row.index)}
                loading={m.reopening}
                data-testid={`split-part-reopen-${row.index}`}
              >
                Reopen
              </Button>
            )}
          </span>
        )
      }
      return (
        <DeadlinePicker
          value={row.original.deadline}
          onChange={d => m.update(row.index, { deadline: d })}
          aria-label={`Due date of part ${row.index + 1}`}
        />
      )
    },
  },
]

function draftFromParts(parts: TaskPart[]): DraftPart[] {
  return parts.map(p => ({
    id: p.id,
    start: p.start_position,
    assignedTo: p.assigned_to,
    deadline: p.deadline,
    completed: p.status === 'completed',
  }))
}

export function SplitTaskDialog({ open, onOpenChange, projectId, jobId, taskId, subject }: Props) {
  const queryClient = useQueryClient()
  const [partCount, setPartCount] = useState(2)
  const [rows, setRows] = useState<DraftPart[] | null>(null)
  // The draft as it was before Parts changed: each new number cuts this one,
  // so typing "25" over 3 parts never passes through a 2-part cut.
  const [cutFrom, setCutFrom] = useState<DraftPart[] | null>(null)
  // The parts as they were when Merge went through: the dialog shows them
  // while it closes, not the empty task the refetch brings.
  const [merged, setMerged] = useState<DraftPart[] | null>(null)
  const [confirmMerge, setConfirmMerge] = useState(false)

  const partsQ = useQuery({
    queryKey: queryKeys.job.parts(jobId, taskId),
    queryFn: () => listTaskParts(jobId, taskId),
    enabled: open,
  })
  const existing = partsQ.data ?? []
  // Each time it opens, a split task shows its own parts and Parts says how
  // many it has (2 for a task not split yet).
  useOnChange([open, existing.length], () => {
    if (open) setPartCount(existing.length > 0 ? existing.length : 2)
  }, { onMount: true })
  // The words per position load once per task; the parts are cut here.
  const layoutQ = useQuery({
    queryKey: [...queryKeys.job.parts(jobId, taskId), 'layout'],
    queryFn: () => getPartsLayout(jobId, taskId),
    enabled: open,
  })
  const people = useTaskPeople([taskId], open)
  const positions = useMemo(() => layoutQ.data?.positions ?? [], [layoutQ.data])
  // A part holds at least one segment, so a small file has fewer parts.
  const maxCount = positions.length > 0 ? Math.min(MAX_TASK_PARTS, positions.length) : MAX_TASK_PARTS
  const validCount = Number.isInteger(partCount) && partCount >= 2 && partCount <= maxCount
  const countError = validCount ? undefined
    : maxCount < MAX_TASK_PARTS ? `Pick 2 to ${maxCount} parts: the file has ${count(positions.length, 'segment')}.`
    : `Pick 2 to ${MAX_TASK_PARTS} parts.`

  // The draft starts from the stored parts, or from an even split.
  useOnChange([open], () => {
    if (open) { setRows(null); setCutFrom(null); setMerged(null) }
  })
  const shown: DraftPart[] = merged ?? rows
    ?? (existing.length > 0 && positions.length > 0
      ? draftFromParts(existing)
      // Until a row is edited, the draft follows the number of parts.
      : equalStarts(positions, validCount ? partCount : 2).map(s => ({
          start: s,
          assignedTo: null, deadline: null, completed: false,
        })))

  // A completed part keeps its place: the number of parts changes only once
  // it is reopened.
  const hasCompleted = shown.some(r => r.completed)
  const countMismatch = validCount && partCount !== shown.length && hasCompleted
    ? 'Reopen the completed parts to change the number of parts.'
    : undefined
  // Save stores what the table shows, so it waits while Parts says otherwise.
  const countOff = partCount !== shown.length
    ? countError ?? countMismatch ?? 'Pick the number of parts again.'
    : undefined

  // An even cut into n parts; rows keep their linguist and due date by place.
  const cut = (base: DraftPart[], n: number): DraftPart[] =>
    equalStarts(positions, n).map((s, i) => ({
      ...(base[i] && !base[i].completed ? { assignedTo: base[i].assignedTo, deadline: base[i].deadline } : { assignedTo: null, deadline: null }),
      id: base[i]?.completed ? undefined : base[i]?.id,
      start: s,
      completed: false,
    }))
  const splitEvenly = (n: number) => { setRows(cut(shown, n)); setCutFrom(null) }
  const changeCount = (n: number) => {
    setPartCount(n)
    // Until both load, the draft is empty: never cut from it.
    if (!layoutQ.data || !partsQ.data) return
    const base = cutFrom ?? shown
    setCutFrom(base)
    if (base.some(r => r.completed) || !Number.isInteger(n) || n < 2 || n > maxCount) return
    setRows(n === base.length ? base : cut(base, n))
  }

  const starts = shown.map(r => r.start)
  const startsKey = starts.join(',')
  // eslint-disable-next-line react-hooks/exhaustive-deps -- startsKey stands for starts
  const ranges = useMemo(() => partRanges(positions, starts), [positions, startsKey])
  const problem = positions.length === 0 ? null : startsProblem(positions, starts, ranges)

  const invalidateKeys = [queryKeys.job.steps(jobId), queryKeys.jobs.tasks(projectId), queryKeys.job.detail(jobId)]
  const saveMut = useMutationWithToast({
    mutationFn: (parts: DraftPart[]) => setTaskParts(jobId, taskId, parts.map(p => ({
      id: p.id,
      start_position: p.start,
      assigned_to: p.assignedTo,
      deadline: p.deadline,
    }))),
    successMessage: (_d, parts) => (existing.length > 0 ? `Split updated: ${count(parts.length, 'part')}` : `Task split into ${count(parts.length, 'part')}`),
    errorMessage: 'Could not save the split',
    invalidateKeys,
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: queryKeys.job.translations(jobId) })
      onOpenChange(false)
    },
  })

  const mergeMut = useMergeParts({ projectId, jobId, taskId, onMerged: () => { setMerged(shown); onOpenChange(false) } })

  const reopenMut = useMutationWithToast({
    mutationFn: (partId: number) => reopenTaskPart(jobId, taskId, partId),
    successMessage: 'Part reopened',
    errorMessage: 'Could not reopen the part',
    invalidateKeys,
    // The row takes edits again and the rest of the draft stays as it is.
    // When Parts asks for another number, the reopen that clears the last
    // completed part cuts it.
    onSuccess: (_d, partId) => {
      const next = shown.map(r => (r.id === partId ? { ...r, completed: false } : r))
      setCutFrom(null)
      setRows(validCount && partCount !== next.length && !next.some(r => r.completed) ? cut(next, partCount) : next)
    },
  })
  const meta: RowMeta = {
    ranges,
    people,
    update: (index, change) => { setRows(shown.map((r, i) => (i === index ? { ...r, ...change } : r))); setCutFrom(null) },
    reopen: index => { const id = shown[index]?.id; if (id != null) reopenMut.mutate(id) },
    reopening: reopenMut.isPending,
  }
  const loading = partsQ.isPending || layoutQ.isPending
  // A stored split saves only once something changed.
  const unchanged = existing.length > 0 && rows === null

  return (
    // A click outside an edited draft (a quick one after a date pick closed
    // its calendar) leaves the dialog open; Cancel, the X and Escape close it.
    <Dialog open={open} onOpenChange={onOpenChange} keepOpen={saveMut.isPending || mergeMut.isPending} disablePointerDismissal={rows !== null}>
      <DialogContent className="sm:max-w-4xl" data-testid="split-task-dialog">
        <DialogHeader>
          <DialogTitle>Split task</DialogTitle>
          <DialogDescription>{subject}</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <div className="flex items-end gap-2">
            <FormField label="Parts" className="w-28" error={countError ?? countMismatch}>
              <Input
                type="number"
                min={2}
                max={maxCount}
                value={String(partCount)}
                onChange={e => changeCount(Number(e.target.value))}
                disabled={loading}
                data-testid="split-part-count"
              />
            </FormField>
            <Button
              variant="outline"
              startIcon={<Scissors />}
              onClick={() => splitEvenly(partCount)}
              disabled={!layoutQ.data || !validCount}
              disabledReason={countError}
              data-testid="split-evenly"
            >
              Split evenly by words
            </Button>
          </div>
          {loading ? (
            <LoadingPlaceholder size="sm" />
          ) : (
            // Many parts scroll here, so the title, Parts and Save stay on screen.
            <div className="max-h-[50vh] overflow-y-auto">
              <DataTable columns={columns} data={shown} meta={meta as unknown as Record<string, unknown>} rowTestId={r => `split-part-${shown.indexOf(r)}`} />
            </div>
          )}
          {problem && <Alert tone="error">{problem}</Alert>}
        </div>
        <DialogFooter>
          {(existing.length > 0 || merged) && (
            <Button
              variant="outline"
              className="mr-auto"
              onClick={() => setConfirmMerge(true)}
              loading={mergeMut.isPending}
              disabled={saveMut.isPending || mergeMut.isPending || !open}
              data-testid="split-merge"
            >
              Merge
            </Button>
          )}
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={saveMut.isPending || mergeMut.isPending}>Cancel</Button>
          <Button
            onClick={() => saveMut.mutate(shown)}
            loading={saveMut.isPending}
            // Off while the dialog closes too: a quick second click would save
            // again during the close animation.
            disabled={!open || loading || mergeMut.isPending || problem !== null || shown.length === 0 || unchanged || countOff !== undefined}
            disabledReason={problem ?? countOff ?? (unchanged ? NOTHING_CHANGED_REASON : 'Split the task into at least 2 parts.')}
            data-testid="split-save"
          >
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
      <MergePartsConfirm open={confirmMerge} onOpenChange={setConfirmMerge} onConfirm={() => mergeMut.mutate()} />
    </Dialog>
  )
}
