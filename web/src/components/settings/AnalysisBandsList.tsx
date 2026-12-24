// AnalysisBandsList — the bands of a saved analysis with their weights, as one
// list: Repetitions, 101%, 100%, the fuzzy bands (where each starts, where it
// ends, worked out, and Remove), Add fuzzy band, New and QE approved. Shared
// by the organization's Analysis bands card, which saves with its own button
// (onEdit), and the project and template Analysis card, which saves each
// committed change (onChange): on leaving a field or Enter, on adding a band
// and on removing one. The saved list is sorted, highest band first; the
// rows on screen sort once focus leaves the list.
import { useState, type ReactNode } from 'react'
import { fuzzyBandLabel } from '@/api/analyses'
import { Input } from '@/components/ui/input'
import { HelpTip } from '@/components/ui/help-tip'
import { AddItemButton } from '@/components/list/AddItemButton'
import { RowDeleteAction } from '@/components/list/RowAction'
import { AnalysisBandRow, WeightInput } from '@/components/settings/AnalysisBandRow'
import { checkCuts, nextCut, parseWeight, rangesOf, sameSetup, MAX_BANDS, type AnalysisBandsSetup } from '@/lib/analysis-bands'

type FixedBand = 'repetitions' | 'tm_101' | 'tm_100' | 'new' | 'qe'

/** The list as typed: every number is the text of its field. */
interface Draft {
  fixed: Record<FixedBand, string>
  fuzzy: { start: string; weight: string }[]
}

const ABOVE_FUZZY: { band: FixedBand; label: string }[] = [
  { band: 'repetitions', label: 'Repetitions' },
  { band: 'tm_101', label: '101%' },
  { band: 'tm_100', label: '100%' },
]
const BELOW_FUZZY: { band: FixedBand; label: string; hint?: string }[] = [
  { band: 'new', label: 'New' },
  { band: 'qe', label: 'QE approved', hint: 'Saved with the bands. Analyses do not use it yet.' },
]

/** Organization defaults are for inspection here. Only the custom editor needs controls. */
export function AnalysisBandsPreview({ value }: { value: AnalysisBandsSetup }) {
  const ranges = rangesOf(value.fuzzy.map(f => f.min))
  const fixed = ({ band, label, hint }: typeof BELOW_FUZZY[number]) => ({ label, hint, weight: value[band] })
  const rows = [
    ...ABOVE_FUZZY.map(fixed),
    ...ranges.map((range, i) => ({ label: fuzzyBandLabel(range), weight: value.fuzzy[i].weight_pct, hint: undefined })),
    ...BELOW_FUZZY.map(fixed),
  ]
  return (
    <div className="max-w-md overflow-hidden rounded-lg border bg-background" data-testid="analysis-bands">
      <table className="w-full text-left text-sm tabular-nums" aria-label="Default analysis bands">
        <thead className="bg-muted/60 text-xs text-muted-foreground">
          <tr>
            <th className="px-3 py-2 font-medium">Band</th>
            <th className="px-3 py-2 text-right font-medium">Weight</th>
          </tr>
        </thead>
        <tbody className="divide-y">
          {rows.map(({ label, hint, weight }) => (
            <tr key={label}>
              <th scope="row" className="px-3 py-2 font-normal">
                <span className="flex items-center gap-1.5">{label}{hint && <HelpTip text={hint} />}</span>
              </th>
              <td className="w-1/2 px-3 py-2">
                <div className="flex items-center justify-end gap-3">
                  <div aria-hidden className="h-1.5 max-w-28 flex-1 overflow-hidden rounded-full bg-muted">
                    <div className="h-full rounded-full bg-primary/70" style={{ width: `${weight}%` }} />
                  </div>
                  <span className="w-11 text-right">{weight}%</span>
                </div>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

const toDraft = (s: AnalysisBandsSetup): Draft => ({
  fixed: { repetitions: String(s.repetitions), tm_101: String(s.tm_101), tm_100: String(s.tm_100), new: String(s.new), qe: String(s.qe) },
  fuzzy: s.fuzzy.map(f => ({ start: String(f.min), weight: String(f.weight_pct) })),
})

/** The setup a draft saves, fuzzy bands highest first, or why it cannot be saved. */
function checkDraft(d: Draft): { setup: AnalysisBandsSetup } | { error: string } {
  const cuts = checkCuts(d.fuzzy.map(f => (f.start.trim() === '' ? NaN : Number(f.start))))
  if ('error' in cuts) return cuts
  const weights = [...Object.values(d.fixed), ...d.fuzzy.map(f => f.weight)].map(parseWeight)
  if (weights.some(w => w === null)) return { error: 'A weight must be a whole number from 0 to 100.' }
  const fixed = Object.fromEntries(Object.entries(d.fixed).map(([k, v]) => [k, parseWeight(v)!])) as Record<FixedBand, number>
  const fuzzy = d.fuzzy
    .map(f => ({ min: Number(f.start), weight_pct: parseWeight(f.weight)! }))
    .sort((a, b) => b.min - a.min)
  return { setup: { ...fixed, fuzzy } }
}

export function AnalysisBandsList({ value, onChange, onEdit, disabled = false, testId = 'analysis-bands' }: {
  /** The saved bands and weights. */
  value: AnalysisBandsSetup
  /** Gets a committed, valid setup, fuzzy bands highest first, that differs from value. */
  onChange?: (setup: AnalysisBandsSetup) => void
  /** Gets every edit as it is typed: the valid setup, or null while it cannot be saved. */
  onEdit?: (setup: AnalysisBandsSetup | null) => void
  disabled?: boolean
  testId?: string
}) {
  // What the fields hold. A row never moves while focus is in the list, so
  // the next field is still its own; the rows sort when focus leaves it. A new
  // value resets them, during render, only when they hold no typing of their
  // own: a save that comes back while another field is typed keeps the typing.
  const [draft, setDraft] = useState(() => toDraft(value))
  const [shown, setShown] = useState(value)
  if (JSON.stringify(shown) !== JSON.stringify(value)) {
    setShown(value)
    const typed = checkDraft(draft)
    const unedited = 'setup' in typed && sameSetup(typed.setup, shown)
    if (unedited) setDraft(toDraft(value))
  }

  const edit = (next: Draft) => {
    setDraft(next)
    const checked = checkDraft(next)
    onEdit?.('setup' in checked ? checked.setup : null)
  }
  const commit = (next: Draft) => {
    edit(next)
    const checked = checkDraft(next)
    if (!('setup' in checked)) return
    if (onChange && !sameSetup(checked.setup, value)) onChange(checked.setup)
  }

  const checked = checkDraft(draft)
  const startsInvalid = 'error' in checkCuts(draft.fuzzy.map(f => (f.start.trim() === '' ? NaN : Number(f.start))))
  const setFixed = (band: FixedBand, text: string) => edit({ ...draft, fixed: { ...draft.fixed, [band]: text } })
  const setFuzzy = (i: number, part: 'start' | 'weight', text: string) =>
    edit({ ...draft, fuzzy: draft.fuzzy.map((f, j) => (j === i ? { ...f, [part]: text } : f)) })
  const leave = {
    onBlur: () => commit(draft),
    onKeyDown: (e: React.KeyboardEvent) => { if (e.key === 'Enter') commit(draft) },
  }
  const weightInput = (text: string, onText: (t: string) => void, label: string, id: string) => (
    <span {...leave}>
      <WeightInput value={text} onChange={onText} label={label} invalid={parseWeight(text) === null} disabled={disabled} testId={id} />
    </span>
  )
  const fixedRow = ({ band, label, hint }: { band: FixedBand; label: string; hint?: string }) => (
    <AnalysisBandRow
      key={band}
      testId={`${testId}-row-${band}`}
      band={<span className="flex items-center gap-1.5">{label}{hint && <HelpTip text={hint} />}</span>}
      weight={weightInput(draft.fixed[band], t => setFixed(band, t), `${label} weight`, `${testId}-weight-${band}`)}
    />
  )
  // Rows sort, highest band first, once focus leaves the list.
  const sortOnLeave = (e: React.FocusEvent<HTMLDivElement>) => {
    if (e.currentTarget.contains(e.relatedTarget as Node | null) || startsInvalid) return
    const sorted = [...draft.fuzzy].sort((a, b) => Number(b.start) - Number(a.start))
    if (sorted.some((f, i) => f !== draft.fuzzy[i])) setDraft({ ...draft, fuzzy: sorted })
  }
  return (
    <div className="max-w-md space-y-2" data-testid={testId} onBlur={sortOnLeave}>
      <ul className="divide-y overflow-hidden rounded-lg border bg-background [&>li]:px-3 [&>li]:py-1.5 [&>li:first-child]:bg-muted/60">
        <AnalysisBandRow
          band={<span className="text-xs font-medium text-gray-500 dark:text-gray-400">Band</span>}
          weight={<span className="w-20 text-right text-xs font-medium text-gray-500 dark:text-gray-400">Weight</span>}
        />
        {ABOVE_FUZZY.map(fixedRow)}
        <FuzzyBandRows
          starts={draft.fuzzy.map(f => f.start)}
          onStartChange={(i, text) => setFuzzy(i, 'start', text)}
          onCommit={() => commit(draft)}
          onRemove={i => commit({ ...draft, fuzzy: draft.fuzzy.filter((_, j) => j !== i) })}
          // A new band starts with the New weight: it covers matches that counted as New.
          onAdd={start => commit({ ...draft, fuzzy: [...draft.fuzzy, { start: String(start), weight: draft.fixed.new }] })}
          weight={i => weightInput(draft.fuzzy[i].weight, t => setFuzzy(i, 'weight', t), `Fuzzy band ${i + 1} weight`, `${testId}-weight-${i}`)}
          invalid={startsInvalid}
          disabled={disabled}
          testId={testId}
        />
        {BELOW_FUZZY.map(fixedRow)}
      </ul>
      {'error' in checked && <p className="text-xs text-red-500 dark:text-red-400" role="alert">{checked.error}</p>}
    </div>
  )
}

/** The fuzzy band rows of the list, as `<li>` items, and the Add row. */
function FuzzyBandRows({ starts, onStartChange, onCommit, onRemove, onAdd, weight, invalid, disabled, testId }: {
  /** What the start fields hold, in row order. */
  starts: readonly string[]
  onStartChange: (i: number, text: string) => void
  /** Leaving a start field or Enter in it. */
  onCommit: () => void
  onRemove: (i: number) => void
  /** Gets the start of a new band below the others. */
  onAdd: (start: number) => void
  /** The weight cell of row i. */
  weight: (i: number) => ReactNode
  invalid: boolean
  disabled: boolean
  testId: string
}) {
  const valid = checkCuts(starts.map(t => (t.trim() === '' ? NaN : Number(t))))
  const cuts = 'error' in valid ? null : valid.cuts
  // A row's end comes from its own start, whatever order the rows are typed in.
  const endOf = (text: string) => rangesOf(cuts ?? []).find(r => r.min === Number(text))?.max
  const add = cuts && nextCut(cuts)
  return (<>
    {starts.map((text, i) => {
      const end = endOf(text)
      return (
        <AnalysisBandRow
          key={i}
          testId={`${testId}-row`}
          band={<>
            <Input
              type="number"
              min={1}
              max={99}
              value={text}
              disabled={disabled}
              aria-label={`Fuzzy band ${i + 1} starts at`}
              aria-invalid={invalid || undefined}
              onChange={e => onStartChange(i, e.target.value)}
              onBlur={onCommit}
              onKeyDown={e => { if (e.key === 'Enter') onCommit() }}
              className="w-20 shrink-0 gap-1 px-1.5"
              inputClassName="text-right tabular-nums"
              action={<span className="text-sm text-gray-500">%</span>}
              data-testid={`${testId}-start-${i}`}
            />
            {/* The end follows from the band above; it is not typed, and
                shows once the starts can be saved. */}
            {end != null && <span className="whitespace-nowrap text-muted-foreground tabular-nums">to {end}%</span>}
          </>}
          weight={weight(i)}
          remove={
            <RowDeleteAction
              label={`Remove fuzzy band ${i + 1}`}
              tooltip="Remove"
              disabled={disabled || starts.length === 1}
              onClick={() => onRemove(i)}
              testId={`${testId}-remove-${i}`}
            />
          }
        />
      )
    })}
    <li>
      <AddItemButton
        label="Add fuzzy band"
        onClick={() => add != null && onAdd(add)}
        disabled={disabled || add == null}
        title={add == null ? `Up to ${MAX_BANDS} fuzzy bands, each starting from 1% to 99%.` : undefined}
        testId={`${testId}-add`}
      />
    </li>
  </>)
}
