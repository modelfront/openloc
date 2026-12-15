import type { FormEvent, KeyboardEvent, ReactNode } from 'react'
import { Button, MISSING_REQUIRED_REASON } from '@/components/ui/button'
import { controlHeightClass } from '@/components/ui/control-box'
import { FormFieldLabelSpacer } from '@/components/ui/form-field'
import { cn } from '@/lib/utils'

/**
 * The short create form a list page opens under its header (New QA profile,
 * New customer): its FormFields in one row, then Create and Cancel.
 * Fields line up at the top, so the error under one never moves the others,
 * and the buttons line up with the inputs. On one row (from `md` up) the
 * fields may shrink below their inputs' natural width, so the buttons stay in
 * the card; on a phone each field takes its own line. Escape cancels, as in
 * every inline edit.
 */
export function InlineCreateForm({ onSubmit, onCancel, submitting, valid, children }: {
  onSubmit: (e: FormEvent<HTMLFormElement>) => void
  /** Hides the form; the page resets its fields. */
  onCancel: () => void
  submitting: boolean
  /** False while a required field is empty: Create stays disabled. */
  valid: boolean
  children: ReactNode
}) {
  const onKeyDown = (e: KeyboardEvent<HTMLFormElement>) => {
    if (e.key === 'Escape') { e.preventDefault(); onCancel() }
  }
  return (
    <form
      onSubmit={onSubmit}
      onKeyDown={onKeyDown}
      className="mb-6 p-4 bg-card rounded-lg border border-gray-200 dark:border-gray-800 flex max-md:flex-wrap gap-3 items-start md:*:min-w-0"
    >
      {children}
      <div className="shrink-0">
        <FormFieldLabelSpacer />
        <div className={cn('flex items-center gap-2', controlHeightClass)}>
          <Button type="submit" size="sm" disabled={submitting || !valid} disabledReason={valid ? undefined : MISSING_REQUIRED_REASON}>
            {submitting ? 'Creating...' : 'Create'}
          </Button>
          <Button type="button" variant="ghost" size="sm" onClick={onCancel}>Cancel</Button>
        </div>
      </div>
    </form>
  )
}
