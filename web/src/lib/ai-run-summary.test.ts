import { describe, expect, it } from 'vitest'
import { aiRunSummaryText, asAIRunSummary, skippedText } from './ai-run-summary'
import { aiStepDoneMessage, aiStepEmptyMessage } from '../hooks/useJobPipelineActions'

describe('AI run summary text', () => {
  it('lists the reasons largest first, with the types for approved and out of scope', () => {
    expect(skippedText([
      { reason: 'locked', type: 'mt', count: 2 },
      { reason: 'approved', type: 'ice', count: 5 },
      { reason: 'approved', type: 'file_import', count: 88 },
      { reason: 'out_of_scope', type: 'human', count: 1 },
    ])).toBe('93 approved (88 File import and 5 ICE (101%)), 2 locked, 1 out of scope (Human)')
  })

  it('says only what was sent when nothing was left out', () => {
    expect(aiRunSummaryText({ sent: 17, skipped: [] })).toBe('17 sent')
  })

  it('a run that sent nothing says so first, with the reasons', () => {
    expect(aiRunSummaryText({ sent: 0, skipped: [
      { reason: 'already_scored', type: 'mt', count: 3 },
      { reason: 'empty', type: 'untranslated', count: 3 },
    ] })).toBe('Nothing sent: 3 already reviewed by AI, 3 empty')
  })

  it('reads a stored summary and refuses anything else', () => {
    expect(asAIRunSummary({ sent: 1, skipped: [] })).toEqual({ sent: 1, skipped: [] })
    expect(asAIRunSummary({ sent: undefined, skipped: undefined })).toBeNull()
    expect(asAIRunSummary(null)).toBeNull()
  })

  it('the run toasts count what was sent and skipped, or why nothing was sent', () => {
    const summary = { sent: 17, skipped: [{ reason: 'empty' as const, type: 'untranslated', count: 23 }] }
    expect(aiStepDoneMessage(summary)).toBe('AI step complete: 17 sent, 23 skipped')
    expect(aiStepDoneMessage()).toBe('AI step complete')
    expect(aiStepEmptyMessage({ sent: 0, skipped: summary.skipped })).toBe('Nothing sent: 23 empty')
    expect(aiStepEmptyMessage()).toBe('No segments to score')
  })
})
