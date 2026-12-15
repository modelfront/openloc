import { useState, useEffect, useRef, useMemo, type ReactNode } from 'react'
import { useOnChange } from '@/hooks/useOnChange'
import { baseLanguage } from '@/lib/lang-pair'
import { tmDirection, reversedLast } from './tm-direction'
import { arrayMove } from '@dnd-kit/sortable'
import { SortableList } from '@/components/list/SortableList'
import { SortableGridRow } from '@/components/list/SortableGridRow'
import { toast } from 'sonner'
import { DeleteButton } from '@/components/ui/delete-button'
import { Hint } from '@/components/ui/tooltip'
import { HelpTip } from '@/components/ui/help-tip'
import { Combobox, createAction } from '@/components/ui/combobox'
import { DragHandle } from '@/components/ui/drag-handle'
import { modeHasRead, modeHasWrite, toggleMode } from '@/lib/tm-mode'
import { useDebouncedCallback } from '../../hooks/useDebouncedCallback'
import type { CreateResourceContext, CreateResourceResult } from '../AssignmentSection'
import { tmEntriesLabel } from '@/lib/tm-display'
import { NoUnassignedTMs, TMLangs, pickerChip } from './TMAssignmentParts'
import { PenaltyInput } from './PenaltyInput'
import { errorText } from '@/lib/error-text'
import { SaveStatus } from '@/components/ui/save-status'
import { useSavedFlash } from '@/hooks/useSavedFlash'
import { cn } from '@/lib/utils'
import { tableHeaderRowClass } from '@/components/list/list-row'
import { TextLink } from '@/components/ui/text-link'
import { tmPath } from '@/lib/asset-links'

// TM assignments are per-TM. A TM declares its own source + target
// languages, so the assignment row carries no per-pair languages —
// it's just the TM + mode + priority. This is why TM has a dedicated section
// instead of the shared AssignmentSection (which is per-(source,target) and
// still used for MT / Terminology).
export interface TMAssignmentItem {
  /** 0 for a not-yet-persisted row. */
  id: number
  tmId: number
  mode: string
  priority: number
  // Deducted from every match out of this TM, 0–100. A penalised
  // match is also never auto-confirmed.
  penaltyPct?: number
}

/** A TM collection with its declared languages. */
export interface TMResource {
  id: number
  name: string
  source_language?: string | null
  target_languages?: string[] | null
  /** Entries in the TM; absent when the caller has no count. */
  entry_count?: number
}

export function TMAssignmentSection({
  items,
  tmCollections,
  projectSourceLanguage,
  projectTargetLanguages,
  initialEditing,
  onDraftChange,
  onSave,
  onCreateNewResource,
  createNewLabel,
  readOnly = false,
  linkTMs = true,
  variant = 'card',
  footer,
}: {
  items: TMAssignmentItem[]
  tmCollections: TMResource[]
  /** Filter the picker to TMs whose declared source matches this. Undefined
   *  (e.g. templates, which have no source language) disables the filter. */
  projectSourceLanguage?: string
  /** Used to warn when a TM covers none of the project's targets. */
  projectTargetLanguages?: string[]
  initialEditing?: boolean
  onDraftChange?: (items: TMAssignmentItem[]) => void
  onSave?: (items: TMAssignmentItem[]) => Promise<void>
  onCreateNewResource?: (ctx: CreateResourceContext) => Promise<CreateResourceResult | null>
  createNewLabel?: string
  /** The rows belong to a linked TM profile: shown, not editable. */
  readOnly?: boolean
  /** Each TM's name links to its page; off where that page is closed. */
  linkTMs?: boolean
  /**
   * `embedded` drops the card chrome so the parent's section owns the border,
   * and uses the smaller "Translation memories" heading.
   */
  variant?: 'card' | 'embedded'
  /** Rendered inside the section, under the list (the TM lookup order). */
  footer?: ReactNode
}) {
  const [rows, setRows] = useState<TMAssignmentItem[]>(items)
  const [saving, setSaving] = useState(false)
  const [savedFlash, flashSaved] = useSavedFlash()
  // What the server holds: a refused save puts the rows back to this.
  const savedRowsRef = useRef(items)
  // The rows the last edit asks for. A save sends what this holds when its
  // turn comes, so a save queued behind a refused one never resends the
  // refused change.
  const intendedRowsRef = useRef(items)
  // Counts refused saves. An edit carries the count it was made under; one
  // made before a refusal was built on rows that refusal put back.
  const [refusals, setRefusals] = useState(0)
  const refusalsRef = useRef(0)

  // New items from the server replace the rows and both baselines.
  useOnChange([items], () => setRows(items))
  useEffect(() => {
    savedRowsRef.current = items
    intendedRowsRef.current = items
  }, [items])

  const tmById = useMemo(() => {
    const m = new Map<number, TMResource>()
    for (const t of tmCollections) m.set(t.id, t)
    return m
  }, [tmCollections])

  // Picker: TMs that serve the project, forward or in the reverse pair
  // (tmDirection). No project source (template) ⇒ no filter. Already-assigned
  // TMs are excluded so you can't add a duplicate (per-TM UNIQUE).
  const assignedIds = useMemo(() => new Set(rows.map(r => r.tmId)), [rows])
  const isReversed = (tm?: TMResource) => tmDirection(tm, projectSourceLanguage, projectTargetLanguages) === 'reversed'
  const pickerResources = useMemo(() => {
    return tmCollections
      .filter(t => !assignedIds.has(t.id))
      .map(t => ({ t, direction: tmDirection(t, projectSourceLanguage, projectTargetLanguages) }))
      .filter(({ direction }) => direction !== null)
      .map(({ t, direction }) => ({ id: t.id, name: t.name, entry_count: t.entry_count, reversed: direction === 'reversed' }))
  }, [tmCollections, assignedIds, projectSourceLanguage, projectTargetLanguages])

  // The list shows the rows in the order lookups check them: the stored
  // order, with every TM in the reverse pair under every other one. Each
  // group sorts on its own, so a reversed TM cannot be dragged above the rest.
  const groups = reversedLast(rows, r => isReversed(tmById.get(r.tmId)))
  const ordered = [...groups.forward, ...groups.reversed]

  // Every save replaces the whole list, so saves run one after another: two in
  // flight could land in either order and leave the older list.
  const saveChain = useRef<Promise<unknown>>(Promise.resolve())
  // Resolves to whether this change is on the server.
  const persist = (rowsWanted: TMAssignmentItem[], madeUnder: number): Promise<boolean> => {
    if (madeUnder !== refusalsRef.current) return Promise.resolve(false)
    intendedRowsRef.current = rowsWanted
    setSaving(true)
    const run = saveChain.current.then(async () => {
      const newRows = intendedRowsRef.current
      // Nothing new to send: an earlier save took this change with it, or a
      // refusal since put it back.
      if (newRows === savedRowsRef.current) return refusalsRef.current === madeUnder
      if (!onSave) return true
      try {
        await onSave(newRows)
        savedRowsRef.current = newRows
        flashSaved()
        return true
      } catch (err) {
        toast.error(errorText(err, 'Failed to save the translation memories'))
        refusalsRef.current++
        setRefusals(refusalsRef.current)
        intendedRowsRef.current = savedRowsRef.current
        setRows(savedRowsRef.current)
        return false
      }
    })
    saveChain.current = run
    run.finally(() => { if (saveChain.current === run) setSaving(false) })
    return run
  }

  const persistToBackend = useDebouncedCallback(
    (rowsWanted: TMAssignmentItem[], madeUnder: number) => { void persist(rowsWanted, madeUnder) },
    400,
  )

  useEffect(() => () => persistToBackend.flush(), [persistToBackend])

  const autoSave = (newRows: TMAssignmentItem[]) => {
    if (initialEditing && onDraftChange) {
      onDraftChange(newRows)
    } else if (onSave) {
      setSaving(true)
      persistToBackend(newRows, refusals)
    }
  }

  const updateRow = (idx: number, field: 'mode', value: string) => {
    const newRows = ordered.map((r, i) => (i === idx ? { ...r, [field]: value } : r))
    setRows(newRows)
    autoSave(newRows)
  }

  // A row's penalty, already parsed and clamped by PenaltyInput, which has
  // waited for the pause in typing: it saves at once and reports whether the
  // save went through.
  const commitPenalty = (idx: number, pct: number): Promise<boolean> | undefined => {
    if (pct === (ordered[idx]?.penaltyPct ?? 0)) return
    const newRows = ordered.map((r, i) => (i === idx ? { ...r, penaltyPct: pct } : r))
    setRows(newRows)
    if (initialEditing && onDraftChange) {
      onDraftChange(newRows)
      return
    }
    if (!onSave) return
    persistToBackend.cancel()
    return persist(newRows, refusals)
  }

  // Toggle a Read/Write checkbox; keeps at least one checked (a TM with neither
  // does nothing, so we ignore a toggle that would clear both).
  const toggleModeRow = (idx: number, which: 'read' | 'write') => {
    const next = toggleMode(ordered[idx]?.mode, which)
    if (next === null) return
    updateRow(idx, 'mode', next)
  }

  const removeRow = (idx: number) => {
    // Reindex priority so it stays 0..n-1 (= row order) after a removal.
    const newRows = ordered.filter((_, i) => i !== idx).map((r, i) => ({ ...r, priority: i }))
    setRows(newRows)
    autoSave(newRows)
  }

  const addTM = (tmId: number) => {
    if (rows.some(r => r.tmId === tmId)) return
    // A new TM goes to the bottom of its group (checked last there). A
    // reversed TM is read only.
    const reversed = isReversed(tmById.get(tmId))
    const added = { id: 0, tmId, mode: reversed ? 'read' : 'read_write', priority: 0, penaltyPct: 0 }
    const newRows = (reversed ? [...ordered, added] : [...groups.forward, added, ...groups.reversed])
      .map((r, i) => ({ ...r, priority: i }))
    setRows(newRows)
    autoSave(newRows)
  }

  // Drag-to-sort. Priority is the row order (0 = top = checked first); the
  // list re-sorts and saves once, on drop.
  const handleMove = (group: TMGroup, from: number, to: number) => {
    const reordered = reorderInGroup(groups, group, from, to)
    setRows(reordered)
    autoSave(reordered)
  }

  // Warn when a TM's declared targets don't overlap the project's targets — the
  // TM's source matched (it's in the picker) but it can't help this project's
  // pairs until its targets align. TMs with no declared targets are wildcards,
  // so they never warn.
  const targetOverlapMissing = (tm?: TMResource): boolean => {
    if (!tm || !projectTargetLanguages?.length || isReversed(tm)) return false
    const tgts = tm.target_languages ?? []
    if (tgts.length === 0) return false
    const projBases = new Set(projectTargetLanguages.map(baseLanguage))
    return !tgts.some(t => projBases.has(baseLanguage(t)))
  }

  // Columns: [drag handle] [TM name] [languages] [read] [write] [penalty] [remove].
  // Read/Write are independent checkboxes.
  // Edge columns (handle, remove) get breathing room from the card walls.
  //
  // Name and languages each get a floor + 1fr, so they share the slack and the
  // name (which has `truncate`) gives way first — a fixed-width name column
  // pushes "EN → ES, FR, DE" under the Read checkbox.
  // The first column shows the lookup sequence: handle, 1-based number, and a
  // "Master" chip on the top row, so the order reads as an order and not as a
  // list that happens to be sortable.
  const gridCols = '112px minmax(200px, 1fr) minmax(140px, 1fr) 64px 64px 84px 48px'

  const embedded = variant === 'embedded'
  return (
    <div
      className={embedded ? '' : 'bg-card rounded-lg border border-gray-200 dark:border-gray-800 p-4'}
      data-testid="tm-assignments"
      data-readonly={readOnly ? 'true' : undefined}
    >
      <div className="flex max-md:flex-wrap items-center justify-between gap-3 mb-3">
        <div className="flex items-center gap-1">
          {!embedded && <h3 className="text-sm font-medium text-gray-700 dark:text-gray-300">Translation memory</h3>}
          {embedded && <h4 className="text-xs font-medium text-gray-700 dark:text-gray-300">Translation memories</h4>}
          <HelpTip text="Assign translation memories to this project. A TM applies to its own declared source → target languages (set on the TM). The TMs offered are those whose source matches the project, and those in the reverse language pair (an English→Italian TM on an Italian→English project), which are read only, sit under every other TM because they are checked after them, and whose matches are never confirmed automatically. Drag to set the sequence — the top TM (Master) is checked first, and where several TMs hold a match of the same score the earlier one wins. Give a memory you trust less a penalty to rank its matches below the others." />
        </div>
        <div className="flex items-center gap-3">
          <SaveStatus saving={saving} saved={savedFlash} />
          {/* Add: pick a source-matching TM (no per-pair languages to choose).
              Hidden while the rows belong to a TM profile. */}
          {!readOnly && (
            <Combobox
              options={pickerResources.map(r => ({ value: String(r.id), label: r.name, chip: pickerChip(r.entry_count, r.reversed) }))}
              value=""
              onChange={(id) => addTM(Number(id))}
              actions={onCreateNewResource ? [createAction(createNewLabel ?? 'Create new...', async () => {
                const result = await onCreateNewResource({ sourceLang: projectSourceLanguage ?? '', targetLang: '' })
                if (!result) return null
                addTM(result.id)
                return result.id
              }, addTM)] : undefined}
              placeholder="Add translation memory"
              className="w-56"
              contentClassName="w-[26rem]"
              data-testid="add-tm-select"
            />
          )}
        </div>
      </div>

      {rows.length > 0 ? (
        <div className="bg-card rounded-lg border border-gray-200 dark:border-gray-800 mb-3 overflow-x-auto overflow-y-hidden" data-testid="tm-assignment-table">
          <div
            className={cn(tableHeaderRowClass, 'rounded-t-lg')}
            style={{ display: 'grid', gridTemplateColumns: gridCols }}
          >
            <div className="px-3 py-2 flex items-center gap-1">
              Sequence
              <HelpTip text="The order translation memories are checked in. The Master (first) is looked up first; a lower TM is only consulted for segments the ones above it did not match, and ties go to the earlier TM. A TM in the reverse language pair is always checked after the others, so it sits under them." />
            </div>
            <div className="px-3 py-2">Translation memory</div>
            <div className="px-3 py-2">Languages</div>
            <div className="px-2 py-2 flex items-center justify-center">Read</div>
            <div className="px-2 py-2 flex items-center justify-center">Write</div>
            <div className="px-2 py-2 flex items-center justify-center gap-1">
              Penalty
              <HelpTip text="Subtracted from the score of every match out of this TM, so you can rank a client-provided or legacy memory below your own. A match that loses any points is also filled in for review rather than approved — even when the source text is identical. Leave it at 0% for memories you trust." />
            </div>
            <div className="px-3 py-2"></div>
          </div>

          {TM_GROUPS.map(name => groups[name].length > 0 && (
          // One sortable list per group; a row cannot leave its list's parent.
          <div key={name} data-testid={`tm-assignment-group-${name}`}>
          <SortableList ids={groups[name].map(r => r.tmId)} onMove={(from, to) => handleMove(name, from, to)}>
          {groups[name].map((item, i) => {
            const idx = groupOffset(groups, name) + i
            const tm = tmById.get(item.tmId)
            const warn = targetOverlapMissing(tm)
            const reversed = isReversed(tm)
            return (
              <SortableGridRow key={item.tmId} id={item.tmId} disabled={readOnly} gridCols={gridCols} testId={`tm-assignment-row-${item.tmId}`}
                className="border-b border-gray-100 dark:border-gray-800">
                {({ handleRef, handleProps }) => (<>
                <div className="flex items-center gap-2 py-2 pl-2" data-testid={`tm-assignment-sequence-${item.tmId}`}>
                  {!readOnly && <DragHandle
                    ref={handleRef}
                    {...handleProps}
                    tooltip="Drag to reorder (top = checked first). Keyboard: Space, arrows, Space."
                    data-testid={`tm-assignment-drag-${item.tmId}`}
                  />}
                  <span className="w-4 text-right text-xs tabular-nums text-gray-500 dark:text-gray-400">{idx + 1}</span>
                  {idx === 0 && (
                    <Hint label="Checked first; its matches win ties.">
                      <span
                        className="inline-flex items-center rounded px-1.5 py-0.5 text-[10px] font-medium uppercase tracking-wide bg-primary/10 text-primary"
                        data-testid="tm-assignment-master"
                      >
                        Master
                      </span>
                    </Hint>
                  )}
                </div>
                <div className="px-3 py-2 min-w-0">
                  <div className="text-sm text-gray-900 dark:text-gray-100 truncate">
                    {tm && linkTMs
                      ? <TextLink to={tmPath(tm.id)} newTab newTabIcon={false} data-testid={`tm-assignment-link-${tm.id}`}>{tm.name}</TextLink>
                      : tm?.name ?? `TM #${item.tmId}`}
                  </div>
                  {tm?.entry_count != null && (
                    <div className="text-xs text-gray-500 dark:text-gray-400" data-testid={`tm-assignment-size-${item.tmId}`}>{tmEntriesLabel(tm.entry_count)}</div>
                  )}
                </div>
                <div className="px-3 py-2 min-w-0" data-testid={`tm-assignment-langs-${item.tmId}`}>
                  <TMLangs tm={tm} warn={warn} reversed={reversed} />
                </div>
                <Hint label={reversed ? REVERSED_READ_ONLY : undefined}>
                  <div className="flex items-center justify-center py-2">
                    <input
                      type="checkbox"
                      checked={modeHasRead(item.mode)}
                      onChange={() => toggleModeRow(idx, 'read')}
                      disabled={readOnly || (reversed && modeHasRead(item.mode))}
                      aria-label="Read"
                      data-testid={`tm-assignment-read-${item.tmId}`}
                    />
                  </div>
                </Hint>
                <Hint label={reversed ? REVERSED_READ_ONLY : undefined}>
                  <div className="flex items-center justify-center py-2">
                    <input
                      type="checkbox"
                      checked={!reversed && modeHasWrite(item.mode)}
                      onChange={() => toggleModeRow(idx, 'write')}
                      disabled={readOnly || reversed}
                      aria-label="Write"
                      data-testid={`tm-assignment-write-${item.tmId}`}
                    />
                  </div>
                </Hint>
                <div className="flex items-center justify-center py-2">
                  {readOnly ? (
                    <span className="text-sm text-gray-700 dark:text-gray-300" data-testid={`tm-assignment-penalty-${item.tmId}`}>{item.penaltyPct ?? 0}%</span>
                  ) : (
                  <PenaltyInput
                    pct={item.penaltyPct ?? 0}
                    label={`Penalty for ${tm?.name ?? `TM #${item.tmId}`}`}
                    testId={`tm-assignment-penalty-${item.tmId}`}
                    onSave={pct => commitPenalty(idx, pct)}
                  />
                  )}
                </div>
                <div className="flex items-center justify-center py-2 pr-3">
                  {!readOnly && <DeleteButton size="icon-xs" onClick={() => removeRow(idx)} aria-label="Remove" data-testid={`tm-assignment-remove-${item.tmId}`} />}
                </div>
                </>)}
              </SortableGridRow>
            )
          })}
          </SortableList>
          </div>
          ))}
        </div>
      ) : (
        <div className="bg-card rounded-lg border border-gray-200 dark:border-gray-800 mb-3 overflow-x-auto overflow-y-hidden">
          <div
            className={cn(tableHeaderRowClass, 'rounded-t-lg')}
            style={{ display: 'grid', gridTemplateColumns: gridCols }}
          >
            <div className="px-3 py-2">Sequence</div>
            <div className="px-3 py-2">Translation memory</div>
            <div className="px-3 py-2">Languages</div>
            <div className="px-2 py-2 flex items-center justify-center">Read</div>
            <div className="px-2 py-2 flex items-center justify-center">Write</div>
            <div className="px-2 py-2 flex items-center justify-center">Penalty</div>
            <div className="px-3 py-2"></div>
          </div>
          <div className="flex flex-wrap items-center gap-3 px-3 py-3 text-sm text-gray-400 dark:text-gray-500" data-testid="tm-assignments-empty">
            <span>{readOnly ? 'The TM profile has no translation memories yet.' : 'No translation memories yet.'}</span>
          </div>
        </div>
      )}

      {!readOnly && projectSourceLanguage && pickerResources.length === 0 && (
        <p data-testid="tm-assignment-add-row" className="text-xs text-gray-400 dark:text-gray-500">
          <NoUnassignedTMs source={projectSourceLanguage} targets={projectTargetLanguages ?? []} />
        </p>
      )}
      {footer && <div className="mt-1">{footer}</div>}
    </div>
  )
}

const REVERSED_READ_ONLY = 'A TM in the reverse language pair is read only.'

/** The two groups of the list, in the order they are shown and checked. */
const TM_GROUPS = ['forward', 'reversed'] as const
type TMGroup = typeof TM_GROUPS[number]
type TMGroups = Record<TMGroup, TMAssignmentItem[]>

/** Where a group's first row sits in the whole list. */
const groupOffset = (groups: TMGroups, group: TMGroup) => (group === 'reversed' ? groups.forward.length : 0)

/** Moves a row inside its group (`from` and `to` are positions in that group)
 *  and renumbers the whole list's priority to match the order shown. */
export function reorderInGroup(groups: TMGroups, group: TMGroup, from: number, to: number): TMAssignmentItem[] {
  const offset = groupOffset(groups, group)
  return reorderRows([...groups.forward, ...groups.reversed], offset + from, offset + to)
}

/** Moves the row at `from` to `to` and renumbers priority to match the order. */
export function reorderRows(rows: TMAssignmentItem[], from: number, to: number): TMAssignmentItem[] {
  return arrayMove(rows, from, to).map((r, i) => ({ ...r, priority: i }))
}
