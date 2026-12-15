// The vendor's own due date for its tasks: the date its people work to. It
// may not be later than the client's deadline of any of the tasks; the server
// checks the same rule.

import { formatDateTime } from '@/lib/datetime-format'
import { latestAllowedDue, type VendorDueDates } from '@/lib/vendor-task'
import { DeadlinePicker } from '@/components/ui/deadline-picker'
import { FormField } from '@/components/ui/form-field'

/** Why value cannot be the tasks' due date, or undefined when it can. */
export function dueDateError(tasks: VendorDueDates[], value: string | null): string | undefined {
  const latest = latestAllowedDue(tasks)
  if (value == null || latest == null || new Date(value) <= new Date(latest)) return undefined
  return `After the client's deadline (${formatDateTime(latest)}). Pick that date or an earlier one.`
}

/** What the client asks of the tasks, for a dialog's description. */
export function clientDeadlineNote(tasks: VendorDueDates[]): string {
  const latest = latestAllowedDue(tasks)
  if (latest == null) return 'Any date is allowed.'
  return `Latest allowed: ${formatDateTime(latest)}.`
}

export function VendorDueDateField({ tasks, value, onChange }: {
  tasks: VendorDueDates[]
  value: string | null
  onChange: (value: string | null) => void
}) {
  return (
    <FormField label="Due date" error={dueDateError(tasks, value)}>
      <DeadlinePicker
        variant="field"
        value={value}
        onChange={onChange}
        aria-label="Due date"
        className="w-full"
        data-testid="vendor-due-date"
      />
    </FormField>
  )
}
