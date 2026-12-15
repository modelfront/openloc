// The selection bars' Cancel view: on the step's bar when the picks are the
// files of one or more filtered views (ticked with the box on a view's group
// row), and on the view tasks' bar when every task of a view is ticked. It
// asks first, then starts cancelling each view: in the background every
// segment of its files goes back as it was when the view began. Managers.
import { useState } from 'react'

import { cancelFilteredView } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { Button } from '@/components/ui/button'
import ConfirmDialog from '@/components/ConfirmDialog'
import { ARCHIVED_HINT } from '@/lib/task-edit'
import { VIEW_DONE_REASON } from '@/lib/filtered-view'
import { viewStaleKeys } from './task-matrix/view-actions'

export function BulkCancelViewButton({ projectId, viewIds, disabled, archived, done, onDone }: {
  projectId: number
  /** The views whose files are picked, each once. */
  viewIds: number[]
  disabled: boolean
  /** The project is archived: the button is off and says why. */
  archived: boolean
  /** A picked view is done (its files moved on): it is never cancelled, so
   *  the button is off and says why. */
  done: boolean
  onDone: () => void
}) {
  const [confirm, setConfirm] = useState(false)
  const one = viewIds.length === 1
  const cancel = useMutationWithToast({
    mutationFn: async () => {
      for (const id of viewIds) await cancelFilteredView(id)
    },
    successMessage: one ? 'Cancelling the view…' : `Cancelling ${viewIds.length} views…`,
    errorMessage: one ? 'Could not cancel the view' : 'Could not cancel every view',
    invalidateKeys: viewStaleKeys(projectId),
    onSuccess: onDone,
  })
  return (
    <>
      <Button
        variant="destructive"
        size="xs"
        loading={cancel.isPending}
        disabled={disabled || archived || done || cancel.isPending}
        disabledReason={archived ? ARCHIVED_HINT : done ? VIEW_DONE_REASON : undefined}
        onClick={() => setConfirm(true)}
        data-testid="bulk-cancel-view-btn"
      >
        {one ? 'Cancel view' : `Cancel ${viewIds.length} views`}
      </Button>
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title={one ? 'Cancel the view?' : `Cancel ${viewIds.length} views?`}
        description="This cannot be undone."
        details={(
          <ul className="list-disc space-y-1 pl-5" data-testid="bulk-cancel-view-effects">
            <li>The segments go back to how they were before the view: the work done in it is lost.</li>
            <li>The tasks the view made (such as Repetitions) are deleted, with their linguists and due dates.</li>
            <li>Each file is one task again, with no linguist assigned.</li>
          </ul>
        )}
        actionLabel={one ? 'Cancel view' : 'Cancel views'}
        // Not "Cancel": that would read as the action itself.
        cancelLabel={one ? 'Keep the view' : 'Keep the views'}
        onConfirm={() => { setConfirm(false); cancel.mutate() }}
        testId="bulk-cancel-view-confirm"
      />
    </>
  )
}
