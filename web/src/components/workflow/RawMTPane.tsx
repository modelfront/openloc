// The Workflow card under Raw MT/AI: the built-in Pre-translation workflow, shown
// as the rail's Pre-translation row and nothing else — no dropdown. There is
// nothing to pick; steps after pre-translation are a Workflow.
import type { ReactNode } from 'react'
import { TextLink } from '@/components/ui/text-link'
import { chipTextClass } from '@/components/ui/chip'
import { STEP_TYPE_PRESETS } from '@/components/ui/chip-presets'
import { focusMTRouter } from '@/lib/mt-router-picker'
import { PickerHeading } from './WorkflowPicker'
import { WorkflowStepChips } from './WorkflowStepChips'
import { Hint } from '@/components/ui/tooltip'
import { EngineLogos } from '@/components/ai/EngineLogos'
import type { RouterEngine } from '@/api'

/** The MT router's name on the Pre-translation row, a link to where it is
 *  picked, then the logos of its engines. Default: the Machine translation
 *  card on this page. `plain`: the name alone, for a read-only view. */
export function MTRouterLink({ mtRouterName, engines, onPickRouter = focusMTRouter, plain = false }: {
  mtRouterName?: string | null
  engines?: RouterEngine[]
  onPickRouter?: () => void
  plain?: boolean
}) {
  const name = plain ? (
    <span className={chipTextClass(STEP_TYPE_PRESETS.pretranslate.color)} data-testid="raw-mt-router-name">{mtRouterName}</span>
  ) : (
    <Hint label="MT router picks the engine for each job's target language">
      <TextLink
        tone={STEP_TYPE_PRESETS.pretranslate.color}
        onClick={onPickRouter}
        data-testid="raw-mt-router-link"
      >
        {mtRouterName ?? 'No MT router yet'}
      </TextLink>
    </Hint>
  )
  return <>{name}<EngineLogos engines={engines} /></>
}

interface Props {
  /** The MT router, shown on the Pre-translation row, and its engines. */
  mtRouterName?: string | null
  mtRouterEngines?: RouterEngine[]
  /** Takes the user to the MT router picker. Default: the card on this page. */
  onPickRouter?: () => void
  /** The mode toggle. */
  heading: ReactNode
  /** The router as plain text, with no picker: a read-only view. */
  plain?: boolean
}

export function RawMTPane({ mtRouterName, mtRouterEngines, onPickRouter, heading, plain = false }: Props) {
  return (
    <div data-testid="raw-mt-pane" className="space-y-4">
      <PickerHeading
        heading={heading}
        help="Machine translation fills in each file when it is added, and the job completes by itself; nobody is assigned. To run anything after that, switch to Workflow."
      />
      <WorkflowStepChips
        steps={[]}
        data-testid="raw-mt-pretranslation"
        pretranslation={
          <>
            <MTRouterLink mtRouterName={mtRouterName} engines={mtRouterEngines} onPickRouter={onPickRouter} plain={plain} />
            <span className="text-gray-500">→ Automated</span>
          </>
        }
      />
    </div>
  )
}
