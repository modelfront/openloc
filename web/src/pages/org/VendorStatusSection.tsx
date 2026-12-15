import { useState } from 'react'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { DateTimePicker } from '@/components/ui/date-picker'
import { chipTextClass } from '@/components/ui/chip'
import { FormField } from '@/components/ui/form-field'
import { Textarea } from '@/components/ui/textarea'
import { VENDOR_STATUS_PRESETS, VendorStatusChip } from '@/components/ui/chip-presets'
import type { VendorStatus, VendorStatusChange, VendorStatusValue } from '../../api'
import { formatDateTime } from '@/lib/datetime-format'
import { cn } from '@/lib/utils'
import { count } from '../../lib/plural'

/** The statuses one can set, in the order the picker lists them. */
const STATUS_ORDER: VendorStatusValue[] = ['testing', 'active', 'on_hold', 'disabled', 'archived']

/** The longest note the server takes. */
const NOTE_MAX = 500

/** Whose status the section sets: a client's vendor org, or a vendor's member. */
export type StatusScope = 'vendor' | 'member'

/** Where the open tasks of a vendor org or a member go when access ends. */
const TASKS_GO_TO: Record<StatusScope, string> = { vendor: 'back to you', member: 'back to the queue' }

/** What a status means, in a line under the picker; Active needs none. */
function statusHint(status: VendorStatusValue, scope: StatusScope): string | null {
  switch (status) {
    case 'testing': return 'Gets tasks during a trial period.'
    case 'active': return null
    case 'on_hold': return 'Gets no new tasks and keeps the ones it has.'
    case 'disabled': return `Can't sign in. Open tasks go ${TASKS_GO_TO[scope]}.`
    case 'archived': return scope === 'vendor'
      ? `Can't sign in. Open tasks go back to you. Hidden from the Vendors list.`
      : `Can't sign in. Open tasks go back to the queue.`
  }
}

const endsAccess = (s: VendorStatusValue) => s === 'disabled' || s === 'archived'

/** A status as a picker option, in its chip's colour and icon. */
function StatusOption({ status }: { status: VendorStatusValue }) {
  const { label, color, Icon } = VENDOR_STATUS_PRESETS[status]
  return (
    <span className={cn('inline-flex items-center gap-1', chipTextClass(color))}>
      <Icon className="size-3.5 shrink-0" aria-hidden="true" />
      {label}
    </span>
  )
}

/** What a status change did, as the server answers it. */
export interface StatusChangeResult {
  returned_tasks: number
  cleared_defaults?: number
}

/**
 * The status being edited on a vendor's or vendor member's page, saved by
 * the page's own Save. Picking another status starts its note and time
 * afresh; only On hold and Disabled take a note.
 */
export function useVendorStatusDraft(current: VendorStatus) {
  const [status, setStatus] = useState<VendorStatusValue>(current.status)
  const [note, setNote] = useState(current.note ?? '')
  const [until, setUntil] = useState<string | null>(current.on_hold_until)
  const pick = (next: VendorStatusValue) => {
    setStatus(next)
    setNote(next === current.status ? (current.note ?? '') : '')
    setUntil(next === current.status ? current.on_hold_until : null)
  }
  // A note says why a vendor is on hold or disabled; the other statuses need none.
  const takesNote = status === 'on_hold' || status === 'disabled'
  const trimmed = takesNote ? note.trim() : ''
  const onHold = status === 'on_hold'
  // A note stored with a status that takes none (the API allows it) is kept
  // until the status changes; it is never a change by itself.
  const changed = status !== current.status || (takesNote && trimmed !== (current.note ?? ''))
    || (onHold && until !== current.on_hold_until)
  return {
    current, status, note, until, pick, setNote, setUntil, takesNote, changed,
    /** The change turns access off now: the page asks to confirm first. */
    losesAccess: changed && endsAccess(status) && !endsAccess(current.status),
    change: (): VendorStatusChange => ({ status, note: trimmed || null, ...(onHold ? { on_hold_until: until } : {}) }),
  }
}

export type VendorStatusDraft = ReturnType<typeof useVendorStatusDraft>

/** The toast and confirm lines for a status change, in the page's words. */
export const statusCopy = {
  saved: (who: string, d: VendorStatusDraft, scope: StatusScope, r: StatusChangeResult) => [
    `${who} is now ${VENDOR_STATUS_PRESETS[d.status].label.toLowerCase()}.`,
    r.returned_tasks > 0 && `${count(r.returned_tasks, 'open task')} went ${TASKS_GO_TO[scope]}.`,
    (r.cleared_defaults ?? 0) > 0 && `${count(r.cleared_defaults ?? 0, 'workflow step')} no longer default to it.`,
  ].filter(Boolean).join(' '),
  confirmTitle: (who: string, d: VendorStatusDraft) => `${d.status === 'archived' ? 'Archive' : 'Disable'} ${who}?`,
  confirm: (who: string, scope: StatusScope) =>
    `${who} loses access now, and the open tasks go ${TASKS_GO_TO[scope]} with nobody on them. Nothing is deleted: set the status back to Testing or Active to give access back.`,
}

/**
 * The Status part of a vendor's page (set by its client) or of a vendor
 * member's page (set by the vendor's admins): the current status, then a
 * picker, each status in its chip's colour with a line on what it means, a
 * Disable at time for On hold and an optional note for On hold and Disabled. The
 * page's Save sends it (useVendorStatusDraft); `scope` says where open
 * tasks go when access ends.
 */
export function VendorStatusSection({ draft, scope, canChange, lockedReason, testId = 'vendor-status' }: {
  draft: VendorStatusDraft
  scope: StatusScope
  canChange: boolean
  /** Why the status cannot change, under the current status. */
  lockedReason?: string
  testId?: string
}) {
  const { current } = draft
  return (
    <SettingsCard title="Status">
      <div className="flex flex-wrap items-center gap-2 text-xs text-gray-500 dark:text-gray-400" data-testid={`${testId}-current`}>
        <VendorStatusChip status={current.status} />
        {current.status === 'on_hold' && current.on_hold_until && <span>disabled at {formatDateTime(current.on_hold_until)}</span>}
        {current.note && <span className="min-w-0 break-words">· {current.note}</span>}
      </div>
      {!canChange ? (
        lockedReason && <p className="mt-2 text-xs text-gray-500 dark:text-gray-400" data-testid={`${testId}-locked`}>{lockedReason}</p>
      ) : (
        <div className="mt-3 space-y-3">
          <FormField label="New status">
            <ChoiceToggle
              aria-label="New status"
              value={draft.status}
              onChange={draft.pick}
              options={STATUS_ORDER.map(v => ({ value: v, label: <StatusOption status={v} /> }))}
              size="sm"
              fill
              data-testid={`${testId}-picker`}
            />
            {statusHint(draft.status, scope) && (
              <p className="mt-1.5 text-xs text-gray-500 dark:text-gray-400" data-testid={`${testId}-hint`}>{statusHint(draft.status, scope)}</p>
            )}
          </FormField>
          {draft.status === 'on_hold' && (
            <FormField label="Disable at (optional)">
              <DateTimePicker
                value={draft.until ? new Date(draft.until) : null}
                onChange={d => draft.setUntil(d ? d.toISOString() : null)}
                disablePast
                placeholder="Stays on hold"
                data-testid={`${testId}-until`}
              />
            </FormField>
          )}
          {draft.takesNote && (
            <FormField label="Note (optional)">
              <Textarea
                value={draft.note}
                onChange={e => draft.setNote(e.target.value)}
                maxLength={NOTE_MAX}
                rows={2}
                data-testid={`${testId}-note`}
              />
            </FormField>
          )}
        </div>
      )}
    </SettingsCard>
  )
}
