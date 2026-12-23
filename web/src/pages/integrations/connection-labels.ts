import type { Connection, ConnectionRun, ConnectionRunKind, ConnectionRunStatus } from '@/api'
import type { ChipColor } from '@/components/ui/chip'
import type { ComboboxOption } from '@/components/ui/combobox'

/** The sync schedules offered, in minutes. 0 syncs only when someone presses Sync now. */
export const SYNC_INTERVAL_PRESETS = [0, 15, 60, 360, 1440] as const

const HOUR = 60
const DAY = 24 * HOUR

function every(n: number, unit: string): string {
  return n === 1 ? `Every ${unit}` : `Every ${n} ${unit}s`
}

/** "Every hour", "Every 6 hours", "Every 30 minutes"; 0 is "Only when I press Sync now". */
export function syncIntervalLabel(minutes: number): string {
  if (minutes === 0) return 'Only when I press Sync now'
  if (minutes % DAY === 0) return every(minutes / DAY, 'day')
  if (minutes % HOUR === 0) return every(minutes / HOUR, 'hour')
  return every(minutes, 'minute')
}

/** The schedule as a status line: "Syncs every hour", "Syncs on request". */
export function syncScheduleText(minutes: number): string {
  if (minutes === 0) return 'Syncs on request'
  const label = syncIntervalLabel(minutes)
  return `Syncs ${label.charAt(0).toLowerCase()}${label.slice(1)}`
}

/** The presets, plus a saved schedule that is not one of them (set through the API). */
export function syncIntervalOptions(current?: number): ComboboxOption[] {
  const values: number[] = [...SYNC_INTERVAL_PRESETS]
  if (current !== undefined && !values.includes(current)) values.push(current)
  return values.sort((a, b) => a - b).map(v => ({ value: String(v), label: syncIntervalLabel(v) }))
}

export interface StatusChip {
  label: string
  color: ChipColor
}

/**
 * A repo's or source's state. A removed integration wins over a failed sync:
 * every sync fails while it is gone, and the fix is to add it again.
 */
export function connectionStatus(c: Pick<Connection, 'available' | 'last_error' | 'sign_in_lost'>): StatusChip {
  if (!c.available) return { label: 'Integration removed', color: 'grey' }
  if (c.sign_in_lost) return { label: 'Sign-in lost', color: 'red' }
  if (c.last_error) return { label: 'Last sync failed', color: 'red' }
  return { label: 'Active', color: 'green' }
}

export const RUN_KIND_LABELS: Record<ConnectionRunKind, string> = {
  sync: 'Sync',
  deliver: 'Delivery',
}

const RUN_STATUS: Record<ConnectionRunStatus, StatusChip> = {
  running: { label: 'Running', color: 'blue' },
  succeeded: { label: 'Succeeded', color: 'green' },
  no_changes: { label: 'No changes', color: 'grey' },
  failed: { label: 'Failed', color: 'red' },
}

export function runStatusChip(status: ConnectionRunStatus): StatusChip {
  return RUN_STATUS[status] ?? { label: 'Unknown', color: 'grey' }
}

/** A sync in numbers: "3 changed of 10 · 2 skipped". */
export function syncRunSummary(run: Pick<ConnectionRun, 'items_changed' | 'items_seen' | 'skipped'>): string {
  const counts = `${run.items_changed} changed of ${run.items_seen}`
  const skipped = run.skipped?.length ?? 0
  return skipped > 0 ? `${counts} · ${skipped} skipped` : counts
}

/** A content version (a commit or blob hash) cut to a readable length. */
export function shortVersion(version: string): string {
  return version.slice(0, 12)
}
