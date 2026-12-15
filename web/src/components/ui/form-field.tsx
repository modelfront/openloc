import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'
import { Hint, hintedTextClass } from '@/components/ui/tooltip'

/**
 * `caps` is the small upper-case micro-label used inside dense panels — the
 * spell-fix block, where four of them stack in a popover and the normal label
 * would out-shout the text it describes.
 */
const LABEL_VARIANTS = {
  default: 'text-xs text-gray-500 dark:text-gray-400 mb-1',
  caps: 'text-[11px] uppercase tracking-wide text-gray-400 dark:text-gray-500 mb-0.5',
} as const

/**
 * An empty line the height of a field's label, so a control beside a row of
 * FormFields (a form's buttons) lines up with their inputs, not their labels.
 */
export function FormFieldLabelSpacer() {
  return <span aria-hidden className={cn('invisible block', LABEL_VARIANTS.default)}>&nbsp;</span>
}

interface FormFieldProps {
  label: string
  error?: string
  required?: boolean
  children: ReactNode
  className?: string
  labelVariant?: keyof typeof LABEL_VARIANTS
  /** A small action at the right end of the label row, e.g. a `TextLink`
   *  "Select all". */
  action?: ReactNode
  /** A short hint under the control: one sentence on how to fill it. */
  description?: ReactNode
  /** What the field means, on hover of its label, which then has a dotted
   *  underline: for a term the label alone does not explain. */
  hint?: string
}

/**
 * Form field wrapper with label and inline error message.
 * Shows red border indicator + error text when error is present.
 */
export function FormField({ label, error, required, children, className = '', labelVariant = 'default', action, description, hint }: FormFieldProps) {
  const labelEl = (
    <label className={cn('block', LABEL_VARIANTS[labelVariant])}>
      {hint ? (
        <Hint label={hint}>
          <span tabIndex={0} className={hintedTextClass}>{label}</span>
        </Hint>
      ) : label}
      {required && <span className="text-red-500 ml-0.5">*</span>}
    </label>
  )
  return (
    <div className={className}>
      {action ? (
        <div className="flex items-baseline justify-between gap-2">
          {labelEl}
          <span className="mb-1 text-xs">{action}</span>
        </div>
      ) : labelEl}
      <div className={error ? '[&>*]:border-red-400 [&>*]:dark:border-red-600' : ''}>
        {children}
      </div>
      {description && <p className="mt-1 text-xs text-muted-foreground">{description}</p>}
      {error && (
        <p className="text-xs text-red-500 dark:text-red-400 mt-1">{error}</p>
      )}
    </div>
  )
}
