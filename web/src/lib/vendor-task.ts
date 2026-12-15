import type { ChipColor } from '@/components/ui/chip'

/** A vendor task's status as shown to the vendor, with its chip colour. A
 *  completed task is delivered to the client. */
export const VENDOR_TASK_STATUS: Record<string, { label: string; color: ChipColor }> = {
  pending: { label: 'Not started', color: 'grey' },
  in_progress: { label: 'In progress', color: 'blue' },
  completed: { label: 'Delivered', color: 'green' },
  rejected: { label: 'Sent back', color: 'red' },
}

/** The most tasks one vendor task request names, as the server checks. */
export const VENDOR_TASKS_PER_REQUEST = 200

/** A task handed in by its linguist, waiting for the vendor to deliver it. */
export const READY_TO_DELIVER = { label: 'Ready to deliver', color: 'yellow' as ChipColor }

/** A task a later step sent back to the vendor, until it is delivered again. */
export const SENT_BACK = { label: 'Sent back', color: 'red' as ChipColor }

/** The status chip of a vendor task; readyAt is set while it is handed in,
 *  returnedAt from when a later step sent it back until it is delivered. */
export const vendorTaskStatus = (status: string, readyAt?: string | null, returnedAt?: string | null) => {
  if (status === 'in_progress' && readyAt) return READY_TO_DELIVER
  if (status === 'in_progress' && returnedAt) return SENT_BACK
  return VENDOR_TASK_STATUS[status] ?? { label: 'Unknown', color: 'grey' as ChipColor }
}

/** What the Assign dialog needs of a task that was sent back. */
export interface VendorReturn {
  /** The member who had the task; null when nobody or unknown. */
  from: number | null
  /** Why it was sent back, as the vendor's managers were told; null for none. */
  reason: string | null
  /** The comment its member reads: what was passed on, or what one of the
   *  vendor's own people wrote sending it back; null for none. */
  note: string | null
}

/** A vendor task's two dates: the client's deadline and the vendor's own due
 *  date (only its admins and project managers get the second). */
export interface VendorDueDates {
  deadline: string | null
  vendor_deadline?: string | null
}

/** The date a vendor's people work to: the vendor's own, else the client's. */
export const vendorDue = (t: VendorDueDates) => t.vendor_deadline ?? t.deadline

/** The earliest client deadline among tasks, the latest due date the vendor
 *  may give them all; null when none has one. */
export const latestAllowedDue = (tasks: VendorDueDates[]) => {
  const times = tasks.flatMap(t => (t.deadline ? [new Date(t.deadline).getTime()] : []))
  return times.length > 0 ? new Date(Math.min(...times)).toISOString() : null
}

/** The vendor due date the tasks share, or null when they differ or have none. */
export const sharedVendorDue = (tasks: VendorDueDates[]) => {
  const first = tasks[0]?.vendor_deadline ?? null
  return tasks.every(t => (t.vendor_deadline ?? null) === first) ? first : null
}
