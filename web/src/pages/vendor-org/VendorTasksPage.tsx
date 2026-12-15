// The Tasks page of a vendor organization: the open tasks its client sent
// it. Everyone sees their own; the vendor's admins and project managers also
// see the tasks waiting for their answer (accept, decline or propose another
// deadline), the queue (accepted tasks nobody has yet), the tasks their
// linguists completed (ready to deliver) and every task. They assign tasks to
// their people (which accepts a task still waiting), and deliver a completed
// task to the client or send it back to its linguist. A task the client sent
// back waits on its own tab until a manager passes it on, with a comment of
// their own: the reason the client gave stays with the managers. An accepted task that
// is the job's current step opens in the editor; a linguist's stops opening
// for them once they complete it. A task shows the date its linguist works
// to (the vendor's own due date, else the client's deadline); the managers
// also see the client's deadline when the two differ.

import { useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { keepPreviousData, useInfiniteQuery, useQuery } from '@tanstack/react-query'

import { getMe, getVendorAnswerCount, getVendorReadyCount, getVendorReturnedCount, listVendorTasks, type VendorTask, type VendorTaskView } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { isManagerRole } from '../../lib/roles'
import { editorPath } from '../../lib/editor-link'
import { NEW_TAB_ATTRS } from '../../lib/new-tab'
import { vendorDue, vendorTaskStatus } from '../../lib/vendor-task'
import { formatDateTime } from '../../lib/datetime-format'
import { openVendorAnswer, unansweredTasks } from '../../lib/vendor-answer'
import { Chip } from '@/components/ui/chip'
import { Button } from '@/components/ui/button'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageHeader } from '@/components/layout/PageHeader'
import { PageContainer } from '@/components/layout/PageContainer'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { SubNav } from '@/components/layout/SubNav'
import { LanguagePair } from '@/components/ui/language-code'
import { listCardClass } from '@/components/list/list-row'
import { LoadMoreButton } from '@/components/list/LoadMoreButton'
import { EditableTitle } from '@/components/list/EditableTitle'
import { DeadlineText } from '@/components/task/DeadlineText'
import { AssignDialog, type VendorTaskRef } from '@/components/vendor-org/AssignDialog'
import { DueDateDialog } from '@/components/vendor-org/DueDateDialog'
import { TaskVendorAnswer } from '@/components/task/TaskVendorAnswer'
import { SelectionBar } from '@/components/list/SelectionBar'
import { RowSelectCheckbox } from '@/components/list/RowSelectCheckbox'
import { DeliverDialog } from '@/components/vendor-org/DeliverDialog'
import { useVendorDelivery } from '@/components/vendor-org/useVendorDelivery'
import { VendorAnswerActions } from '@/components/vendor-org/VendorAnswerActions'
import { MessageSquareText } from 'lucide-react'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'

const VIEWS: Record<string, VendorTaskView> = {
  '/tasks': 'mine', '/tasks/answer': 'answer', '/tasks/queue': 'queued', '/tasks/sent-back': 'returned', '/tasks/ready': 'ready', '/tasks/all': 'all',
}

/** A row as the Assign and Due date dialogs take it. */
const taskRef = (t: VendorTask): VendorTaskRef => ({
  id: t.step_assignment_id, assigned_to: t.assigned_to, deadline: t.deadline, vendor_deadline: t.vendor_deadline,
  vendor_answer: t.vendor_answer,
  ...(t.vendor_returned_at && { returned: { from: t.vendor_returned_from, reason: t.vendor_return_reason, note: t.vendor_return_note } }),
})

const EMPTY: Record<VendorTaskView, string> = {
  mine: 'No tasks for you yet. When your organization gives you one, it appears here.',
  answer: 'Nothing to answer. Tasks your client sends wait here until you accept or decline them.',
  queued: 'Nothing waiting. Tasks you accepted appear here until you give them to someone.',
  returned: 'Nothing was sent back. A task your client sends back waits here until you pass it on.',
  ready: 'Nothing to deliver. When your linguists complete a task, it waits here for you to deliver it.',
  all: 'No open tasks in your organization.',
}

export default function VendorTasksPage() {
  const { pathname } = useLocation()
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const isManager = isManagerRole(me?.role)
  const view = isManager ? (VIEWS[pathname] ?? 'mine') : 'mine'
  const [assigning, setAssigning] = useState<VendorTask[] | null>(null)
  const [dating, setDating] = useState<VendorTask[] | null>(null)
  const [delivering, setDelivering] = useState<VendorTask[] | null>(null)
  // Ticked tasks, for Assign on several at once (managers only).
  const [picked, setPicked] = useState<Set<number>>(new Set())

  const { data, isLoading, isError, error, refetch, fetchNextPage, hasNextPage, isFetchingNextPage } = useInfiniteQuery({
    queryKey: queryKeys.vendorWork.tasks(view),
    queryFn: ({ pageParam }) => listVendorTasks(view, pageParam),
    initialPageParam: '',
    getNextPageParam: last => (last.has_more ? last.cursor : undefined),
    placeholderData: keepPreviousData,
  })
  const { data: returnedCount } = useQuery({
    queryKey: queryKeys.vendorWork.returnedCount,
    queryFn: getVendorReturnedCount,
    enabled: isManager,
  })
  const { data: readyCount } = useQuery({
    queryKey: queryKeys.vendorWork.readyCount,
    queryFn: getVendorReadyCount,
    enabled: isManager,
  })
  const { data: answerCount } = useQuery({
    queryKey: queryKeys.vendorWork.answerCount,
    queryFn: getVendorAnswerCount,
    enabled: isManager,
  })
  const { deliver, sendBack } = useVendorDelivery(() => { setDelivering(null); setPicked(new Set()) })
  const busy = deliver.isPending || sendBack.isPending
  const tasks = data?.pages.flatMap(p => p.data) ?? []
  const pickedTasks = tasks.filter(t => picked.has(t.step_assignment_id))
  const pickedReady = pickedTasks.length > 0 && pickedTasks.every(t => t.vendor_ready_at)
  const pickedUnanswered = pickedTasks.length > 0 && unansweredTasks(pickedTasks).length === pickedTasks.length
  const pickedProposed = pickedTasks.some(t => t.vendor_answer === 'proposed')
  const toggle = (id: number) => setPicked(prev => {
    const next = new Set(prev)
    if (next.has(id)) next.delete(id)
    else next.add(id)
    return next
  })

  if (isLoading || !me) return <LoadingPlaceholder />
  return (
    <PageContainer>
      <PageHeader title="Tasks" />
      {isManager && (
        <SubNav
          className="mb-4"
          items={[
            { to: '/tasks', label: 'My tasks', end: true },
            { to: '/tasks/answer', label: answerCount ? `To answer (${answerCount})` : 'To answer' },
            { to: '/tasks/queue', label: 'Unassigned' },
            { to: '/tasks/sent-back', label: returnedCount ? `Sent back by client (${returnedCount})` : 'Sent back by client' },
            { to: '/tasks/ready', label: readyCount ? `Ready to deliver (${readyCount})` : 'Ready to deliver' },
            { to: '/tasks/all', label: 'All open' },
          ]}
        />
      )}
      {isError && !data && <LoadFailed what="tasks" error={error} onRetry={() => refetch()} />}
      {isManager && pickedTasks.length > 0 && (
        <SelectionBar
          className="mb-2"
          label={`${pickedTasks.length} ${pickedTasks.length === 1 ? 'task' : 'tasks'} selected`}
          onClear={() => setPicked(new Set())}
          testIdPrefix="vendor-tasks"
        >
          <Button
            variant="outline"
            size="xs"
            disabled={pickedProposed}
            disabledReason={PROPOSED_REASON}
            onClick={() => setAssigning(pickedTasks)}
            data-testid="vendor-tasks-assign"
          >
            Assign
          </Button>
          {pickedUnanswered && (
            <VendorAnswerActions
              taskIds={pickedTasks.map(t => t.step_assignment_id)}
              onDone={() => setPicked(new Set())}
              testIdPrefix="vendor-tasks"
            />
          )}
          {/* To answer: Assign sets the due date along with the person. */}
          {view !== 'answer' && (
            <Button variant="outline" size="xs" onClick={() => setDating(pickedTasks)} data-testid="vendor-tasks-due-date">
              Set due date
            </Button>
          )}
          {pickedReady && (
            <>
              <Button variant="outline" size="xs" disabled={busy} onClick={() => sendBack.mutate(pickedTasks)} data-testid="vendor-tasks-send-back">
                Send back
              </Button>
              <Button variant="success" size="xs" disabled={busy} onClick={() => setDelivering(pickedTasks)} data-testid="vendor-tasks-deliver">
                Deliver
              </Button>
            </>
          )}
        </SelectionBar>
      )}
      <div className="space-y-2">
        {tasks.map(t => {
          const answer = openVendorAnswer(t)
          const status = vendorTaskStatus(t.step_status, t.vendor_ready_at, t.vendor_returned_at)
          // A linguist opens the tasks given to them until they complete
          // them; a manager any task of the vendor it accepted.
          const openable = !answer && (isManager || (t.assigned_to === me.id && !t.vendor_ready_at)) && t.is_current && t.step_status === 'in_progress'
          return (
            <div key={t.step_assignment_id} className={listCardClass} data-testid={`vendor-task-${t.step_assignment_id}`}>
              <div className="flex max-md:flex-wrap items-center justify-between gap-4 gap-y-1">
                <div className="flex min-w-0 items-center gap-2">
                  {isManager && (
                    <RowSelectCheckbox
                      checked={picked.has(t.step_assignment_id)}
                      onChange={() => toggle(t.step_assignment_id)}
                      aria-label={`Select ${t.file_name} (${t.target_language})`}
                      data-testid={`vendor-task-select-${t.step_assignment_id}`}
                    />
                  )}
                  {openable ? (
                    <Link to={editorPath(t.project_id, t.job_id)} {...NEW_TAB_ATTRS} className="flex min-w-0 hover:underline" data-testid={`vendor-task-open-${t.step_assignment_id}`}>
                      <EditableTitle name={t.file_name} canEdit={false} focusable={false} className="font-medium" />
                    </Link>
                  ) : (
                    <EditableTitle name={t.file_name} canEdit={false} className="font-medium" />
                  )}
                  {answer ? (
                    <TaskVendorAnswer task={t} viewer="vendor" testId={`vendor-task-answer-${t.step_assignment_id}`} />
                  ) : (
                    <Chip color={status.color} className="shrink-0">{status.label}</Chip>
                  )}
                </div>
                <DeadlineText deadline={vendorDue(t)} />
              </div>
              <div className="mt-1 flex max-md:flex-wrap items-center justify-between gap-4 gap-y-1 text-sm text-gray-500">
                <div className="flex min-w-0 items-center gap-3">
                  <EditableTitle name={t.project_name} canEdit={false} />
                  <LanguagePair source={t.source_language} targets={t.target_language} className="shrink-0 text-xs" />
                  <span className="shrink-0 text-xs">Step: {t.step_name}</span>
                  {t.vendor_ready_at && <HandedIn task={t} />}
                  {t.vendor_returned_at && <SentBack task={t} />}
                  {t.vendor_deadline && t.deadline && (
                    <span className="shrink-0 text-xs" data-testid={`vendor-task-client-due-${t.step_assignment_id}`}>
                      Client due {formatDateTime(t.deadline)}
                    </span>
                  )}
                </div>
                {isManager && (
                  <div className="flex shrink-0 items-center gap-2 text-xs">
                    {/* The person who has the task, or Assign while nobody does (not
                        while the vendor's proposed deadline waits for the client).
                        The selection bar's Assign gives a task to someone else. */}
                    {t.assigned_to != null ? (
                      <span data-testid={`vendor-task-assignee-${t.step_assignment_id}`}>{t.assignee_name}</span>
                    ) : answer !== 'proposed' && (
                      <Button variant="outline" size="xs" onClick={() => setAssigning([t])} data-testid={`vendor-task-assign-${t.step_assignment_id}`}>
                        {t.vendor_returned_at ? 'Pass on' : 'Assign'}
                      </Button>
                    )}
                    {answer && <VendorAnswerActions taskIds={[t.step_assignment_id]} testIdPrefix={`vendor-task-${t.step_assignment_id}`} />}
                    {t.vendor_ready_at && (
                      <>
                        <Button variant="outline" size="xs" disabled={busy} onClick={() => sendBack.mutate([t])} data-testid={`vendor-task-send-back-${t.step_assignment_id}`}>
                          Send back
                        </Button>
                        <Button variant="success" size="xs" disabled={busy} onClick={() => setDelivering([t])} data-testid={`vendor-task-deliver-${t.step_assignment_id}`}>
                          Deliver
                        </Button>
                      </>
                    )}
                  </div>
                )}
              </div>
            </div>
          )
        })}
        {tasks.length === 0 && !isError && <EmptyState message={EMPTY[view]} />}
        <LoadMoreButton hasNextPage={hasNextPage} isFetchingNextPage={isFetchingNextPage} onLoadMore={() => fetchNextPage()} testId="load-more-vendor-tasks" />
      </div>
      <AssignDialog
        tasks={assigning?.map(taskRef) ?? null}
        onClose={() => { setAssigning(null); setPicked(new Set()) }}
      />
      <DueDateDialog
        tasks={dating?.map(taskRef) ?? null}
        onClose={() => { setDating(null); setPicked(new Set()) }}
      />
      <DeliverDialog
        tasks={delivering}
        clientName={me?.client_org_name ?? 'your client'}
        pending={deliver.isPending}
        onDeliver={deliver.mutate}
        onClose={() => setDelivering(null)}
      />
    </PageContainer>
  )
}

/** Why Assign is off while a deadline proposal waits for the client. */
const PROPOSED_REASON = 'A task with a proposed deadline waits for the client. Assign it once the client answers.'

/** Who completed a task waiting for delivery, and their comment. */
function HandedIn({ task }: { task: VendorTask }) {
  return (
    <span className="flex shrink-0 items-center gap-1 text-xs" data-testid={`vendor-task-handed-in-${task.step_assignment_id}`}>
      Completed by {task.ready_by_name || 'a former member'}
      {task.vendor_ready_note && <NoteIcon label="Comment" text={task.vendor_ready_note} />}
    </span>
  )
}

/** A task that was sent back: for the managers, who had it and why the
 *  vendor was told; for everyone, the comment passed on to its member. */
function SentBack({ task }: { task: VendorTask }) {
  return (
    <span className="flex shrink-0 items-center gap-1 text-xs" data-testid={`vendor-task-sent-back-${task.step_assignment_id}`}>
      {task.returned_from_name && `Was with ${task.returned_from_name}`}
      {task.vendor_return_reason && <NoteIcon label="Why it was sent back" text={task.vendor_return_reason} />}
      {task.vendor_return_note && <NoteIcon label="Comment passed on" text={`Comment passed on:\n${task.vendor_return_note}`} />}
    </span>
  )
}

/** A comment icon whose tooltip is the comment. */
function NoteIcon({ label, text }: { label: string; text: string }) {
  return (
    <TooltipProvider delay={200}>
      <Tooltip>
        <TooltipTrigger render={<span tabIndex={0} aria-label={label} className="inline-flex" />}>
          <MessageSquareText aria-hidden="true" className="size-3.5" />
        </TooltipTrigger>
        <TooltipContent className="max-w-xs whitespace-pre-wrap">{text}</TooltipContent>
      </Tooltip>
    </TooltipProvider>
  )
}
