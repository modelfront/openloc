import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

/**
 * One option of a vertical radio list: a bordered row with the radio, a label
 * and a quiet hint line under it; the checked row is outlined in the primary
 * colour. Put the rows in a `role="radiogroup"` with an `aria-label`, all with
 * the same `name`. For a choice whose options need a sentence each; a short
 * choice of a few words is a `ChoiceToggle`.
 */
export function RadioOption<V extends string>({
  name, value, current, onChange, label, hint, disabled, 'data-testid': testId,
}: {
  name: string
  value: V
  current: V | null
  onChange: (value: V) => void
  label: ReactNode
  hint?: ReactNode
  disabled?: boolean
  'data-testid'?: string
}) {
  const checked = current === value
  return (
    <label
      className={cn(
        'flex items-start gap-2 rounded border px-3 py-2',
        checked ? 'border-primary bg-primary/10' : 'border-gray-200 dark:border-gray-700',
        disabled ? 'opacity-50 cursor-not-allowed' : 'cursor-pointer',
      )}
      data-testid={testId}
    >
      <input
        type="radio" name={name} value={value}
        checked={checked} disabled={disabled}
        onChange={() => onChange(value)}
        className="mt-0.5 accent-primary"
      />
      <span>
        <span className="block text-sm">{label}</span>
        {hint && <span className="block text-xs text-gray-500 dark:text-gray-400">{hint}</span>}
      </span>
    </label>
  )
}
