import { describe, expect, it } from 'vitest'

import type { JobAnalysis } from '../api/analyses'
import { sumAIStepWords } from './AnalysisAIStepWords'

const row = (steps: unknown) => ({ ai_step_words: steps }) as unknown as JobAnalysis

describe('sumAIStepWords', () => {
  it('adds each step up over the rows, in workflow order', () => {
    const rows = [
      row([{ workflow_step_id: 9, name: 'AI QA', step_order: 2, words: 5 }, { workflow_step_id: 7, name: 'Fuzzy repair', step_order: 0, words: 3 }]),
      row([{ workflow_step_id: 9, name: 'AI QA', step_order: 2, words: 10 }]),
    ]
    expect(sumAIStepWords(rows)).toEqual([
      { workflowStepId: 7, name: 'Fuzzy repair', stepOrder: 0, words: 3 },
      { workflowStepId: 9, name: 'AI QA', stepOrder: 2, words: 15 },
    ])
  })

  it('skips rows saved before the per-step words existed', () => {
    expect(sumAIStepWords([row(null), row([])])).toEqual([])
  })
})
