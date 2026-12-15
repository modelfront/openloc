// The CAT editor's confirmation before it completes the current step. It says
// what is left unapproved and offers to approve every draft first. Past the
// final step it lists what completing the workflow does; before it, it takes
// the comment for whoever works the next step (the hand-off note, shown to
// them in the editor). The final step has no next assignee, so no comment.
//
// In a vendor organization a linguist's completion is a hand-in: the vendor's
// admins and project managers deliver the task to the client. Those managers
// choose between delivering now and marking the task ready to deliver. A
// hand-in's comment stays in the vendor organization; delivering a handed-in
// task starts from it as a draft, and the client gets what is in the box.

import { useState } from 'react'
import { TriangleAlert } from 'lucide-react'
import { MAX_NOTE_LENGTH } from '@/api/analytics'
import { finalStepAutomations } from '../lib/completion-copy'
import { unapprovedSentence, unapprovedTotal, type ApproveBlocked, type UnapprovedCounts } from '../lib/step-completion'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { Alert } from '@/components/ui/alert'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { ShareCommentsChoice } from '@/components/vendor-org/ShareCommentsChoice'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'

export interface CompleteStepDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  stepName: string
  isFinalStep: boolean
  /** The job's approved segments, for the final step's list; null while unknown. */
  approvedCount: number | null
  /** What completing would leave unapproved. */
  unapproved: UnapprovedCounts
  /** The user may approve the drafts (the task takes their edits). */
  canApproveAll: boolean
  /** Segments "Approve all and complete" could not approve; null when none. */
  approveBlocked: ApproveBlocked | null
  pending: boolean
  /** Set in a vendor organization: who completes, for the hand-in choice. */
  vendor?: VendorCompletion
  /** The job, for a vendor's delivery: its internal comment threads can be
   *  shared with the client. */
  jobId?: number
  /** Called with the trimmed comment for the next assignee ('' for none),
   *  whether a vendor's manager hands the task in instead of delivering, and
   *  whether the delivery shares the vendor's internal comment threads. */
  onConfirm: (comment: string, handIn: boolean, shareComments: boolean) => void
  /** Approve every draft, then complete with the comment. */
  onApproveAll: (comment: string, handIn: boolean, shareComments: boolean) => void
}

/** A vendor organization completing a task of its client. */
export interface VendorCompletion {
  /** An admin or project manager of the vendor, who may deliver. */
  manager: boolean
  clientName: string
  /** The task was already handed in: a manager can only deliver it. */
  handedIn?: boolean
  /** The comment its linguist handed it in with, the draft of the delivery's. */
  handInNote?: string
}

export type VendorDelivery = 'deliver' | 'hand_in'

/** A vendor's manager on a task already handed in: completing it is
 *  delivering it, and every label says Deliver. */
export function deliversOnly(vendor: VendorCompletion | undefined): boolean {
  return !!vendor?.manager && !!vendor.handedIn
}

/** Whether completing hands the task in: a vendor's linguist always does, its
 *  manager when they choose to and the task is not handed in already. */
export function vendorHandsIn(vendor: VendorCompletion | undefined, delivery: VendorDelivery): boolean {
  if (!vendor) return false
  if (!vendor.manager) return true
  return !vendor.handedIn && delivery === 'hand_in'
}

/** The comment box's label and the line under it: who reads the comment. A
 *  hand-in's stays in the vendor organization, a delivery's goes to the client. */
export function handOffCopy(vendor: VendorCompletion | undefined, handIn: boolean): { label: string; hint?: string } {
  if (!vendor) return { label: 'Comment for next assignee' }
  if (handIn) {
    return {
      label: 'Comment for your organization',
      hint: `Only your organization's admins and project managers see it, not ${vendor.clientName}.`,
    }
  }
  return {
    label: `Comment for ${vendor.clientName}`,
    hint: deliversOnly(vendor) && vendor.handInNote ? "Filled in from your linguist's comment. Edit or clear it." : undefined,
  }
}

export default function CompleteStepDialog({ open, onOpenChange, ...props }: CompleteStepDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange} keepOpen={props.pending}>
      {/* Only the final step has a description; the others opt out explicitly. */}
      <DialogContent className="sm:max-w-md" {...(props.isFinalStep ? {} : { 'aria-describedby': undefined })}>
        {/* Mounted with the popup, so every opening starts from the same comment. */}
        <CompleteStepForm {...props} />
      </DialogContent>
    </Dialog>
  )
}

function CompleteStepForm({
  stepName, isFinalStep, approvedCount, unapproved, canApproveAll, approveBlocked, pending, vendor, jobId, onConfirm, onApproveAll,
}: Omit<CompleteStepDialogProps, 'open' | 'onOpenChange'>) {
  const [shareComments, setShareComments] = useState(false)
  const [comment, setComment] = useState(deliversOnly(vendor) ? vendor?.handInNote ?? '' : '')
  const [delivery, setDelivery] = useState<VendorDelivery>('deliver')
  const handIn = vendorHandsIn(vendor, delivery)
  // A vendor's delivery may share its internal comment threads; a hand-in never does.
  const delivers = !!vendor && !handIn
  const share = delivers && shareComments
  // Completing the workflow happens only on delivery.
  const final = isFinalStep && !handIn
  const note = isFinalStep ? '' : comment.trim()
  const offerApproveAll = canApproveAll && unapproved.drafts > 0
  const tone = final ? 'final' : 'success'
  return (
    <>
      <DialogHeader>
        <DialogTitle>
          {deliversOnly(vendor) ? `Deliver "${stepName}"` : isFinalStep ? 'Complete final step' : `Complete "${stepName}"`}
        </DialogTitle>
        {final && <DialogDescription>Completing this final step will:</DialogDescription>}
      </DialogHeader>

      {vendor && <VendorDeliveryNote vendor={vendor} delivery={delivery} onChange={setDelivery} />}

      {/* The final step triggers automations — list them explicitly. */}
      {final && approvedCount !== null && (
        <ul className="list-disc pl-5 space-y-1 text-sm text-gray-600 dark:text-gray-400">
          {finalStepAutomations({ approvedCount }).map(line => (
            <li key={line.key}>{line.text}</li>
          ))}
        </ul>
      )}

      {unapprovedTotal(unapproved) > 0 && (
        <Alert tone="warning" icon={<TriangleAlert />} data-testid="complete-unapproved">
          {unapprovedSentence(unapproved)}
        </Alert>
      )}

      {approveBlocked && (
        <Alert tone="error" icon={<TriangleAlert />} data-testid="complete-approve-blocked">
          The step was not completed.
          {approveBlocked.toFix.length > 0 && (
            <>
              {' '}<SegmentList numbers={approveBlocked.toFix} />{' '}
              could not be approved because of a QA error or a change made meanwhile.
              Fix {approveBlocked.toFix.length === 1 ? 'it' : 'them'}, then try again.
            </>
          )}
          {approveBlocked.held.length > 0 && (
            <>
              {' '}<SegmentList numbers={approveBlocked.held} />{' '}
              {approveBlocked.held.length === 1 ? 'is' : 'are'} being edited by someone else.
              Try again when {approveBlocked.held.length === 1 ? 'it is' : 'they are'} free.
            </>
          )}
        </Alert>
      )}

      {!isFinalStep && <HandOffComment value={comment} onChange={setComment} {...handOffCopy(vendor, handIn)} />}

      {delivers && jobId != null && (
        <ShareCommentsChoice jobIds={[jobId]} clientName={vendor.clientName} checked={shareComments} onChange={setShareComments} />
      )}

      <CompleteStepButtons
        pending={pending}
        offerApproveAll={offerApproveAll}
        tone={tone}
        completeLabel={deliversOnly(vendor) ? 'Deliver' : isFinalStep ? 'Complete final step' : 'Complete step'}
        deliver={deliversOnly(vendor)}
        onComplete={() => onConfirm(note, handIn, share)}
        onApproveAll={() => onApproveAll(note, handIn, share)}
      />
    </>
  )
}

/**
 * Where a vendor's completed task goes. A linguist reads that the vendor's
 * managers deliver it; a manager picks delivering now or keeping it ready to
 * deliver; for a task already handed in there is nothing to choose.
 */
export function VendorDeliveryNote({ vendor, delivery, onChange }: {
  vendor: VendorCompletion
  delivery: VendorDelivery
  onChange: (delivery: VendorDelivery) => void
}) {
  // The dialog's title and buttons already say Deliver.
  if (deliversOnly(vendor)) return null
  if (!vendor.manager) {
    return (
      <p className="text-sm text-gray-600 dark:text-gray-400" data-testid="complete-hand-in-note">
        Your organization's admins and project managers review it, then deliver it to {vendor.clientName}.
        You can't open it again unless they send it back.
      </p>
    )
  }
  return (
    <ChoiceToggle<VendorDelivery>
      aria-label="Delivery"
      value={delivery}
      onChange={onChange}
      fill
      data-testid="complete-delivery"
      options={[
        { value: 'deliver', label: `Deliver to ${vendor.clientName}` },
        { value: 'hand_in', label: 'Mark ready to deliver' },
      ]}
    />
  )
}

/** The comment written on completing a step: the hand-off note for whoever
 *  works the next step, or a vendor linguist's note for their own managers.
 *  `label` names the reader; `hint` is a line under the box. */
export function HandOffComment({ value, onChange, label, hint }: {
  value: string
  onChange: (value: string) => void
  label: string
  hint?: string
}) {
  return (
    <div className="space-y-2">
      <label htmlFor="complete-comment" className="text-sm font-medium text-gray-700 dark:text-gray-300">
        {label} <span className="text-gray-400 font-normal">(optional)</span>
      </label>
      <Textarea
        id="complete-comment"
        value={value}
        onChange={e => onChange(e.target.value)}
        placeholder="e.g., Pay attention to terminology in section 3…"
        rows={3}
        maxLength={MAX_NOTE_LENGTH}
        className="text-sm"
      />
      {hint && <p className="text-xs text-muted-foreground" data-testid="complete-comment-hint">{hint}</p>}
    </div>
  )
}

/** Complete step, and Approve all and complete when there are drafts to
 *  approve; `deliver` words both as delivering. */
export function CompleteStepButtons({ pending, offerApproveAll, tone, completeLabel, deliver, onComplete, onApproveAll }: {
  pending: boolean
  offerApproveAll: boolean
  tone: 'success' | 'final'
  completeLabel: string
  deliver?: boolean
  onComplete: () => void
  onApproveAll: () => void
}) {
  const busy = deliver ? 'Delivering...' : 'Completing...'
  const filled = deliver ? 'deliver' : tone
  return (
    <DialogFooter>
      <Button
        size="sm"
        variant={offerApproveAll ? 'outline' : filled}
        onClick={onComplete}
        disabled={pending}
        data-testid="complete-confirm"
      >
        {pending && !offerApproveAll ? busy : completeLabel}
      </Button>
      {offerApproveAll && (
        <Button
          size="sm"
          onClick={onApproveAll}
          disabled={pending}
          variant={filled}
          data-testid="complete-approve-all"
        >
          {pending ? busy : deliver ? 'Approve all and deliver' : 'Approve all and complete'}
        </Button>
      )}
    </DialogFooter>
  )
}

/** "Segment <b>4</b>" or "Segments <b>3, 8</b>". */
function SegmentList({ numbers }: { numbers: string[] }) {
  return <>{numbers.length === 1 ? 'Segment' : 'Segments'} <strong>{numbers.join(', ')}</strong></>
}
