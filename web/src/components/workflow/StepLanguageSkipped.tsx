// Under one language's steps in the step editor: the steps that language
// skips, each a button that turns it on for the language. The step keeps its
// place in the workflow.
import { Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { LanguageCode } from '@/components/ui/language-code'
import { stepRunsFor, withLanguageToggled } from '@/lib/workflow-steps'
import type { WorkflowStep } from '../WorkflowStepsEditor'

export function StepLanguageSkipped({ steps, language, onChange }: {
  steps: WorkflowStep[]
  language: string
  onChange: (steps: WorkflowStep[]) => void
}) {
  const skipped = steps.flatMap((s, i) => (stepRunsFor(s, language) ? [] : [i]))
  if (skipped.length === 0) return null
  const code = language.toUpperCase()
  return (
    <div className="flex flex-wrap items-center gap-2 text-sm" data-testid="workflow-language-skipped">
      <span className="text-muted-foreground">
        Steps <LanguageCode code={language} /> skips:
      </span>
      {skipped.map(i => (
        <Button
          key={steps[i]._rk ?? i}
          variant="outline"
          size="sm"
          aria-label={`Run ${steps[i].name || 'the new step'} for ${code}`}
          onClick={() => onChange(steps.map((s, k) => (k === i ? withLanguageToggled(s, language, true) : s)))}
          data-testid={`workflow-language-add-${i}`}
          startIcon={<Plus />}
        >
          {steps[i].name || 'New step'}
        </Button>
      ))}
    </div>
  )
}
