import { Chip } from '@/components/ui/chip'
import { parseStepScope, stepScopeHints, stepScopeSummary } from '@/lib/step-scope'

/** A library step's scope, read-only: the summary as a grey chip, the full
 *  sentences on hover. Nothing when the scope does nothing worth showing (a
 *  human step with nothing approved or locked, Pre-translation). */
export function StepScopeChip({ scope, stepType, className, 'data-testid': testId }: {
  /** The step's `scope` as the API returns it. */
  scope: unknown
  stepType: string
  className?: string
  'data-testid'?: string
}) {
  const parsed = parseStepScope(scope)
  const summary = stepScopeSummary(parsed, stepType)
  if (!summary) return null
  const hints = stepScopeHints(parsed, stepType)
  return (
    <Chip
      className={className}
      tooltip={<span className="flex flex-col gap-0.5">{hints.map(line => <span key={line}>{line}</span>)}</span>}
      tabIndex={0}
      data-testid={testId}
    >
      {summary}
    </Chip>
  )
}
