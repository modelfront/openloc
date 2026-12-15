// Stop and Re-run in the bulk bar are the project page's controls for a
// job's automation (rows carry no per-job buttons). This file pins:
//   - Stop only appears when something in the selection is running, acts on
//     the running jobs only, and never stops a job twice
//   - Re-run only appears when a selected task is in error, re-runs each such
//     job once however many of its tasks are selected, and leaves an AI-step
//     error to managers
//   - Skip AI step only appears for a manager whose selection holds a hybrid
//     task whose AI run failed, and skips only those jobs
//   - Update from file shows for every role, takes exactly one task, and previews
//     the picked file against that task's file and language
//
// Eligibility itself (canStopJob, canRerunTask) is unit-tested in
// lib/project-logic.test.ts and lib/current-task.test.ts; here we check the bar
// wires those filters to the buttons and the api calls.
//
// Anti-tautology RED proofs:
//   - Drop the `stopEligible.length > 0` gate → "hidden when nothing runs" fails.
//   - Replace `selectedJobs.filter(canStopJob)` with `selectedJobs` → "stops
//     only the running jobs" fails (idle + stopping ids get sent too).
//   - Drop the `t.state === 'error'` filter → "only error cells" fails.
//   - Drop the Map de-duplication → "once per job" fails (job 1 re-run twice).
//   - Drop the canRerunTask filter → "AI-step error hidden for a linguist" fails.
//   - Drop the canSkipAIStep filter → "skips only hybrid AI-step errors" fails
//     (the AI-only and pre-translation jobs get skipped too).

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup, waitFor, fireEvent } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { queryKeys } from '@/lib/query-keys'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'

import { BulkJobActionsBar } from './BulkJobActionsBar'
import { assignSkipReason, type StepTarget } from './bulk-job-actions-eligibility'
import type { Job } from '../../api'
import type { TaskState } from '../../lib/task-matrix'
import { makeJob, makeJobCounts } from '@/test/fixtures/job'
import { menuItem } from '@/test/menu'
import { expectNoTooltip, expectTooltip } from '@/test/tooltip'
import { toast } from 'sonner'

const mockStopJob = vi.fn()
const mockRerunJob = vi.fn()
const mockSkipJobAIStep = vi.fn()
const mockClearJob = vi.fn()
const mockApplyMT = vi.fn()
const mockPretranslate = vi.fn()

vi.mock('../../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../api')>()
  return {
    ...actual,
    clearJobTranslations: (...args: unknown[]) => mockClearJob(...args),
    applyJobMT: (...args: unknown[]) => mockApplyMT(...args),
    pretranslateProject: (...args: unknown[]) => mockPretranslate(...args),
    stopJob: (...args: unknown[]) => mockStopJob(...args),
    rerunJob: (...args: unknown[]) => mockRerunJob(...args),
    skipJobAIStep: (...args: unknown[]) => mockSkipJobAIStep(...args),
    listMembers: vi.fn().mockResolvedValue([]),
    listTaskParts: vi.fn().mockResolvedValue([]),
    getPartsLayout: vi.fn().mockResolvedValue({ positions: [] }),
    listClientAssignCandidates: vi.fn().mockResolvedValue({ members: [], vendor_orgs: [] }),
  }
})

const mockReimport = vi.fn()
vi.mock('@/api/files', () => ({ reimportFile: (...args: unknown[]) => mockReimport(...args) }))

vi.mock('sonner', () => ({
  toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn(), loading: vi.fn(), dismiss: vi.fn() },
}))

beforeEach(() => {
  mockStopJob.mockReset().mockResolvedValue({ status: 'stopping', job_id: 0 })
  mockRerunJob.mockReset().mockResolvedValue({ status: 'queued', phase: 'ai_step' })
  mockSkipJobAIStep.mockReset().mockResolvedValue(undefined)
})
afterEach(cleanup)


const idle = (id: number) => makeJob({ id })
const running = (id: number) =>
  makeJob({ id, pipeline_status: 'in_progress', current_step: 'Translating 5 / 10' })
const stopping = (id: number) =>
  makeJob({ id, pipeline_status: 'in_progress', current_step: 'Translating 5 / 10', stop_requested_at: '2026-09-07T10:00:00Z' })

// One task per job, on its active step.
const activeTask = (j: Job, state: TaskState = 'in_progress'): StepTarget =>
  ({
    job: j, assignmentId: 900 + j.id, status: 'in_progress', stepType: 'human', state,
    stepName: 'translation', deadline: null, assignedTo: null, vendorOrgId: null, holderName: null, split: false, workflowStepId: 7, viewId: null,
  })

function renderBar(jobs: Job[], targets: StepTarget[] = jobs.map(j => activeTask(j)), isManager = false, mtRouterId: number | null = 4) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  })
  qc.setQueryData(queryKeys.project.settings(42), { project: { mt_router_id: mtRouterId, mt_router_name: mtRouterId ? 'Default MT router' : null } })
  return render(
    <MemoryRouter>
      <QueryClientProvider client={qc}>
        <BulkJobActionsBar
          projectId={42}
          selectedJobs={jobs}
          stepTargets={targets}
          isManager={isManager}
          onClear={() => {}}
        />
      </QueryClientProvider>
    </MemoryRouter>,
  )
}

describe('BulkJobActionsBar — Open in editor', () => {
  it('opens the selected files of one language together, in selection order', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue({} as Window)
    renderBar([makeJob({ id: 5, target_language: 'de' }), makeJob({ id: 3, target_language: 'de' })])
    await userEvent.click(screen.getByTestId('bulk-open-editor-btn'))
    expect(open).toHaveBeenCalledWith('/projects/42/edit?jobs=5,3', '_blank')
    open.mockRestore()
  })

  it('opens one file in the single-file editor', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue({} as Window)
    renderBar([makeJob({ id: 5 })])
    await userEvent.click(screen.getByTestId('bulk-open-editor-btn'))
    expect(open).toHaveBeenCalledWith('/projects/42/jobs/5/edit', '_blank')
    open.mockRestore()
  })

  it('is disabled for files of two target languages, and says why', async () => {
    renderBar([makeJob({ id: 5, target_language: 'de' }), makeJob({ id: 3, target_language: 'fr' })])
    const btn = screen.getByTestId('bulk-open-editor-btn')
    expect(btn).toHaveAttribute('aria-disabled', 'true')
    await expectTooltip(btn, 'Select files of one target language')
  })
})

describe('BulkJobActionsBar — Stop', () => {
  it('is hidden when nothing in the selection is running', () => {
    renderBar([idle(1), idle(2), makeJob({ id: 3, pipeline_status: 'stopped', current_step: 'Stopped — 5 / 10' })])
    expect(screen.queryByTestId('bulk-stop-btn')).toBeNull()
  })

  it('is hidden when every running job already has a stop pending', () => {
    renderBar([stopping(1), idle(2)])
    expect(screen.queryByTestId('bulk-stop-btn')).toBeNull()
  })

  it('stops only the running jobs, skipping idle and already-stopping ones', async () => {
    renderBar([running(1), idle(2), stopping(3), running(4)])
    const btn = screen.getByTestId('bulk-stop-btn')
    expect(btn).toBeEnabled()

    await userEvent.click(btn)

    await waitFor(() => expect(mockStopJob).toHaveBeenCalledTimes(2))
    const ids = mockStopJob.mock.calls.map(([id]) => id).sort()
    expect(ids).toEqual([1, 4])
  })
})

describe('BulkJobActionsBar — Re-run', () => {
  const aiFailed = (id: number) =>
    makeJob({ id, pipeline_status: 'failed', current_step: 'Running AI step', failed_phase: 'ai_step' })
  const preFailed = (id: number) =>
    makeJob({ id, pipeline_status: 'failed', current_step: 'MT: 3 / 9 segments', failed_phase: 'pretranslation' })

  it('is hidden when no selected task is in error', () => {
    renderBar([idle(1), running(2)])
    expect(screen.queryByTestId('bulk-rerun-btn')).toBeNull()
  })

  it('counts only error cells: a failed job selected through a task that is not its current one is skipped', async () => {
    const a = preFailed(1)
    const b = preFailed(2)
    // Job 2's selected task is a later step that has not started, not the errored one.
    renderBar([a, b], [activeTask(a, 'error'), { ...activeTask(b, 'not_started'), assignmentId: 950 }])

    await userEvent.click(screen.getByTestId('bulk-rerun-btn'))

    await waitFor(() => expect(mockRerunJob).toHaveBeenCalledTimes(1))
    expect(mockRerunJob).toHaveBeenCalledWith(1)
  })

  it('re-runs each job once, however many of its tasks are selected', async () => {
    const a = aiFailed(1)
    const b = aiFailed(2)
    renderBar([a, b], [activeTask(a, 'error'), { ...activeTask(a, 'error'), assignmentId: 951 }, activeTask(b, 'error')], true)

    await userEvent.click(screen.getByTestId('bulk-rerun-btn'))

    await waitFor(() => expect(mockRerunJob).toHaveBeenCalledTimes(2))
    expect(mockRerunJob.mock.calls.map(([id]) => id).sort()).toEqual([1, 2])
    // A re-run is only scheduled: the summary says queued, not done.
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Re-run: 2 job(s) queued.'))
  })

  it('leaves an AI-step error to managers: a linguist re-runs only the pre-translation error', async () => {
    const a = aiFailed(1)
    const b = preFailed(2)
    renderBar([a, b], [activeTask(a, 'error'), activeTask(b, 'error')], false)

    await userEvent.click(screen.getByTestId('bulk-rerun-btn'))

    await waitFor(() => expect(mockRerunJob).toHaveBeenCalledTimes(1))
    expect(mockRerunJob).toHaveBeenCalledWith(2)
  })

  it('is hidden for a non-manager whose only errors are AI-step errors', () => {
    const a = aiFailed(1)
    renderBar([a], [activeTask(a, 'error')], false)
    expect(screen.queryByTestId('bulk-rerun-btn')).toBeNull()
  })
})

describe('BulkJobActionsBar — Skip AI step', () => {
  const aiFailed = (id: number) =>
    makeJob({ id, pipeline_status: 'failed', current_step: 'AI step (QE+APE): 3 / 9', failed_phase: 'ai_step' })
  const preFailed = (id: number) =>
    makeJob({ id, pipeline_status: 'failed', current_step: 'MT: 3 / 9 segments', failed_phase: 'pretranslation' })
  const hybridTask = (j: Job): StepTarget => ({ ...activeTask(j, 'error'), stepType: 'hybrid' })
  const aiTask = (j: Job): StepTarget => ({ ...activeTask(j, 'error'), stepType: 'ai' })

  it('skips only hybrid AI-step errors, each job once', async () => {
    const hybrid = aiFailed(1)
    const aiOnly = aiFailed(2)
    const pre = preFailed(3)
    renderBar([hybrid, aiOnly, pre], [hybridTask(hybrid), hybridTask(hybrid), aiTask(aiOnly), hybridTask(pre)], true)

    await userEvent.click(screen.getByTestId('bulk-skip-ai-btn'))

    await waitFor(() => expect(mockSkipJobAIStep).toHaveBeenCalledTimes(1))
    expect(mockSkipJobAIStep).toHaveBeenCalledWith(1)
  })

  it('is hidden for a linguist', () => {
    const a = aiFailed(1)
    renderBar([a], [hybridTask(a)], false)
    expect(screen.queryByTestId('bulk-skip-ai-btn')).toBeNull()
  })

  it('is hidden when the failed AI step is AI-only', () => {
    const a = aiFailed(1)
    renderBar([a], [aiTask(a)], true)
    expect(screen.queryByTestId('bulk-skip-ai-btn')).toBeNull()
  })
})

describe('BulkJobActionsBar — Update from file', () => {
  it('is enabled for a non-manager', () => {
    renderBar([idle(1)], undefined, false)
    expect(screen.getByTestId('bulk-reimport-btn')).toBeEnabled()
  })

  it("previews the picked file against the one selected task's file and language", async () => {
    mockReimport.mockResolvedValueOnce({ format: 'xliff', applied: false, updated: 1, changes: [] })
    renderBar([makeJob({ id: 1, file_id: 77, target_language: 'es' })], undefined, true)

    const input = screen.getByTestId('import-file-input')
    const click = vi.spyOn(input, 'click')
    await userEvent.setup().click(screen.getByTestId('bulk-reimport-btn'))
    expect(click).toHaveBeenCalled()

    fireEvent.change(input, { target: { files: [new File(['<xliff/>'], 'guide_es.xlf')] } })
    await waitFor(() => expect(mockReimport).toHaveBeenCalledWith(77, expect.any(File), { lang: 'es', dryRun: true, force: true }))
    expect(await screen.findByTestId('import-preview')).toBeInTheDocument()
  })

  it('is disabled when more than one task is selected, and says why', async () => {
    renderBar([idle(1), idle(2)], undefined, true)
    const btn = screen.getByTestId('bulk-reimport-btn')
    expect(btn).toHaveAttribute('aria-disabled', 'true')
    await expectTooltip(btn, 'Select one task to update it from its XLIFF or review file')
  })

  it('shows a spinner and stays disabled while the file is read', async () => {
    let answer!: (r: { format: string; applied: boolean; updated: number; changes: [] }) => void
    mockReimport.mockReturnValueOnce(new Promise(resolve => { answer = resolve }))
    renderBar([makeJob({ id: 1, file_id: 77, target_language: 'es' })], undefined, true)
    const button = screen.getByTestId('bulk-reimport-btn')
    expect(button).toHaveTextContent('Update from file')
    expect(button).not.toHaveAttribute('aria-busy')

    fireEvent.change(screen.getByTestId('import-file-input'), { target: { files: [new File(['<xliff/>'], 'guide_es.xlf')] } })

    await waitFor(() => expect(button).toHaveAttribute('aria-busy', 'true'))
    expect(button).toBeDisabled()
    expect(button).toHaveTextContent(/^Update from file$/)

    answer({ format: 'xliff', applied: false, updated: 1, changes: [] })
    await waitFor(() => expect(button).not.toHaveAttribute('aria-busy'))
  })
})

describe('BulkJobActionsBar — Clear', () => {
  it('says how many segments it kept, across the jobs, because someone else has them open', async () => {
    mockClearJob
      .mockResolvedValueOnce({ cleared: 4, held: 1 })
      .mockResolvedValueOnce({ cleared: 2, held: 2 })
    const counts = makeJobCounts({ clearable_non_confirmed: 6, clearable_all: 6 })
    renderBar([makeJob({ id: 1, counts }), makeJob({ id: 2, counts })], undefined, true)

    const user = userEvent.setup()
    await user.click(screen.getByTestId('bulk-clear-btn'))
    await user.click(await screen.findByTestId('clear-submit'))

    await waitFor(() => expect(mockClearJob).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(toast.warning).toHaveBeenCalledWith('3 segments were skipped because someone else is editing them.'))
  })
})

// Apply TM / Apply MT queue one worker task per job with ONE request, so the
// browser holds no long request per job open.
describe('BulkJobActionsBar — Pre-translate', () => {
  it('Apply MT queues the eligible jobs in one request, not one per job', async () => {
    mockPretranslate.mockReset().mockResolvedValue({ queued: 2, skipped: 0, total: 2 })
    renderBar([makeJob({ id: 1 }), makeJob({ id: 2 }), running(3)], undefined, true)

    const user = userEvent.setup()
    await user.click(screen.getByTestId('bulk-pretranslate-btn'))
    await user.click(await menuItem('bulk-apply-mt-btn'))

    await waitFor(() => expect(mockPretranslate).toHaveBeenCalledTimes(1))
    expect(mockPretranslate).toHaveBeenCalledWith(42, { jobIds: [1, 2], phase: 'mt' })
    expect(mockApplyMT).not.toHaveBeenCalled()
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Apply MT: 2 job(s) queued — 1 skipped (not in first step / still running).'))
  })

  // The server refuses Apply MT without a router: the bulk menu says so up front.
  it('disables Apply MT and says why when the project has no MT router', async () => {
    mockPretranslate.mockReset()
    renderBar([makeJob({ id: 1 })], undefined, true, null)
    const user = userEvent.setup()
    await user.click(screen.getByTestId('bulk-pretranslate-btn'))
    const mt = await menuItem('bulk-apply-mt-btn')
    expect(mt).toHaveAttribute('data-disabled')
    expect(mt).toHaveTextContent('No MT router')
    await user.click(mt)
    expect(mockPretranslate).not.toHaveBeenCalled()
  })

  it('Apply TM adds the jobs the server skipped to the summary', async () => {
    mockPretranslate.mockReset().mockResolvedValue({ queued: 1, skipped: 1, total: 2 })
    renderBar([makeJob({ id: 1 }), makeJob({ id: 2 })], undefined, true)

    const user = userEvent.setup()
    await user.click(screen.getByTestId('bulk-pretranslate-btn'))
    await user.click(await menuItem('bulk-apply-tm-btn'))

    await waitFor(() => expect(mockPretranslate).toHaveBeenCalledWith(42, { jobIds: [1, 2], phase: 'tm' }))
    await waitFor(() => expect(toast.warning).toHaveBeenCalledWith('Apply TM: 1 job(s) queued — 1 skipped (running or not in first step).'))
  })
})

describe('BulkJobActionsBar — Assign on a split task', () => {
  it('keeps Assign on for the same task when it is not split', () => {
    const j = idle(7)
    renderBar([j], [activeTask(j)], true)
    expect(screen.getByTestId('bulk-assign-btn')).not.toHaveAttribute('aria-disabled')
  })

  it('opens the Split dialog from Assign on one split task, to pick each part\'s linguist', async () => {
    const j = idle(7)
    renderBar([j], [{ ...activeTask(j), split: true }], true)
    const btn = screen.getByTestId('bulk-assign-btn')
    expect(btn).not.toHaveAttribute('aria-disabled')
    await userEvent.click(btn)
    expect(await screen.findByTestId('split-task-dialog')).toBeInTheDocument()
  })

  it('keeps a completed split task\'s Assign off without the several-tasks reason', async () => {
    const j = idle(7)
    renderBar([j], [{ ...activeTask(j), status: 'completed', split: true }], true)
    const btn = screen.getByTestId('bulk-assign-btn')
    expect(btn).toBeDisabled()
    await expectNoTooltip(btn)
  })

  it('gives no reason for several split tasks that are all completed', async () => {
    const a = idle(7)
    const b = idle(8)
    renderBar([a, b], [{ ...activeTask(a), status: 'completed', split: true }, { ...activeTask(b), status: 'completed', split: true }], true)
    const btn = screen.getByTestId('bulk-assign-btn')
    expect(btn).toBeDisabled()
    await expectNoTooltip(btn)
  })

  it('turns Assign off with the reason when several split tasks are selected', async () => {
    const a = idle(7)
    const b = idle(8)
    renderBar([a, b], [{ ...activeTask(a), split: true }, { ...activeTask(b), split: true }], true)
    const btn = screen.getByTestId('bulk-assign-btn')
    expect(btn).toHaveAttribute('aria-disabled', 'true')
    await expectTooltip(btn, 'These tasks are split into parts. Select one to pick its linguists.')
  })

  it("offers only the view's actions when every picked task is in a view", () => {
    const a = idle(7)
    renderBar([a], [{ ...activeTask(a), viewId: 3 }], true)
    expect(screen.getByTestId('bulk-cancel-view-btn')).toHaveTextContent('Cancel view')
    for (const id of ['bulk-open-editor-btn', 'bulk-clear-btn', 'bulk-delete-btn']) expect(screen.getByTestId(id)).toBeInTheDocument()
    for (const id of ['bulk-assign-btn', 'bulk-complete-btn', 'bulk-split-btn', 'bulk-filtered-view-btn', 'bulk-download-btn', 'bulk-reimport-btn']) {
      expect(screen.queryByTestId(id)).not.toBeInTheDocument()
    }
  })
})

describe('assignSkipReason', () => {
  const t = (over: Partial<StepTarget>): StepTarget => ({ ...activeTask(idle(1)), ...over })
  it('names each reason the left-out tasks have, once', () => {
    expect(assignSkipReason([t({ status: 'completed' }), t({ stepType: 'ai' }), t({ split: true }), t({ viewId: 4 }), t({ viewId: 5 })]))
      .toBe('completed, an automated step, split into parts or in a view')
    expect(assignSkipReason([t({ viewId: 4 })])).toBe('in a view')
    expect(assignSkipReason([t({ split: true })])).toBe('split into parts')
  })
})

describe('BulkJobActionsBar — archived project', () => {
  // A job on its first, active step: Update from file, Pre-translate and
  // Complete step all take it while its project is live.
  const onFirstStep = (id: number, extra: Partial<Job> = {}) => makeJob({
    id,
    workflow_step: { id: 900 + id, step_name: 'translation', step_order: 0, is_first_step: true } as Job['workflow_step'],
    ...extra,
  })
  const writeActions = ['bulk-reimport-btn', 'bulk-pretranslate-btn', 'bulk-complete-btn']
  // A button with a tooltip stays hoverable when off: aria-disabled, not disabled.
  const isOff = (id: string) => {
    const el = screen.getByTestId(id)
    return el.hasAttribute('disabled') || el.getAttribute('aria-disabled') === 'true'
  }

  it('offers the write actions on a live project', () => {
    renderBar([onFirstStep(1)])
    for (const id of writeActions) expect(isOff(id), id).toBe(false)
  })

  it('keeps every write action off on an archived project, and says why', async () => {
    renderBar([onFirstStep(1, { project_archived: true })])
    for (const id of writeActions) expect(isOff(id), id).toBe(true)
    await expectTooltip(screen.getByTestId('bulk-pretranslate-btn'), 'Project is archived — unarchive it to change its tasks')
  })

  it("keeps a manager's Create view off on an archived project, and on for a live one", () => {
    renderBar([onFirstStep(1)], undefined, true)
    expect(isOff('bulk-filtered-view-btn')).toBe(false)
    cleanup()
    renderBar([onFirstStep(1, { project_archived: true })], undefined, true)
    expect(isOff('bulk-filtered-view-btn')).toBe(true)
  })

  it('offers no Re-run of a failed pre-translation on an archived project', () => {
    const j = onFirstStep(2, {
      project_archived: true, pipeline_status: 'failed', current_step: 'MT: 3 / 9 segments', failed_phase: 'pretranslation',
    })
    renderBar([j], [activeTask(j, 'error')])
    expect(screen.queryByTestId('bulk-rerun-btn')).toBeNull()
  })

  it('still stops a run on an archived project', () => {
    renderBar([onFirstStep(3, { project_archived: true, pipeline_status: 'in_progress', current_step: 'Translating 5 / 10' })])
    expect(screen.getByTestId('bulk-stop-btn')).toBeEnabled()
  })
})
