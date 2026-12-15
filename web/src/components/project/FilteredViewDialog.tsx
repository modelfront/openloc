// Filtered view: join the selected tasks (one workflow step of several files)
// and share their segments out as new tasks by filter, each with its own
// linguist and due date. A bar on top shows the selected tasks' repeated
// words and the others' at each TM match percent; "Start from" fills in a common set of filters. A
// segment matching several filters goes to the first task listed. The Not
// captured task (kind `rest`) takes what no filter takes and appears only
// when something is left. The counts come from
// the server's preview; tasks that hold nothing can be removed in one click.
import { useMemo, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Plus } from 'lucide-react'

import { createFilteredView, fetchFilteredViewMatchSpread, previewFilteredView, type FilteredViewCount, type FilteredViewMatchCount } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { count } from '@/lib/plural'
import { cn } from '@/lib/utils'
import { MAX_VIEW_FILTERS, NOT_CAPTURED, VIEW_PRESETS, draftProblem, rangeOverlaps, draftsOf, filtersOf, type DraftViewTask } from '@/lib/filtered-view'
import { useDebounce } from '@/hooks/useDebounce'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { useOnChange } from '@/hooks/useOnChange'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { RangeSlider } from '@/components/ui/range-slider'
import { DeadlinePicker } from '@/components/ui/deadline-picker'
import { DeleteButton } from '@/components/ui/delete-button'
import { Alert } from '@/components/ui/alert'
import { Hint } from '@/components/ui/tooltip'
import type { ComboboxOption } from '@/components/ui/combobox'
import { LinguistPicker, useTaskPeople } from './task-holder-fields'

interface Props {
  open: boolean
  onOpenChange: (open: boolean) => void
  projectId: number
  /** The tasks to join (job step assignment ids). */
  taskIds: number[]
  /** What is joined: the files, their language and the step. */
  subject: React.ReactNode
  onCreated?: () => void
}

// The dialog opens with one Repetitions task; Add task adds a TM match task.
const DEFAULT_TASKS = draftsOf(VIEW_PRESETS[0].filters)
const NEW_TASK: DraftViewTask = { kind: 'tm_match', min: 99, max: 101, assignedTo: null, deadline: null }
const REPETITIONS_TASK = DEFAULT_TASKS[0]

/** A TM match percent's colour, one hue by magnitude: darker for a higher
 *  match on a light surface, lighter on a dark one. The scale runs from
 *  MATCH_FLOOR (fuzzy matches below it are rare and share its shade) to 101. */
const MATCH_FLOOR = 50
const matchStep = (pct: number) => (Math.max(pct, MATCH_FLOOR) - MATCH_FLOOR) / (101 - MATCH_FLOOR)
const matchLight = (pct: number) => `oklch(${(0.9 - 0.5 * matchStep(pct)).toFixed(3)} 0.14 255)`
const matchDark = (pct: number) => `oklch(${(0.36 + 0.5 * matchStep(pct)).toFixed(3)} 0.14 255)`
const rangeStyle = (hi: number, lo: number) => ({
  '--match-hi': matchLight(hi), '--match-lo': matchLight(lo), '--match-hi-dark': matchDark(hi), '--match-lo-dark': matchDark(lo),
}) as React.CSSProperties
const matchStyle = (pct: number) => ({ '--match-light': matchLight(pct), '--match-dark': matchDark(pct) }) as React.CSSProperties
/** The values a TM match range's slider takes: every percent from
 *  MATCH_FLOOR, where most ranges are, and every fifth below it. */
const MATCH_STOPS = [
  ...Array.from({ length: MATCH_FLOOR / 5 }, (_, i) => i * 5),
  ...Array.from({ length: 102 - MATCH_FLOOR }, (_, i) => MATCH_FLOOR + i),
]
const MATCH_FILL = 'bg-(--match-light) dark:bg-(--match-dark)'
const NO_MATCH_FILL = 'bg-muted-foreground/25'
/** Repetitions are a kind, not a match: a soft gold, the hue colour-blind
 *  readers tell apart from the blues best. Kept light: a darker gold reads
 *  as brown. */
const REPEAT_FILL = 'bg-[oklch(0.84_0.11_88)] dark:bg-[oklch(0.8_0.1_88)]'

/** A task's colour on its card, the colour of what it takes in the bar:
 *  Repetitions gold, a TM match range its blues, Not captured grey. */
function Swatch({ draft, rest }: { draft: DraftViewTask; rest: boolean }) {
  const range = !rest && draft.kind === 'tm_match' && draft.min != null && draft.max != null
  return (
    <span
      aria-hidden="true"
      className={cn(
        'size-3.5 shrink-0 rounded',
        rest ? NO_MATCH_FILL : draft.kind === 'repetitions' ? REPEAT_FILL
          : range ? 'bg-linear-to-b from-(--match-hi) to-(--match-lo) dark:from-(--match-hi-dark) dark:to-(--match-lo-dark)' : 'bg-muted',
      )}
      style={range ? rangeStyle(draft.max!, draft.min!) : undefined}
    />
  )
}

/** The selected tasks' words: the repeated segments first, then the others
 *  at each TM match percent, one slice per percent (no fixed bands),
 *  highest first, no match last. */
function MatchBar({ repetitions, matches }: { repetitions: FilteredViewCount; matches: FilteredViewMatchCount[] }) {
  const total = repetitions.words + matches.reduce((sum, m) => sum + m.words, 0)
  if (total === 0) return null
  const noMatch = matches.find(m => m.match == null)
  const sizes = (c: FilteredViewCount) => `${count(c.segments, 'segment')} · ${count(c.words, 'word')}`
  const label = (m: FilteredViewMatchCount) => `${m.match == null ? 'No match' : `${m.match} %`}: ${sizes(m)}`
  const summary = [...(repetitions.words > 0 ? [`Repetitions: ${sizes(repetitions)}`] : []), ...matches.map(label)]
  return (
    <div className="space-y-2" data-testid="view-match-bar">
      <p className="text-xs text-muted-foreground">Repetitions and TM matches of the {count(total, 'word')}</p>
      <div className="flex h-7 gap-px overflow-hidden rounded-md" role="img" aria-label={summary.join(', ')}>
        {repetitions.words > 0 && (
          <Hint label={`Repetitions: ${sizes(repetitions)}`}>
            <span className={cn('h-full', REPEAT_FILL)} style={{ width: `${(repetitions.words / total) * 100}%` }} data-testid="view-match-repetitions" />
          </Hint>
        )}
        {matches.filter(m => m.words > 0).map(m => (
          <Hint key={m.match ?? 'none'} label={label(m)}>
            <span
              className={cn('h-full', m.match == null ? NO_MATCH_FILL : MATCH_FILL)}
              style={{ width: `${(m.words / total) * 100}%`, ...(m.match == null ? {} : matchStyle(m.match)) }}
              data-testid={`view-match-${m.match ?? 'none'}`}
            />
          </Hint>
        ))}
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs">
        {repetitions.words > 0 && (
          <span className="inline-flex items-center gap-1.5">
            <span aria-hidden="true" className={cn('size-3.5 rounded', REPEAT_FILL)} />Repetitions · {count(repetitions.words, 'word')}
          </span>
        )}
        <span className="inline-flex items-center gap-1.5">
          101 %
          <span
            aria-hidden="true"
            className="h-2.5 w-24 rounded bg-linear-to-r from-(--match-hi) to-(--match-lo) dark:from-(--match-hi-dark) dark:to-(--match-lo-dark)"
            style={rangeStyle(101, MATCH_FLOOR)}
          />
          {MATCH_FLOOR} % or less
        </span>
        {noMatch && (
          <span className="inline-flex items-center gap-1.5">
            <span aria-hidden="true" className={cn('size-3.5 rounded', NO_MATCH_FILL)} />No match · {count(noMatch.words, 'word')}
          </span>
        )}
      </div>
    </div>
  )
}

/** One task of the view to be: its filter, size, linguist and due date. */
function TaskCard({ index, draft, size, stale, people, update, remove, warning }: {
  /** The task's place in the list, -1 for the Not captured task. */
  index: number
  draft: DraftViewTask
  size: FilteredViewCount | undefined
  /** The size is the last preview's, while new counts load. */
  stale?: boolean
  people: ComboboxOption[]
  update: (change: Partial<DraftViewTask>) => void
  remove: (() => void) | null
  /** Why the task's TM match range is probably not meant (it overlaps an earlier task's). */
  warning: string | null
}) {
  const rest = index === -1
  const key = rest ? 'rest' : String(index)
  const name = rest ? `the ${NOT_CAPTURED} task` : `task ${index + 1}`
  return (
    <div
      className={cn(
        'grid grid-cols-[14px_minmax(0,1fr)_6rem_10.5rem_6rem_2rem] items-center gap-x-3 rounded-lg border px-3.5 py-3 text-sm',
        rest && 'border-dashed bg-muted/40',
      )}
      data-testid={rest ? 'view-task-rest' : `view-task-${index}`}
    >
      <Swatch draft={draft} rest={rest} />
      {rest || draft.kind === 'repetitions' ? (
        <span className="flex min-w-0 flex-col">
          <span className="font-semibold">{rest ? NOT_CAPTURED : `${index + 1} · Repetitions`}</span>
          <span className="text-xs text-muted-foreground">
            {rest ? 'Every segment no task above takes' : 'Repetitions across all selected tasks'}
          </span>
        </span>
      ) : (
        <span className="flex min-w-0 flex-col gap-1">
          <span className="font-semibold">{index + 1} · TM match</span>
          <span className="flex items-center gap-3">
            {/* The label keeps a fixed width ("100–101 %" fits), so the
                slider does not shift under the pointer as its text changes. */}
            <RangeSlider
              stops={MATCH_STOPS}
              className="w-auto flex-1"
              value={[draft.min ?? 0, draft.max ?? 101]}
              onChange={([min, max]) => update({ min, max })}
              getAriaLabel={thumb => `Task ${index + 1} ${thumb === 0 ? 'lowest' : 'highest'} TM match`}
              indicatorClassName="bg-linear-to-r from-(--match-lo) to-(--match-hi) dark:from-(--match-lo-dark) dark:to-(--match-hi-dark)"
              indicatorStyle={rangeStyle(draft.max ?? 101, draft.min ?? 0)}
              data-testid={`view-task-range-${index}`}
            />
            <span className="w-[5.25rem] shrink-0 whitespace-nowrap tabular-nums font-medium" data-testid={`view-task-range-label-${index}`}>
              {`${draft.min}–${draft.max} %`}
            </span>
          </span>
        </span>
      )}
      <span
        // Two lines tall even while counting ("…"), so the card keeps its height.
        className={cn('flex min-h-9 flex-col justify-center gap-1 text-xs tabular-nums text-muted-foreground transition-opacity', stale && 'opacity-60')}
        data-testid={`view-task-size-${key}`}
      >
        {size ? (
          <>
            <span>{count(size.segments, 'segment')}</span>
            <span>{count(size.words, 'word')}</span>
          </>
        ) : '…'}
      </span>
      <LinguistPicker
        people={people}
        value={draft.assignedTo}
        onChange={assignedTo => update({ assignedTo })}
        label={`Linguist of ${name}`}
        testId={`view-task-assignee-${key}`}
      />
      <DeadlinePicker value={draft.deadline} onChange={deadline => update({ deadline })} aria-label={`Due date of ${name}`} />
      {remove
        ? <DeleteButton size="icon-sm" aria-label={`Remove task ${index + 1}`} onClick={remove} data-testid={`view-task-remove-${index}`} />
        : <span />}
      {warning && <Alert tone="warning" className="col-span-full mt-2" data-testid={`view-task-overlap-${index}`}>{warning}</Alert>}
    </div>
  )
}

export function FilteredViewDialog({ open, onOpenChange, projectId, taskIds, subject, onCreated }: Props) {
  const [drafts, setDrafts] = useState<DraftViewTask[]>(DEFAULT_TASKS)
  const [rest, setRestDraft] = useState<DraftViewTask>({ kind: 'repetitions', min: null, max: null, assignedTo: null, deadline: null })
  useOnChange([open], () => {
    if (open) {
      setDrafts(DEFAULT_TASKS)
      setRestDraft(r => ({ ...r, assignedTo: null, deadline: null }))
    }
  })
  const people = useTaskPeople(taskIds, open)

  const filters = useMemo(() => filtersOf(drafts), [drafts])
  const filtersOK = draftProblem(drafts) === null
  // Typing a range refetches once the typing stops.
  const previewKey = useDebounce(JSON.stringify({ taskIds, filters }), 300)
  const previewQ = useQuery({
    queryKey: queryKeys.filteredView.preview(projectId, previewKey),
    queryFn: () => {
      const { taskIds: ids, filters: f } = JSON.parse(previewKey) as { taskIds: number[]; filters: typeof filters }
      return previewFilteredView(projectId, ids, f)
    },
    enabled: open && filtersOK,
    placeholderData: keepPreviousData,
  })
  const preview = previewQ.data
  const spreadQ = useQuery({
    queryKey: queryKeys.filteredView.matchSpread(projectId, taskIds),
    queryFn: () => fetchFilteredViewMatchSpread(projectId, taskIds),
    enabled: open,
  })
  const spread = spreadQ.data
  const fresh = preview && !previewQ.isPlaceholderData && previewKey === JSON.stringify({ taskIds, filters })
  const problem = draftProblem(drafts, fresh ? preview : undefined)
    ?? (previewQ.error instanceof Error ? previewQ.error.message : null)

  const createMut = useMutationWithToast({
    mutationFn: () => createFilteredView(
      projectId,
      taskIds,
      drafts.map((d, i) => ({ ...filters[i], assigned_to: d.assignedTo, deadline: d.deadline })),
      { assigned_to: rest.assignedTo, deadline: rest.deadline },
    ),
    successMessage: v => `View created with ${count(v.tasks.length, 'task')}`,
    errorMessage: 'Could not create the view',
    invalidateKeys: [queryKeys.jobs.byProject(projectId), queryKeys.job.allSteps, queryKeys.tasks.all, queryKeys.filteredView.all],
    onSuccess: () => {
      onOpenChange(false)
      onCreated?.()
    },
  })

  const update = (index: number, change: Partial<DraftViewTask>) => setDrafts(ds => ds.map((d, i) => (i === index ? { ...d, ...change } : d)))
  const filtersKey = JSON.stringify(filters)
  const hasRepetitions = drafts.some(d => d.kind === 'repetitions')
  const atLimit = drafts.length >= MAX_VIEW_FILTERS
  const limitReason = `A view creates at most ${MAX_VIEW_FILTERS} filtered tasks.`
  // One overlap warning at a time: the first task's, then the next once it is settled.
  const overlaps = rangeOverlaps(drafts)
  const firstOverlap = overlaps.findIndex(w => w != null)
  // Start from can leave tasks that hold nothing; one click drops them,
  // when at least one task keeps segments.
  const empty = drafts.map((_, i) => fresh && preview.tasks[i]?.segments === 0)
  const canRemoveEmpty = empty.some(Boolean) && empty.some(e => !e)
  // While new counts load, the Not captured task and the Create label keep
  // the last preview's answer (greyed), so nothing hides and reappears.
  const showRest = preview != null && preview.rest.segments > 0
  const created = drafts.length + (showRest ? 1 : 0)

  return (
    <Dialog open={open} onOpenChange={onOpenChange} keepOpen={createMut.isPending}>
      <DialogContent className="sm:max-w-5xl" data-testid="filtered-view-dialog">
        <DialogHeader>
          <DialogTitle>Create view</DialogTitle>
          <DialogDescription>{subject}</DialogDescription>
        </DialogHeader>
        <div className="space-y-4">
          {spread && <MatchBar repetitions={spread.repetitions} matches={spread.matches} />}
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs text-muted-foreground">Start from</span>
            {VIEW_PRESETS.map(p => (
              <Button
                key={p.id}
                variant="outline"
                size="xs"
                aria-pressed={JSON.stringify(p.filters) === filtersKey}
                onClick={() => setDrafts(draftsOf(p.filters))}
                data-testid={`view-preset-${p.id}`}
              >
                {p.label}
              </Button>
            ))}
          </div>
          <div className="max-h-[45vh] space-y-2 overflow-y-auto">
            {drafts.map((draft, i) => (
              <TaskCard
                key={i}
                index={i}
                draft={draft}
                size={fresh ? preview.tasks[i] : undefined}
                people={people}
                update={change => update(i, change)}
                remove={drafts.length > 1 ? () => setDrafts(ds => ds.filter((_, j) => j !== i)) : null}
                warning={i === firstOverlap ? overlaps[i] : null}
              />
            ))}
            {showRest && (
              <TaskCard
                index={-1}
                draft={rest}
                size={preview.rest}
                stale={!fresh}
                people={people}
                update={change => setRestDraft(r => ({ ...r, ...change }))}
                remove={null}
                warning={null}
              />
            )}
          </div>
          {fresh && preview.rest.segments === 0 && (
            <p className="text-sm text-muted-foreground" data-testid="view-no-rest">No {NOT_CAPTURED} task: the tasks above take every segment.</p>
          )}
          <div className="flex flex-wrap gap-2">
            <Button
              variant="outline"
              size="sm"
              startIcon={<Plus />}
              onClick={() => setDrafts(ds => [...ds, NEW_TASK])}
              disabled={atLimit}
              disabledReason={limitReason}
              data-testid="view-add-task"
            >
              Add TM match task
            </Button>
            {/* Repetitions go first: listed first, they take every copy of a
                repeated segment before a TM match task can. */}
            <Button
              variant="outline"
              size="sm"
              startIcon={<Plus />}
              onClick={() => setDrafts(ds => [REPETITIONS_TASK, ...ds])}
              disabled={hasRepetitions || atLimit}
              disabledReason={hasRepetitions ? 'There is a Repetitions task already.' : limitReason}
              data-testid="view-add-repetitions"
            >
              Add Repetitions task
            </Button>
          </div>
          {problem && (
            <Alert tone="error">
              <span className="flex flex-wrap items-center justify-between gap-2">
                {problem}
                {canRemoveEmpty && (
                  <Button variant="outline" size="xs" onClick={() => setDrafts(ds => ds.filter((_, i) => !empty[i]))} data-testid="view-remove-empty">
                    Remove empty tasks
                  </Button>
                )}
              </span>
            </Alert>
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)} disabled={createMut.isPending}>Cancel</Button>
          <Button
            onClick={() => createMut.mutate()}
            loading={createMut.isPending}
            disabled={!open || !fresh || problem !== null}
            disabledReason={problem ?? 'Counting the segments…'}
            data-testid="view-create"
          >
            {preview ? `Create ${count(created, 'task')}` : 'Create tasks'}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
