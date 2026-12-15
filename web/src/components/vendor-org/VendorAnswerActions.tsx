// A vendor's admins and project managers answer the tasks their client sends:
// Accept, Decline (with a reason; the tasks go back to the client) or Propose
// deadline (the client approves or rejects it). One or many tasks at once,
// all or nothing. The Tasks page and the vendor's project page share these
// buttons.

import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'

import { acceptVendorTasks, declineVendorTasks, MAX_NOTE_LENGTH, proposeVendorDeadline } from '@/api'
import { count } from '@/lib/plural'
import { queryKeys } from '@/lib/query-keys'
import { mapChunks } from '@/lib/segment-bulk'
import { VENDOR_TASKS_PER_REQUEST } from '@/lib/vendor-task'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { Button } from '@/components/ui/button'
import { DeadlinePicker } from '@/components/ui/deadline-picker'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { isComposingKey } from '@/lib/ime'

/** The most a decline's reason holds, as the server checks. */
const MAX_REASON_LENGTH = Math.min(2000, MAX_NOTE_LENGTH)

/** Answers ids in parts the server takes, one after another, and adds up
 *  how many were answered. */
async function answerInParts(ids: number[], answer: (part: number[]) => Promise<{ answered: number }>) {
  const parts = await mapChunks(ids, answer, VENDOR_TASKS_PER_REQUEST)
  return { answered: parts.reduce((n, r) => n + r.answered, 0) }
}

interface Props {
  /** The tasks to answer; every one must wait for the vendor's answer. */
  taskIds: number[]
  /** Runs after an answer went through, to clear a selection. */
  onDone?: () => void
  /** Prefix of the buttons' test ids. */
  testIdPrefix: string
}

export function VendorAnswerActions({ taskIds, onDone, testIdPrefix }: Props) {
  const queryClient = useQueryClient()
  const [dialog, setDialog] = useState<'decline' | 'propose' | null>(null)
  const done = () => {
    setDialog(null)
    onDone?.()
  }
  // A selection of more than one request's worth may fail after an earlier
  // part landed: refresh after a failure too.
  const refresh = () => queryClient.invalidateQueries({ queryKey: queryKeys.vendorWork.all })
  const accept = useMutationWithToast({
    mutationFn: (ids: number[]) => answerInParts(ids, acceptVendorTasks),
    successMessage: r => `Accepted ${count(r.answered, 'task')}.`,
    errorMessage: 'Could not accept',
    invalidateKeys: [queryKeys.vendorWork.all],
    onSuccess: done,
    onError: refresh,
  })
  const decline = useMutationWithToast({
    mutationFn: ({ ids, reason }: { ids: number[]; reason: string }) => answerInParts(ids, part => declineVendorTasks(part, reason)),
    successMessage: r => `Declined ${count(r.answered, 'task')}. The client has them back.`,
    errorMessage: 'Could not decline',
    invalidateKeys: [queryKeys.vendorWork.all],
    onSuccess: done,
    onError: refresh,
  })
  const propose = useMutationWithToast({
    mutationFn: ({ ids, deadline }: { ids: number[]; deadline: string }) => answerInParts(ids, part => proposeVendorDeadline(part, deadline)),
    successMessage: r => `Proposed a new deadline for ${count(r.answered, 'task')}. The client decides.`,
    errorMessage: 'Could not propose the deadline',
    invalidateKeys: [queryKeys.vendorWork.all],
    onSuccess: done,
    onError: refresh,
  })
  const busy = accept.isPending || decline.isPending || propose.isPending

  return (
    <>
      <Button variant="outline" size="xs" disabled={busy} onClick={() => accept.mutate(taskIds)} data-testid={`${testIdPrefix}-accept`}>
        Accept
      </Button>
      <Button variant="outline" size="xs" disabled={busy} onClick={() => setDialog('propose')} data-testid={`${testIdPrefix}-propose`}>
        Propose deadline
      </Button>
      <Button variant="outline" size="xs" disabled={busy} onClick={() => setDialog('decline')} data-testid={`${testIdPrefix}-decline`}>
        Decline
      </Button>
      <DeclineDialog
        open={dialog === 'decline'}
        taskCount={taskIds.length}
        pending={decline.isPending}
        onCancel={() => setDialog(null)}
        onDecline={reason => decline.mutate({ ids: taskIds, reason })}
      />
      <ProposeDialog
        open={dialog === 'propose'}
        taskCount={taskIds.length}
        pending={propose.isPending}
        onCancel={() => setDialog(null)}
        onPropose={deadline => propose.mutate({ ids: taskIds, deadline })}
      />
    </>
  )
}

function DeclineDialog({ open, taskCount, pending, onCancel, onDecline }: {
  open: boolean
  taskCount: number
  pending: boolean
  onCancel: () => void
  onDecline: (reason: string) => void
}) {
  const [reason, setReason] = useState('')
  const ready = reason.trim() !== ''
  return (
    <Dialog open={open} onOpenChange={o => { if (!o) { onCancel(); setReason('') } }} keepOpen={pending}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Decline {count(taskCount, 'task')}</DialogTitle>
          <DialogDescription>The tasks go back to your client, who sees your reason.</DialogDescription>
        </DialogHeader>
        <FormField label="Reason" required>
          <Input
            value={reason}
            onChange={e => setReason(e.target.value)}
            onKeyDown={e => { if (e.key === 'Enter' && !isComposingKey(e) && ready && !pending) onDecline(reason.trim()) }}
            maxLength={MAX_REASON_LENGTH}
            data-testid="vendor-decline-reason"
          />
        </FormField>
        <DialogFooter>
          <Button variant="outline" size="sm" onClick={onCancel} disabled={pending}>Cancel</Button>
          <Button
            size="sm"
            variant="destructive"
            disabled={!ready || pending}
            disabledReason={!ready ? 'Write a reason first.' : undefined}
            loading={pending}
            onClick={() => onDecline(reason.trim())}
            data-testid="vendor-decline-confirm"
          >
            Decline
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function ProposeDialog({ open, taskCount, pending, onCancel, onPropose }: {
  open: boolean
  taskCount: number
  pending: boolean
  onCancel: () => void
  onPropose: (deadline: string) => void
}) {
  const [deadline, setDeadline] = useState<string | null>(null)
  // Checked when picked: a render must not read the clock.
  const [future, setFuture] = useState(false)
  const pick = (value: string | null) => {
    setDeadline(value)
    setFuture(value != null && new Date(value).getTime() > Date.now())
  }
  return (
    <Dialog open={open} onOpenChange={o => { if (!o) { onCancel(); pick(null) } }} keepOpen={pending}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>Propose a deadline for {count(taskCount, 'task')}</DialogTitle>
          <DialogDescription>
            Your client approves or rejects it. Until then, nobody can work on the tasks.
          </DialogDescription>
        </DialogHeader>
        <FormField label="Deadline" required>
          <DeadlinePicker
            variant="field"
            value={deadline}
            onChange={pick}
            aria-label="Proposed deadline"
            data-testid="vendor-propose-deadline"
          />
        </FormField>
        <DialogFooter>
          <Button variant="outline" size="sm" onClick={onCancel} disabled={pending}>Cancel</Button>
          <Button
            size="sm"
            disabled={!future || pending}
            disabledReason={!future ? 'Pick a deadline in the future first.' : undefined}
            loading={pending}
            onClick={() => deadline && onPropose(deadline)}
            data-testid="vendor-propose-confirm"
          >
            Propose
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
