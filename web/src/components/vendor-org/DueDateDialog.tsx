// A vendor's manager sets the vendor's own due date on one or several of its
// open tasks, or clears it, without assigning them again. Their people work
// to this date; the client never sees it.

import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'

import { setVendorTaskDueDate } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { mapChunks } from '../../lib/segment-bulk'
import { sharedVendorDue, VENDOR_TASKS_PER_REQUEST } from '../../lib/vendor-task'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { VendorTaskRef } from './AssignDialog'
import { clientDeadlineNote, dueDateError, VendorDueDateField } from './VendorDueDateField'

export function DueDateDialog({ tasks, onClose }: {
  /** The tasks to date; null closes the dialog. */
  tasks: VendorTaskRef[] | null
  onClose: () => void
}) {
  const queryClient = useQueryClient()
  const save = useMutationWithToast({
    mutationFn: ({ ids, dueDate }: { ids: number[]; dueDate: string | null }) =>
      mapChunks(ids, part => setVendorTaskDueDate(part, dueDate), VENDOR_TASKS_PER_REQUEST),
    successMessage: (_, v) => (v.dueDate == null ? 'Due date cleared' : 'Due date set'),
    errorMessage: 'Could not set the due date',
    invalidateKeys: [queryKeys.vendorWork.all],
    onSuccess: onClose,
    // More than one request's worth may fail after an earlier part landed.
    onError: () => queryClient.invalidateQueries({ queryKey: queryKeys.vendorWork.all }),
  })
  const open = tasks != null && tasks.length > 0
  return (
    <Dialog open={open} onOpenChange={o => !o && onClose()} keepOpen={save.isPending}>
      <DialogContent className="sm:max-w-md">
        {open && (
          <DueDateForm
            tasks={tasks}
            pending={save.isPending}
            onCancel={onClose}
            onSave={dueDate => save.mutate({ ids: tasks.map(t => t.id), dueDate })}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

function DueDateForm({ tasks, pending, onCancel, onSave }: {
  tasks: VendorTaskRef[]
  pending: boolean
  onCancel: () => void
  onSave: (dueDate: string | null) => void
}) {
  const start = sharedVendorDue(tasks)
  const [due, setDue] = useState(start)
  const several = tasks.length > 1
  const hasOwn = tasks.some(t => t.vendor_deadline)
  return (
    <>
      <DialogHeader>
        <DialogTitle>{several ? `Due date for ${tasks.length} tasks` : 'Due date'}</DialogTitle>
        <DialogDescription>
          Only your people see it. {clientDeadlineNote(tasks)}
        </DialogDescription>
      </DialogHeader>
      <VendorDueDateField tasks={tasks} value={due} onChange={setDue} />
      <DialogFooter>
        {hasOwn && (
          <Button variant="ghost" onClick={() => onSave(null)} disabled={pending} data-testid="vendor-due-date-use-client" className="mr-auto">
            Use the client's deadline
          </Button>
        )}
        <Button variant="ghost" onClick={onCancel} disabled={pending}>Cancel</Button>
        <Button
          onClick={() => onSave(due)}
          loading={pending}
          disabled={due == null || (due === start && !several) || dueDateError(tasks, due) != null}
          data-testid="vendor-due-date-save"
        >
          Save
        </Button>
      </DialogFooter>
    </>
  )
}
