// A vendor's manager assigns one or several of its tasks to a member, or puts
// them back in the queue. The server lists the vendor's enabled members, best
// match for the tasks first, each with whether they may take every task: the
// task's language pair (admins and
// project managers need none), and the steps and domains both the client
// allows the vendor and the vendor allows the member. Under each name: how
// they fit the tasks ("en→de match · 1 active job"), or, greyed out, why they
// may not take them. The server checks the same rule. The vendor's own
// due date goes in the same write, only when it was changed here. A task a
// later step sent back is passed on: the member who had it is picked, and
// the manager writes the comment that member reads. The box starts from the
// comment the task already has, else from the reason the vendor was given; a
// box that starts empty and stays untouched sends nothing, so each task
// keeps its own.

import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'

import { assignVendorTasks, listAssignCandidates, type VendorAnswerFields } from '../../api'
import { candidateLine } from '../../lib/assign-candidate'
import { queryKeys } from '../../lib/query-keys'
import { roleLabel } from '../../lib/roles'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { Button } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Textarea } from '@/components/ui/textarea'
import { MAX_NOTE_LENGTH } from '../../api/analytics'
import { FormField } from '@/components/ui/form-field'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { sharedVendorDue, type VendorDueDates, type VendorReturn } from '../../lib/vendor-task'
import { clientDeadlineNote, dueDateError, VendorDueDateField } from './VendorDueDateField'

/** A task the dialog acts on: its id, who has it and its two dates. */
export interface VendorTaskRef extends VendorDueDates {
  id: number
  assigned_to: number | null
  /** Waiting: the vendor has not answered yet, and Assign accepts it. */
  vendor_answer?: VendorAnswerFields['vendor_answer']
  /** Set on a task a later step sent back. */
  returned?: VendorReturn
}

/** The one value the tasks share, or null when they differ or have none. */
function shared<T>(values: (T | null)[]): T | null {
  return values.every(v => v === values[0]) ? values[0] ?? null : null
}

interface Props {
  /** The tasks to assign; null closes the dialog. */
  tasks: VendorTaskRef[] | null
  onClose: () => void
}

export function AssignDialog({ tasks, onClose }: Props) {
  const assign = useMutationWithToast({
    mutationFn: ({ ids, userId, dueDate, note }: { ids: number[]; userId: number | null; dueDate?: string | null; note?: string }) =>
      assignVendorTasks(ids, userId, dueDate, note),
    successMessage: (_, v) => (v.userId == null ? 'Back in the queue' : v.ids.length === 1 ? 'Task assigned' : `${v.ids.length} tasks assigned`),
    errorMessage: 'Could not assign',
    invalidateKeys: [queryKeys.vendorWork.all],
    onSuccess: onClose,
  })
  const open = tasks != null && tasks.length > 0
  return (
    <Dialog open={open} onOpenChange={o => !o && onClose()} keepOpen={assign.isPending}>
      <DialogContent className="sm:max-w-md">
        {open && (
          <AssignForm
            tasks={tasks}
            pending={assign.isPending}
            onCancel={onClose}
            onAssign={(userId, dueDate, note) => assign.mutate({ ids: tasks.map(t => t.id), userId, dueDate, note })}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

function AssignForm({ tasks, pending, onCancel, onAssign }: {
  tasks: VendorTaskRef[]
  pending: boolean
  onCancel: () => void
  /** dueDate is undefined when the field was not changed: the tasks keep
   *  their dates. note is the comment passed on with tasks that were sent
   *  back; undefined when none of the tasks was. */
  onAssign: (userId: number | null, dueDate?: string | null, note?: string) => void
}) {
  const taskIds = tasks.map(t => t.id)
  const assigneeId = tasks.length === 1 ? tasks[0].assigned_to : null
  // Tasks a later step sent back: the member who had them is picked, and the
  // comment for them starts from the one the tasks already carry, else from
  // the reason the vendor was given.
  const returns = tasks.flatMap(t => (t.returned ? [t.returned] : []))
  const passingOn = returns.length > 0
  const [draft] = useState(() => shared(returns.map(r => r.note)) ?? shared(returns.map(r => r.reason)) ?? '')
  const [note, setNote] = useState(draft)
  // An empty box nobody typed in says nothing about the tasks' comments.
  const noteArg = passingOn && (draft !== '' || note !== draft) ? note.trim() : undefined
  const returnedFrom = passingOn && returns.length === tasks.length ? shared(returns.map(r => r.from)) : null
  const { data: candidates } = useQuery({
    queryKey: queryKeys.vendorWork.candidates(taskIds),
    queryFn: () => listAssignCandidates(taskIds),
  })
  // The member who had the tasks is offered only while they can take them
  // again; whoever holds the task now stays picked whatever their limits.
  const [chosen, setChosen] = useState<string | null>(null)
  const takesBack = returnedFrom != null && (candidates ?? []).some(c => c.id === returnedFrom && c.qualified)
  const picked = chosen ?? String(assigneeId ?? (takesBack ? returnedFrom : null) ?? '')
  const startDue = sharedVendorDue(tasks)
  const [due, setDue] = useState(startDue)
  const dueChanged = due !== startDue
  const dueBad = dueDateError(tasks, due) != null
  const dueArg = dueChanged ? due : undefined
  const several = tasks.length > 1
  // Assigning a task the vendor has not answered yet accepts it too.
  const verb = tasks.some(t => t.vendor_answer === 'waiting') ? 'Accept and assign'
    : returns.length === tasks.length ? 'Pass on' : 'Assign'
  return (
    <>
      <DialogHeader>
        <DialogTitle>{several ? `${verb} ${taskIds.length} tasks` : `${verb} task`}</DialogTitle>
        <DialogDescription>
          Assign {several ? 'them' : 'the task'} to one of your people. They see {several ? 'them' : 'it'} on their Tasks page and open {several ? 'them' : 'it'} in the editor. {clientDeadlineNote(tasks)}
        </DialogDescription>
      </DialogHeader>
      <FormField label="Assign to">
        <Combobox
          value={picked}
          onChange={setChosen}
          options={(candidates ?? []).map(c => ({
            value: String(c.id),
            label: c.name,
            chip: roleLabel(c.role),
            description: candidateLine(c),
            // The person already on the task stays: nothing changes for them.
            disabled: !c.qualified && c.id !== assigneeId,
            keywords: c.email,
          }))}
          placeholder="Choose a person…"
          emptyText="Nobody in your organization can take these tasks."
          className="w-full"
          aria-label="Assign to"
          data-testid="assign-person"
        />
      </FormField>
      {passingOn && (
        <FormField label="Comment for the person you choose">
          <Textarea
            aria-label="Comment for the person you choose"
            value={note}
            onChange={e => setNote(e.target.value)}
            placeholder="Why the task came back and what to change (optional)"
            rows={3}
            maxLength={MAX_NOTE_LENGTH}
            className="text-sm"
            data-testid="assign-note"
          />
          <p className="mt-1 text-xs text-muted-foreground" data-testid="assign-note-hint">
            They read only this comment, not the reason your organization was given. Edit it or clear it.
          </p>
        </FormField>
      )}
      <VendorDueDateField tasks={tasks} value={due} onChange={setDue} />
      <DialogFooter>
        {(several || assigneeId != null) && (
          <Button variant="ghost" onClick={() => onAssign(null, dueArg)} disabled={pending || dueBad} data-testid="assign-to-queue" className="mr-auto">
            Back to the queue
          </Button>
        )}
        <Button variant="ghost" onClick={onCancel} disabled={pending}>Cancel</Button>
        <Button
          onClick={() => onAssign(Number(picked), dueArg, noteArg)}
          loading={pending}
          disabled={picked === '' || (picked === String(assigneeId) && !dueChanged) || dueBad}
          data-testid="assign-confirm"
        >
          {passingOn && returns.length === tasks.length ? 'Pass on' : 'Assign'}
        </Button>
      </DialogFooter>
    </>
  )
}
