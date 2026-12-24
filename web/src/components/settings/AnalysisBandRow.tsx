// One row of an analysis band list: the band (a name, or where a fuzzy band
// starts and ends), its weight, and the remove action of a fuzzy band. Every
// row keeps the weight and remove slots, so the columns line up. Used by
// AnalysisBandsList, for the organization and for a project or template.
import type { ReactNode } from 'react'
import { Input } from '@/components/ui/input'

export function AnalysisBandRow({ band, weight, remove, testId }: {
  band: ReactNode
  /** The weight cell: a WeightInput, or nothing. */
  weight?: ReactNode
  remove?: ReactNode
  testId?: string
}) {
  return (
    <li className="grid grid-cols-[minmax(0,1fr)_auto_1.75rem] items-center gap-1.5 text-sm tabular-nums" data-testid={testId}>
      <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">{band}</div>
      <div className="flex justify-end">{weight}</div>
      <div className="flex justify-end">{remove}</div>
    </li>
  )
}

/** A band's weight as typed, a whole percent from 0 to 100. */
export function WeightInput({ value, onChange, label, invalid, disabled, testId }: {
  value: string
  onChange: (text: string) => void
  label: string
  invalid?: boolean
  disabled?: boolean
  testId?: string
}) {
  return (
    <Input
      type="number"
      min={0}
      max={100}
      value={value}
      disabled={disabled}
      aria-label={label}
      aria-invalid={invalid || undefined}
      onChange={e => onChange(e.target.value)}
      className="w-20 gap-1 px-1.5"
      inputClassName="text-right tabular-nums"
      action={<span className="text-sm text-gray-500">%</span>}
      data-testid={testId}
    />
  )
}
