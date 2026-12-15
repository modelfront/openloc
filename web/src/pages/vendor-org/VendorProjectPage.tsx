// One client project, as its vendor sees it: the project's name and the
// languages of the vendor's own tasks, then two tabs. Tasks is the client's
// task matrix cut to the vendor's own tasks, every person named one of the
// vendor's members; picked open tasks can be assigned, and tasks that wait
// for the vendor's answer accepted, declined or given another deadline. Analyses lists the
// client's saved analyses cut to the vendor's jobs, and the vendor's own.
// For the vendor's admins and project managers.

import { useMemo, useState } from 'react'
import { useLocation, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'

import { getVendorProject, type ProjectTask } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { VENDOR_TASKS_PER_REQUEST, vendorDue } from '../../lib/vendor-task'
import { vendorAnalysesSource } from '@/lib/analyses-source'
import type { MatrixTask } from '@/lib/task-matrix'
import { Button } from '@/components/ui/button'
import { LanguagePair } from '@/components/ui/language-code'
import { Breadcrumbs } from '@/components/layout/Breadcrumbs'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageContainer } from '@/components/layout/PageContainer'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { SubNav } from '@/components/layout/SubNav'
import { SelectionBar } from '@/components/list/SelectionBar'
import { TaskMatrixView } from '@/components/project/task-matrix/TaskMatrixView'
import { TaskStateDisplayContext, VENDOR_TASK_STATE_VIEW } from '@/components/project/task-matrix/task-state-display'
import ProjectAnalysesTab from '@/components/ProjectAnalysesTab'
import { AssignDialog, type VendorTaskRef } from '@/components/vendor-org/AssignDialog'
import { DueDateDialog } from '@/components/vendor-org/DueDateDialog'
import { VendorAnswerActions } from '@/components/vendor-org/VendorAnswerActions'
import { unansweredTasks } from '@/lib/vendor-answer'
import type { OpenBlocked } from '@/components/project/task-matrix/OpenJobButton'

const isOpen = (t: MatrixTask) => t.task.status === 'pending' || t.task.status === 'in_progress'

/** The matrix shows the date the vendor's people work to: its own due date,
 *  else the client's deadline. */
const withVendorDue = (tasks: ProjectTask[]) => tasks.map(t => ({ ...t, deadline: vendorDue(t) }))

/** A vendor reaches a job's text only while it holds an open task of it that
 *  it accepted, as the server's vendor gate does; otherwise it says why. */
export function vendorOpenBlocked(tasks: ProjectTask[]): OpenBlocked {
  const live = tasks.filter(t => t.status === 'pending' || t.status === 'in_progress')
  const open = new Set(live.filter(t => t.vendor_answer === 'accepted').map(t => t.job_id))
  const unanswered = new Set(unansweredTasks(live).map(t => t.job_id))
  const sentBack = new Set(tasks.filter(t => t.status === 'rejected').map(t => t.job_id))
  return job => {
    if (open.has(job.id)) return null
    if (unanswered.has(job.id)) return 'Not accepted yet. Accept the task to open it.'
    if (sentBack.has(job.id)) return 'Sent back to an earlier step. It opens when the job comes back to this one.'
    return 'Delivered. The client has the file now.'
  }
}

export default function VendorProjectPage() {
  const { projectId } = useParams()
  const pid = Number(projectId)
  const location = useLocation()
  const { data, isLoading, isError, error, refetch } = useQuery({ queryKey: queryKeys.vendorWork.project(pid), queryFn: () => getVendorProject(pid) })
  const [assigning, setAssigning] = useState<MatrixTask[] | null>(null)
  const [dating, setDating] = useState<MatrixTask[] | null>(null)
  const analyses = useMemo(() => vendorAnalysesSource(pid, data?.jobs ?? []), [pid, data?.jobs])
  const openBlocked = useMemo(() => vendorOpenBlocked(data?.tasks ?? []), [data?.tasks])
  const shownTasks = useMemo(() => withVendorDue(data?.tasks ?? []), [data?.tasks])
  // The dialogs take the client's deadline, which the matrix rows replace.
  const byId = useMemo(() => new Map((data?.tasks ?? []).map(t => [t.id, t])), [data?.tasks])
  const taskRef = (m: MatrixTask): VendorTaskRef => {
    const t = byId.get(m.task.id) ?? m.task
    return {
      id: t.id, assigned_to: t.assigned_to, deadline: t.deadline, vendor_deadline: t.vendor_deadline, vendor_answer: t.vendor_answer,
      ...(t.vendor_returned_at && {
        returned: { from: t.vendor_returned_from ?? null, reason: t.vendor_return_reason ?? null, note: t.vendor_return_note ?? null },
      }),
    }
  }

  const onAnalyses = location.pathname.endsWith('/analyses')
  const tabs = [
    { to: `/projects/${pid}${location.search}`, label: 'Tasks', end: true },
    { to: `/projects/${pid}/analyses${location.search}`, label: 'Analyses' },
  ]

  if (isLoading) return <LoadingPlaceholder />
  if (isError || !data) return <PageContainer><LoadFailed what="project" error={error} onRetry={() => refetch()} /></PageContainer>
  const p = data.project
  return (
    <PageContainer>
      <Breadcrumbs items={[{ label: 'Projects', to: '/projects' }, { label: p.name }]} />
      <div className="mb-2 flex items-center">
        <LanguagePair source={p.source_language} targets={p.target_languages} />
      </div>
      <SubNav className="mb-4" items={tabs} />
      {onAnalyses ? (
        <ProjectAnalysesTab projectId={pid} source={analyses} />
      ) : (
        <TaskStateDisplayContext value={VENDOR_TASK_STATE_VIEW}>
        <TaskMatrixView
          projectId={pid}
          jobs={data.jobs}
          tasks={shownTasks}
          noJobsMessage="This project has no tasks for you yet."
          openBlocked={openBlocked}
          renderBar={(picked, clear) => {
            const open = picked.filter(isOpen)
            const proposed = open.some(t => t.task.vendor_answer === 'proposed')
            const toAnswer = unansweredTasks(open.map(t => t.task))
            // The assign candidates and the write take at most one request's worth.
            const tooMany = open.length > VENDOR_TASKS_PER_REQUEST
            return (
              <SelectionBar
                label={`${picked.length} ${picked.length === 1 ? 'task' : 'tasks'} selected`}
                onClear={clear}
                testIdPrefix="vendor-project"
              >
                <Button
                  variant="outline"
                  size="xs"
                  disabled={open.length === 0 || proposed || tooMany}
                  disabledReason={proposed ? 'A task with a proposed deadline waits for the client.'
                    : tooMany ? `Assign at most ${VENDOR_TASKS_PER_REQUEST} tasks at once.` : 'Only open tasks can be assigned.'}
                  onClick={() => setAssigning(open)}
                  data-testid="vendor-project-assign"
                >
                  Assign
                </Button>
                <Button
                  variant="outline"
                  size="xs"
                  disabled={open.length === 0}
                  disabledReason="Only open tasks take a due date."
                  onClick={() => setDating(open)}
                  data-testid="vendor-project-due-date"
                >
                  Set due date
                </Button>
                {toAnswer.length > 0 && toAnswer.length === picked.length && (
                  <VendorAnswerActions taskIds={toAnswer.map(t => t.id)} onDone={clear} testIdPrefix="vendor-project" />
                )}
              </SelectionBar>
            )
          }}
        />
        </TaskStateDisplayContext>
      )}
      <AssignDialog tasks={assigning?.map(taskRef) ?? null} onClose={() => setAssigning(null)} />
      <DueDateDialog tasks={dating?.map(taskRef) ?? null} onClose={() => setDating(null)} />
    </PageContainer>
  )
}
