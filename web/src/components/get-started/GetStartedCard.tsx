// The steps of the Start page, one card each: what a new organization sets up
// to its first project and its team, one step open at a time. A finished step
// shows a tick, and expands to the same choices with what is done marked. The server decides who
// sees which step (hooks/useGetStarted.ts); a step that needs another page
// starts a trip there (GetStartedStrip).
import { useId, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { Check } from 'lucide-react'
import type { GetStartedStatus, GetStartedStep } from '@/api/get-started'
import type { TrialAICreditUse } from '@/api/trial-ai-credit'
import { McpIcon } from '@/components/ai/McpIcon'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { Button } from '@/components/ui/button'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import { useGetStartedActions } from '@/hooks/useGetStarted'
import { openStep, OPTIONAL_STEPS, STEP_TITLES, startTrip, TRIPS, type Trip } from '@/lib/get-started'
import { cn } from '@/lib/utils'
import { AIStep, aiNeedsLook } from './AIStep'
import { ProjectStep } from './ProjectStep'
import { TrialCreditDialog } from './TrialCreditDialog'
import { Actions, DoneMark, SkipButton, SkippedMark, STEP_BODY } from './StepOption'

export function GetStartedCard({ status: s }: { status: GetStartedStatus }) {
  const open = openStep(s)
  const [creditOpen, setCreditOpen] = useState(false)
  const [creditUse, setCreditUse] = useState<TrialAICreditUse>('assistant')
  const openCredit = (use: TrialAICreditUse) => {
    setCreditUse(use)
    setCreditOpen(true)
  }
  return (
    <div data-testid="get-started">
      <ol className="space-y-3">
        {s.steps.map((st, i) => (
          <StepCard key={st.id} number={i + 1} of={s.steps.length} step={st} open={st === open}
            startsExpanded={st.id === 'ai' && aiNeedsLook(s)}>
            {(st === open || st.state !== 'todo' || s.view_only) && (
              <fieldset disabled={s.view_only} className="min-w-0"><StepBody status={s} step={st} current={st === open} openCredit={openCredit} /></fieldset>
            )}
          </StepCard>
        ))}
      </ol>
      {s.trial_ai_credit && <TrialCreditDialog status={s} use={creditUse} open={creditOpen} onOpenChange={setCreditOpen} />}
    </div>
  )
}

/** One step in its own card. The heading carries the number for screen readers; only the step to do now is marked in the primary colour. */
function StepCard({ number, of, step, open, startsExpanded, children }: {
  number: number; of: number; step: GetStartedStep; open: boolean
  /** A finished step shows its choices until the person closes it. */
  startsExpanded: boolean
  children?: ReactNode
}) {
  const finished = step.state !== 'todo'
  const [chosen, setChosen] = useState<boolean>()
  const expanded = chosen ?? startsExpanded
  const bodyId = useId()
  return (
    <li data-testid={`get-started-step-${step.id}`} data-state={step.state}>
      <SettingsCard title={`Step ${number} of ${of}`} hideHeader>
        <div className="flex gap-3">
          <span
            aria-hidden
            className={cn(
              'flex size-6 shrink-0 items-center justify-center rounded-full text-xs font-medium',
              open ? 'bg-primary text-primary-foreground' : 'border border-border text-muted-foreground',
            )}
          >
            {number}
          </span>
          <div className="min-w-0 flex-1 pt-0.5">
            {finished ? (
              <DisclosureToggle variant="row" chevron="trailing" open={expanded} onToggle={() => setChosen(!expanded)} controls={bodyId} data-testid={`get-started-toggle-${step.id}`}>
                {step.state === 'skipped'
                  ? <span>{STEP_TITLES[step.id]}<SkippedMark /></span>
                  : <span className="flex items-center gap-1.5">{STEP_TITLES[step.id]}<Check className="size-4 text-primary" aria-hidden /><span className="sr-only">Done</span></span>}
              </DisclosureToggle>
            ) : (
              <p className={cn('text-sm', open ? 'font-medium text-foreground' : 'text-muted-foreground')}>{STEP_TITLES[step.id]}{OPTIONAL_STEPS.has(step.id) && <span className="text-xs font-normal text-muted-foreground"> · Optional</span>}</p>
            )}
            {finished ? <div id={bodyId} hidden={!expanded}>{expanded && children}</div> : children}
          </div>
        </div>
      </SettingsCard>
    </li>
  )
}

/**
 * A step's choices. Once it is finished or skipped they stay the same, with
 * what is done marked and nothing left to skip. Only the step to do now has a
 * primary button.
 */
function StepBody({ status, step, current, openCredit }: { status: GetStartedStatus; step: GetStartedStep; current: boolean; openCredit: (use: TrialAICreditUse) => void }) {
  const navigate = useNavigate()
  const { skip, skipMCP } = useGetStartedActions()
  const todo = step.state === 'todo'
  const done = step.state === 'done'
  const main = current ? 'default' : 'outline'
  // A trip ends with its step, so a finished step opens the page without one.
  const go = (t: Trip) => {
    if (todo) startTrip(t)
    navigate(TRIPS[t].path)
  }
  switch (step.id) {
    case 'ai':
      return <AIStep status={status} todo={todo} current={current} go={go} openCredit={openCredit} />
    case 'mcp':
      return (
        <div className={STEP_BODY}>
          <p className="text-sm text-muted-foreground">You can also use OpenLoc from your own AI tools outside of OpenLoc.</p>
          <Actions>
            {status.mcp_connected ? <DoneMark>Connected</DoneMark> : (
              <Button variant={main} size="sm" startIcon={<McpIcon />} onClick={() => go('mcp')} data-testid="get-started-mcp-setup">Set up MCP</Button>
            )}
            {!status.mcp_connected && todo && <SkipButton onClick={() => skipMCP.mutate()} disabled={skipMCP.isPending} testId="get-started-skip-mcp" />}
          </Actions>
        </div>
      )
    case 'store':
      return (
        <div className={STEP_BODY}>
          <p className="text-sm text-muted-foreground">
            Integrations come from the OpenLoc Integration Store. You sign in there and accept its terms. Then you come back here.
          </p>
          <Actions>
            {done ? <DoneMark>Connected</DoneMark>
              : <Button variant={main} size="sm" onClick={() => go('store')} data-testid="get-started-store-connect">Connect to the Store</Button>}
            {todo && <SkipButton onClick={() => skip.mutate('store')} disabled={skip.isPending} testId="get-started-skip-store" />}
          </Actions>
          {!done && <p className="text-xs text-muted-foreground">If you skip, integrations from the Store do not work until you connect.</p>}
        </div>
      )
    case 'integrations':
      return (
        <div className={STEP_BODY}>
          <p className="text-sm text-muted-foreground">
            Connect the systems your content comes from, and add machine translation engines.
          </p>
          <Actions>
            <Button variant={main} size="sm" onClick={() => go('integrations')} data-testid="get-started-open-integrations">Open Integrations</Button>
            {done && <DoneMark>Installed</DoneMark>}
            {todo && <SkipButton onClick={() => skip.mutate('integrations')} disabled={skip.isPending} testId="get-started-nothing-to-install">Nothing to install</SkipButton>}
          </Actions>
        </div>
      )
    case 'project':
      return <ProjectStep status={status} done={done} todo={todo} current={current} />
    case 'invite':
      return (
        <div className={STEP_BODY}>
          <p className="text-sm text-muted-foreground">Project managers, linguists and other admins get an email with a link to join.</p>
          <Actions>
            <Button variant={main} size="sm" onClick={() => go('invite')} data-testid="get-started-invite">Invite your team</Button>
            {done && <DoneMark>Invited</DoneMark>}
            {todo && <SkipButton onClick={() => skip.mutate('invite')} disabled={skip.isPending} testId="get-started-skip-invite" />}
          </Actions>
        </div>
      )
  }
}
