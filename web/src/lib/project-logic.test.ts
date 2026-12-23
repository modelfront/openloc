import { describe, it, expect } from 'vitest'
import {
  isPipelineRunning,
  isAIStepQueued,
  isAIStepRunning,
  pipelineBadge,
  jobInFirstStep,
  canApplyTMorMT,
  canClearJob,
  canCompleteJob,
  canStopJob,
  isStopRequested,
  stoppedNote,
  isWaitingForAllowance,
} from './project-logic'

describe('isWaitingForAllowance', () => {
  it('is a stopped job whose step starts with the waiting text', () => {
    expect(isWaitingForAllowance({ pipeline_status: 'stopped', current_step: "Waiting — 60 / 100 segments translated; today's allowance of the plan is used" })).toBe(true)
    expect(isWaitingForAllowance({ pipeline_status: 'stopped', current_step: 'Stopped — run Pre-translate again to resume' })).toBe(false)
    expect(isWaitingForAllowance({ pipeline_status: 'in_progress', current_step: 'Waiting — started again' })).toBe(false)
    expect(isWaitingForAllowance({ pipeline_status: 'stopped', current_step: null })).toBe(false)
  })
})

// pipeline_status='in_progress' covers both "workers running" and
// "workers done, awaiting human Complete". The helper distinguishes them via
// current_step so polling/badges/refetch triggers don't fire forever.
describe('isPipelineRunning', () => {
  it('true while a phase is mid-flight (current_step shows progress)', () => {
    expect(isPipelineRunning({ pipeline_status: 'in_progress', current_step: 'MT: 5 / 100' })).toBe(true)
    expect(isPipelineRunning({ pipeline_status: 'queued', current_step: undefined })).toBe(true)
    expect(isPipelineRunning({ pipeline_status: 'in_progress', current_step: 'TM lookup: 22 matches' })).toBe(true)
  })

  it('false once any phase wrote a "* complete" current_step (pipeline done, awaiting Complete)', () => {
    expect(isPipelineRunning({ pipeline_status: 'in_progress', current_step: 'Translation complete' })).toBe(false)
    expect(isPipelineRunning({ pipeline_status: 'in_progress', current_step: 'Predict complete' })).toBe(false)
    expect(isPipelineRunning({ pipeline_status: 'in_progress', current_step: 'Pipeline complete' })).toBe(false)
    expect(isPipelineRunning({ pipeline_status: 'in_progress', current_step: 'tm-apply complete' })).toBe(false)
    expect(isPipelineRunning({ pipeline_status: 'in_progress', current_step: 'mt-apply complete' })).toBe(false)
    expect(isPipelineRunning({ pipeline_status: 'in_progress', current_step: 'predict complete' })).toBe(false)
  })

  it('false for terminal states (completed / failed / created / stopped)', () => {
    expect(isPipelineRunning({ pipeline_status: 'completed', current_step: 'completed' })).toBe(false)
    expect(isPipelineRunning({ pipeline_status: 'failed', current_step: 'error' })).toBe(false)
    expect(isPipelineRunning({ pipeline_status: 'created', current_step: undefined })).toBe(false)
    // 'stopped' is terminal even though its current_step does not end in
    // "complete" — polling and the running badge must go quiet on it.
    expect(isPipelineRunning({
      pipeline_status: 'stopped',
      current_step: 'Stopped — 1,230 / 22,857 segments translated; run Pre-translate again to resume',
    })).toBe(false)
  })

  it('case-insensitive match on "complete"', () => {
    expect(isPipelineRunning({ pipeline_status: 'in_progress', current_step: 'TRANSLATION COMPLETE' })).toBe(false)
    expect(isPipelineRunning({ pipeline_status: 'in_progress', current_step: 'pipeline Complete' })).toBe(false)
  })
})

describe('isAIStepRunning (editor lock)', () => {
  it('true only while a QE+APE step is running', () => {
    expect(isAIStepRunning({ pipeline_status: 'queued', current_step: 'Queued for QE+APE' })).toBe(true)
    expect(isAIStepRunning({ pipeline_status: 'in_progress', current_step: 'Running QE+APE' })).toBe(true)
  })

  // The label is stored on the job row, so a job enqueued under the older
  // "QE/APE" spelling is still in flight after the deploy that renamed it. The
  // lock has to hold for those rows too.
  //
  // Anti-tautology RED proof: narrow the matcher to /QE\+APE/ → this fails.
  it('true for the legacy "QE/APE" spelling on an in-flight job', () => {
    expect(isAIStepRunning({ pipeline_status: 'queued', current_step: 'Queued for QE/APE' })).toBe(true)
    expect(isAIStepRunning({ pipeline_status: 'in_progress', current_step: 'Running QE/APE' })).toBe(true)
  })

  // The label names the mode that is actually running, so the lock must not
  // key on any one mode's name. A QE-only step that stopped locking would let
  // people edit rows the step is still writing.
  it('locks on every mode, not just QE+APE', () => {
    for (const step of [
      'Queued for AI step',
      'Running AI step',
      'AI step (QE): 20 / 100',
      'AI step (APE): 20 / 100',
      'AI step (QE+APE): 20 / 100',
    ]) {
      expect(isAIStepRunning({ pipeline_status: 'in_progress', current_step: step })).toBe(true)
    }
  })

  it('false when QE+APE has finished (label ends in "complete")', () => {
    expect(isAIStepRunning({ pipeline_status: 'in_progress', current_step: 'QE+APE complete' })).toBe(false)
    expect(isAIStepRunning({ pipeline_status: 'in_progress', current_step: 'AI step complete' })).toBe(false)
  })

  it('false for a running MT/pre-translation step — QE+APE only', () => {
    expect(isAIStepRunning({ pipeline_status: 'in_progress', current_step: 'Running MT' })).toBe(false)
    expect(isAIStepRunning({ pipeline_status: 'queued', current_step: 'Queued for pre-translation' })).toBe(false)
    expect(isAIStepRunning({ pipeline_status: 'in_progress', current_step: 'MT: 5 / 100' })).toBe(false)
  })

  it('false when idle / no step label', () => {
    expect(isAIStepRunning({ pipeline_status: 'created', current_step: undefined })).toBe(false)
    expect(isAIStepRunning({ pipeline_status: 'completed', current_step: 'completed' })).toBe(false)
  })
})

describe('isAIStepQueued', () => {
  it('true only while the AI step waits in the queue', () => {
    expect(isAIStepQueued({ pipeline_status: 'queued', current_step: 'Queued for AI step' })).toBe(true)
    expect(isAIStepQueued({ pipeline_status: 'in_progress', current_step: 'Running AI step' })).toBe(false)
    expect(isAIStepQueued({ pipeline_status: 'queued', current_step: 'Queued for pre-translation' })).toBe(false)
  })
})

describe('pipelineBadge', () => {
  it('null when nothing is running', () => {
    expect(pipelineBadge({ pipeline_status: 'in_progress', current_step: 'Translation complete' })).toBeNull()
    expect(pipelineBadge({ pipeline_status: 'created', current_step: undefined })).toBeNull()
  })

  it('QE+APE → label is the current_step (blue + pulsing like every running badge)', () => {
    expect(pipelineBadge({ pipeline_status: 'queued', current_step: 'Queued for QE+APE' })).toEqual({
      label: 'Queued for QE+APE', color: 'blue', pulse: true,
    })
    expect(pipelineBadge({ pipeline_status: 'in_progress', current_step: 'Running QE+APE' })).toEqual({
      label: 'Running QE+APE', color: 'blue', pulse: true,
    })
  })

  it('MT with counts → blue "Translating N / M"', () => {
    expect(pipelineBadge({
      pipeline_status: 'in_progress', current_step: 'Running MT',
      translated_count: 5, total_count: 100,
    })).toEqual({ label: 'Translating 5 / 100', color: 'blue', pulse: true })
  })

  it('the counter names its phase in detail: TM counts matches, MT counts empty segments', () => {
    expect(pipelineBadge({
      pipeline_status: 'in_progress', current_step: 'TM lookup: 12 matches found (404 segments)',
      translated_count: 12, total_count: 404,
    })?.detail).toBe('TM lookup: 12 matches found in 404 segments')
    expect(pipelineBadge({
      pipeline_status: 'in_progress', current_step: 'MT: 120 / 404 segments',
      translated_count: 120, total_count: 404,
    })?.detail).toBe('Machine translation: 120 of 404 empty segments')
    // The synchronous handlers write "TM: n / m" and "MT: n / m".
    expect(pipelineBadge({
      pipeline_status: 'in_progress', current_step: 'TM: 3 / 10', translated_count: 3, total_count: 10,
    })?.detail).toBe('TM lookup: 3 matches found in 10 segments')
    expect(pipelineBadge({
      pipeline_status: 'in_progress', current_step: 'Running MT', translated_count: 5, total_count: 100,
    })?.detail).toBeUndefined()
  })

  it('MT without counts → blue, falls back to current_step', () => {
    expect(pipelineBadge({ pipeline_status: 'queued', current_step: 'Queued for pre-translation' })).toEqual({
      label: 'Queued for pre-translation', color: 'blue', pulse: true,
    })
    expect(pipelineBadge({ pipeline_status: 'in_progress', current_step: undefined })).toEqual({
      label: 'Processing...', color: 'blue', pulse: true,
    })
  })

  it('pending stop → yellow "Stopping…", beating both the MT counter and the QE+APE label', () => {
    const stopping = { label: 'Stopping…', color: 'yellow', pulse: true }
    expect(pipelineBadge({
      pipeline_status: 'in_progress', current_step: 'Running MT',
      translated_count: 5, total_count: 100, stop_requested_at: '2026-09-07T10:00:00Z',
    })).toEqual(stopping)
    expect(pipelineBadge({
      pipeline_status: 'in_progress', current_step: 'Running QE+APE', stop_requested_at: '2026-09-07T10:00:00Z',
    })).toEqual(stopping)
  })

  it('waiting for a retry → yellow, the retry label and the last attempt\'s error, beating the counter', () => {
    const reason = 'Machine translation failed: OpenAI is limiting requests. Wait a minute and try again.'
    expect(pipelineBadge({
      pipeline_status: 'queued', current_step: 'Retrying TM + MT pre-translation after an error',
      translated_count: 0, total_count: 21, error_message: reason,
    })).toEqual({
      label: 'Retrying TM + MT pre-translation after an error', color: 'yellow', pulse: true, retryReason: reason,
    })
    expect(pipelineBadge({
      pipeline_status: 'queued', current_step: 'Retrying AI step after an error', error_message: reason,
    })).toEqual({ label: 'Retrying AI step after an error', color: 'yellow', pulse: true, retryReason: reason })
  })

  it('a pending stop beats a waiting retry: the next attempt stops instead of running', () => {
    expect(pipelineBadge({
      pipeline_status: 'queued', current_step: 'Retrying AI step after an error',
      error_message: 'The AI step could not complete.', stop_requested_at: '2026-09-07T10:00:00Z',
    })).toEqual({ label: 'Stopping…', color: 'yellow', pulse: true })
  })

  it('a failed job\'s error is no retry: nothing is running', () => {
    expect(pipelineBadge({
      pipeline_status: 'failed', current_step: 'Retrying AI step after an error', error_message: 'The AI step could not complete.',
    })).toBeNull()
  })

  it('a stale stop_requested_at on a non-running job renders no badge', () => {
    expect(pipelineBadge({ pipeline_status: 'stopped', current_step: 'Stopped — 5 / 100', stop_requested_at: '2026-09-07T10:00:00Z' })).toBeNull()
  })
})

describe('stop helpers', () => {
  const running = { pipeline_status: 'in_progress', current_step: 'Translating' }
  const at = '2026-09-07T10:00:00Z'

  describe('isStopRequested', () => {
    it('true only while running with stop_requested_at set', () => {
      expect(isStopRequested({ ...running, stop_requested_at: at })).toBe(true)
      expect(isStopRequested({ pipeline_status: 'queued', current_step: null, stop_requested_at: at })).toBe(true)
    })
    it('false while running without a pending stop (null or absent)', () => {
      expect(isStopRequested({ ...running })).toBe(false)
      expect(isStopRequested({ ...running, stop_requested_at: null })).toBe(false)
    })
    it('false once the run is no longer live, even if the flag lingers', () => {
      expect(isStopRequested({ pipeline_status: 'stopped', current_step: 'Stopped — 5 / 100', stop_requested_at: at })).toBe(false)
      expect(isStopRequested({ pipeline_status: 'in_progress', current_step: 'Translation complete', stop_requested_at: at })).toBe(false)
    })
  })

  describe('stoppedNote', () => {
    const note = 'Stopped — 1,230 / 22,857 segments translated; run Pre-translate again to resume'
    it('returns current_step for a stopped job', () => {
      expect(stoppedNote({ pipeline_status: 'stopped', current_step: note })).toBe(note)
    })
    it('null for every other status, and for a stopped job with no step text', () => {
      expect(stoppedNote({ pipeline_status: 'in_progress', current_step: note })).toBeNull()
      expect(stoppedNote({ pipeline_status: 'failed', current_step: 'error' })).toBeNull()
      expect(stoppedNote({ pipeline_status: 'stopped', current_step: null })).toBeNull()
      expect(stoppedNote({ pipeline_status: 'stopped' })).toBeNull()
    })
  })
})

describe('bulk job-action eligibility', () => {
  const idle = { pipeline_status: 'ready', current_step: null }
  const running = { pipeline_status: 'in_progress', current_step: 'Translating' }

  describe('jobInFirstStep', () => {
    it('true when no workflow step', () => {
      expect(jobInFirstStep({})).toBe(true)
      expect(jobInFirstStep({ workflow_step: null })).toBe(true)
    })
    it("true only when the active step is the job's first", () => {
      expect(jobInFirstStep({ workflow_step: { is_first_step: true } })).toBe(true)
      expect(jobInFirstStep({ workflow_step: { is_first_step: false } })).toBe(false)
    })
  })

  describe('canApplyTMorMT', () => {
    it('eligible in first step and not running', () => {
      expect(canApplyTMorMT({ ...idle })).toBe(true)
      expect(canApplyTMorMT({ ...idle, workflow_step: { is_first_step: true } })).toBe(true)
    })
    it('blocked while pipeline runs', () => {
      expect(canApplyTMorMT({ ...running })).toBe(false)
    })
    it('blocked past the first step', () => {
      expect(canApplyTMorMT({ ...idle, workflow_step: { is_first_step: false } })).toBe(false)
    })
    it('blocked on an archived project', () => {
      expect(canApplyTMorMT({ ...idle, project_archived: true })).toBe(false)
    })
  })

  describe('canClearJob', () => {
    const clearable = { counts: { clearable_all: 7 }, last_clear_step_order: 0 }
    it('eligible in first step, not running, with clearable content', () => {
      expect(canClearJob({ ...idle, ...clearable })).toBe(true)
    })
    it('blocked when nothing is clearable, even with text on locked rows', () => {
      const lockedOnly = { total: 10, untranslated: 3, clearable_all: 0 }
      expect(canClearJob({ ...idle, ...clearable, counts: lockedOnly })).toBe(false)
    })
    it('blocked while running or past the first human or hybrid step', () => {
      expect(canClearJob({ ...running, ...clearable })).toBe(false)
      expect(canClearJob({ ...idle, ...clearable, workflow_step: { step_order: 1 } })).toBe(false)
    })
    it('blocked on an archived project', () => {
      expect(canClearJob({ ...idle, ...clearable, project_archived: true })).toBe(false)
    })
    it('eligible on the first human or hybrid step after automated ones', () => {
      expect(canClearJob({ ...idle, ...clearable, workflow_step: { step_order: 2 }, last_clear_step_order: 2 })).toBe(true)
      expect(canClearJob({ ...idle, ...clearable, workflow_step: { step_order: 3 }, last_clear_step_order: 2 })).toBe(false)
    })
  })

  describe('canStopJob', () => {
    it('eligible while queued/running with no stop pending', () => {
      expect(canStopJob({ ...running })).toBe(true)
      expect(canStopJob({ ...running, stop_requested_at: null })).toBe(true)
      expect(canStopJob({ pipeline_status: 'queued', current_step: null })).toBe(true)
    })
    it('blocked once a stop is pending', () => {
      expect(canStopJob({ ...running, stop_requested_at: '2026-09-07T10:00:00Z' })).toBe(false)
    })
    it('blocked when nothing is running (idle, stopped, or phase already complete)', () => {
      expect(canStopJob({ ...idle })).toBe(false)
      expect(canStopJob({ pipeline_status: 'stopped', current_step: 'Stopped — 5 / 100' })).toBe(false)
      expect(canStopJob({ pipeline_status: 'in_progress', current_step: 'Translation complete' })).toBe(false)
    })
  })

  describe('canCompleteJob', () => {
    it('eligible with an active step, not completed, not running', () => {
      expect(canCompleteJob({ ...idle, workflow_step: { step_order: 0 } })).toBe(true)
    })
    it('blocked without an active workflow step', () => {
      expect(canCompleteJob({ ...idle })).toBe(false)
    })
    it('blocked once the job is completed or while running', () => {
      expect(canCompleteJob({ pipeline_status: 'completed', current_step: 'completed', workflow_step: { step_order: 0 } })).toBe(false)
      expect(canCompleteJob({ ...running, workflow_step: { step_order: 0 } })).toBe(false)
    })
    it('blocked on an archived project', () => {
      expect(canCompleteJob({ ...idle, workflow_step: { step_order: 0 }, project_archived: true })).toBe(false)
    })
  })
})
