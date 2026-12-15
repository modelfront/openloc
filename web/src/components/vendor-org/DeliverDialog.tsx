// A vendor's manager delivers one or several handed-in tasks to the client.
// Each task has its own comment for whoever works the client's next step. The
// linguist's hand-in comment is the vendor's own: it fills the box as a draft
// to edit or clear, and the client gets only what is in the box on Deliver. A
// job's last step has no next assignee, so it takes no comment. The vendor's
// internal comment threads stay internal unless the deliverer ticks the box
// that shares the open ones.

import { useState } from 'react'

import type { VendorTask } from '../../api'
import { MAX_NOTE_LENGTH } from '../../api/analytics'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { LanguagePair } from '@/components/ui/language-code'
import { Textarea } from '@/components/ui/textarea'
import { ShareCommentsChoice } from './ShareCommentsChoice'
import type { VendorDeliveryRequest } from './useVendorDelivery'

export function DeliverDialog({ tasks, clientName, pending, onDeliver, onClose }: {
  /** The tasks to deliver; null closes the dialog. */
  tasks: VendorTask[] | null
  clientName: string
  pending: boolean
  onDeliver: (request: VendorDeliveryRequest) => void
  onClose: () => void
}) {
  const open = tasks != null && tasks.length > 0
  return (
    <Dialog open={open} onOpenChange={o => !o && onClose()} keepOpen={pending}>
      <DialogContent className="sm:max-w-lg">
        {/* Mounted with the popup, so every opening starts from the linguists' comments. */}
        {open && (
          <DeliverForm
            tasks={tasks}
            clientName={clientName}
            pending={pending}
            onCancel={onClose}
            onDeliver={(comments, shareComments) => onDeliver({ tasks, comments, shareComments })}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}

function DeliverForm({ tasks, clientName, pending, onCancel, onDeliver }: {
  tasks: VendorTask[]
  clientName: string
  pending: boolean
  onCancel: () => void
  onDeliver: (comments: Record<number, string>, shareComments: boolean) => void
}) {
  const [shareComments, setShareComments] = useState(false)
  const [comments, setComments] = useState<Record<number, string>>(() => Object.fromEntries(
    tasks.filter(t => !t.is_last_step).map(t => [t.step_assignment_id, t.vendor_ready_note ?? '']),
  ))
  const several = tasks.length > 1
  return (
    <>
      <DialogHeader>
        <DialogTitle>{several ? `Deliver ${tasks.length} tasks` : 'Deliver task'}</DialogTitle>
        <DialogDescription>
          {clientName} sees {several ? 'each task' : 'the task'} completed, with the comment you leave here for whoever works its next step.
          A comment from your linguist is filled in as a draft: edit it or clear it.
        </DialogDescription>
      </DialogHeader>
      <ul className="max-h-[50vh] space-y-4 overflow-y-auto" data-testid="deliver-tasks">
        {tasks.map(t => (
          <li key={t.step_assignment_id} className="space-y-1.5">
            <div className="flex min-w-0 items-center gap-2 text-sm">
              <span className="truncate font-medium">{t.file_name}</span>
              <LanguagePair source={t.source_language} targets={t.target_language} className="shrink-0 text-xs" />
              <span className="shrink-0 text-xs text-muted-foreground">{t.step_name}</span>
            </div>
            {t.is_last_step ? (
              <p className="text-xs text-muted-foreground" data-testid={`deliver-last-step-${t.step_assignment_id}`}>
                This is the job's last step, so there is nobody to leave a comment for.
              </p>
            ) : (
              <Textarea
                aria-label={`Comment for ${clientName} on ${t.file_name}`}
                value={comments[t.step_assignment_id] ?? ''}
                onChange={e => setComments(prev => ({ ...prev, [t.step_assignment_id]: e.target.value }))}
                placeholder={`Comment for ${clientName} (optional)`}
                rows={2}
                maxLength={MAX_NOTE_LENGTH}
                className="text-sm"
                data-testid={`deliver-comment-${t.step_assignment_id}`}
              />
            )}
          </li>
        ))}
      </ul>
      <ShareCommentsChoice jobIds={tasks.map(t => t.job_id)} clientName={clientName} checked={shareComments} onChange={setShareComments} />
      <DialogFooter>
        <Button variant="ghost" onClick={onCancel} disabled={pending}>Cancel</Button>
        <Button variant="deliver" onClick={() => onDeliver(comments, shareComments)} loading={pending} data-testid="deliver-confirm">
          Deliver
        </Button>
      </DialogFooter>
    </>
  )
}
