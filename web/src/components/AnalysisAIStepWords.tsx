// AnalysisAIStepWords — the words each AI step of the workflow sends to the
// AI, summed over the analysis rows shown. Each saved row carries its job's
// per-step words (job_analysis.ai_step_words); an analysis saved before they
// existed, or a workflow with no AI step, shows nothing.

import { useMemo } from 'react'
import type { ColumnDef } from '@tanstack/react-table'

import type { JobAnalysis } from '../api/analyses'
import { DataTable } from '@/components/ui/data-table'

export interface AIStepWordsRow {
  workflowStepId: number
  name: string
  stepOrder: number
  words: number
}

interface StoredStepWords {
  workflow_step_id: number
  name: string
  step_order: number
  words: number
}

// sumAIStepWords adds up the per-step words of rows, one line per step, in
// workflow order.
export function sumAIStepWords(rows: readonly JobAnalysis[]): AIStepWordsRow[] {
  const byStep = new Map<number, AIStepWordsRow>()
  for (const r of rows) {
    if (!Array.isArray(r.ai_step_words)) continue
    for (const s of r.ai_step_words as StoredStepWords[]) {
      const cur = byStep.get(s.workflow_step_id)
      if (cur) cur.words += s.words
      else byStep.set(s.workflow_step_id, { workflowStepId: s.workflow_step_id, name: s.name, stepOrder: s.step_order, words: s.words })
    }
  }
  return [...byStep.values()].sort((a, b) => a.stepOrder - b.stepOrder)
}

const COLUMNS: ColumnDef<AIStepWordsRow>[] = [
  { id: 'step', header: 'AI step', cell: ({ row }) => <span className="truncate block">{row.original.name}</span> },
  {
    id: 'words',
    header: 'Sent to AI',
    size: 140,
    meta: { className: 'text-right tabular-nums' },
    cell: ({ row }) => row.original.words.toLocaleString(),
  },
]

export function AnalysisAIStepWords({ breakdowns }: { breakdowns: readonly JobAnalysis[] }) {
  const rows = useMemo(() => sumAIStepWords(breakdowns), [breakdowns])
  if (rows.length === 0) return null
  return (
    <section className="flex flex-col gap-2" data-testid="analysis-ai-steps">
      <h3 className="text-sm font-semibold">By AI step (words)</h3>
      <DataTable columns={COLUMNS} data={rows} rowTestId={r => `analysis-ai-step-${r.workflowStepId}`} />
    </section>
  )
}
