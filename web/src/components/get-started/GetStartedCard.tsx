// The steps of the Start page, one card each: what a new organization sets up
// before its first project, one step open at a time. A finished step shows a tick, and
// expands to the same choices with what is done marked. The server decides who
// sees which step (hooks/useGetStarted.ts); a step that needs another page
// starts a trip there (GetStartedStrip).
import { useId, useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { Check } from 'lucide-react'
import type { GetStartedStatus, GetStartedStep } from '@/api/get-started'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import { useGetStarted, useGetStartedActions } from '@/hooks/useGetStarted'
import { useSetTrialAICredit } from '@/hooks/useTrialAICredit'
import { usd } from '@/api/trial-ai-credit'
import { openChatWithPrompt } from '@/lib/chat-bus'
import { FIRST_PROJECT_PROMPT, firstProjectLeft, hasGuide, openStep, STEP_TITLES, startTrip, TRIAL_AI_CREDIT_TEXT, type Trip } from '@/lib/get-started'
import { cn } from '@/lib/utils'
import { DoneMark, Option } from './StepOption'

export function GetStartedCard() {
  const { data: s } = useGetStarted()
  if (!hasGuide(s)) return null
  const open = openStep(s)
  return (
    <div className="space-y-3" data-testid="get-started">
      <ol className="space-y-3">
        {s.steps.map((st, i) => (
          <StepCard key={st.id} number={i + 1} of={s.steps.length} step={st} open={st === open}
            // Done with an own key: the credit is still there to turn on while the step is closed.
            offer={st !== open && st.id === 'ai' && s.trial_ai_credit && !s.trial_ai_credit_on && <TrialCreditOption status={s} />}>
            {(st === open || st.state !== 'todo') && <StepBody status={s} step={st} />}
          </StepCard>
        ))}
      </ol>
      {firstProjectLeft(s) && <FirstProject />}
      {s.audience === 'manager' && !s.assistant_ready && (
        <p className="text-xs text-muted-foreground" data-testid="get-started-waiting">The AI assistant waits for an admin to add an AI key.</p>
      )}
    </div>
  )
}

/** After the last step: the first project, by asking the assistant. Asking puts this part away. */
function FirstProject() {
  const { hide } = useGetStartedActions()
  const ask = () => {
    openChatWithPrompt(FIRST_PROJECT_PROMPT)
    hide.mutate(true)
  }
  return (
    <SettingsCard title="First project" hideHeader data-testid="get-started-done">
      <div className="space-y-2">
        <p className="text-sm font-medium text-foreground">You’re set. Create your first project.</p>
        <p className="text-sm text-muted-foreground">Ask the AI assistant. The button puts this question in the chat, ready to send:</p>
        <p className="rounded-md border border-border p-3 text-sm text-foreground" data-testid="get-started-prompt">{FIRST_PROJECT_PROMPT}</p>
        <Button size="sm" onClick={ask} data-testid="get-started-ask">Ask the assistant</Button>
      </div>
    </SettingsCard>
  )
}

/** One step in its own card. The heading carries the number for screen readers. */
function StepCard({ number, of, step, open, offer, children }: {
  number: number; of: number; step: GetStartedStep; open: boolean
  /** Shown under the title of a finished step while it is closed. */
  offer?: ReactNode
  children?: ReactNode
}) {
  const finished = step.state !== 'todo'
  const [expanded, setExpanded] = useState(false)
  const bodyId = useId()
  return (
    <li data-testid={`get-started-step-${step.id}`} data-state={step.state}>
      <SettingsCard title={`Step ${number} of ${of}`} hideHeader>
        <div className="flex gap-3">
          <span
            aria-hidden
            className={cn(
              'flex size-6 shrink-0 items-center justify-center rounded-full text-xs font-medium',
              finished ? 'bg-primary text-primary-foreground' : open ? 'border border-primary text-primary' : 'border border-border text-muted-foreground',
            )}
          >
            {number}
          </span>
          <div className="min-w-0 flex-1 pt-0.5">
            {finished ? (
              <DisclosureToggle variant="row" open={expanded} onToggle={() => setExpanded(v => !v)} controls={bodyId} data-testid={`get-started-toggle-${step.id}`}>
                {step.state === 'skipped'
                  ? <span>{STEP_TITLES[step.id]}<span className="text-muted-foreground"> · Skipped</span></span>
                  : <span className="flex items-center gap-1.5">{STEP_TITLES[step.id]}<Check className="size-4 text-primary" aria-hidden /><span className="sr-only">Done</span></span>}
              </DisclosureToggle>
            ) : (
              <p className={cn('text-sm', open ? 'font-medium text-foreground' : 'text-muted-foreground')}>{STEP_TITLES[step.id]}{step.id === 'mcp' && <span className="font-normal text-muted-foreground"> · Optional</span>}</p>
            )}
            {finished ? <div id={bodyId} hidden={!expanded}>{expanded && children}</div> : children}
            {offer && !expanded && <div className="mt-2">{offer}</div>}
          </div>
        </div>
      </SettingsCard>
    </li>
  )
}

function TrialCreditOption({ status }: { status: GetStartedStatus }) {
  const turnOn = useSetTrialAICredit()
  return (
    <Option
      title={`Use the ${usd(status.trial_ai_credit_cents ?? 1000)} trial AI credit`}
      badge={<Chip size="small">Trial only</Chip>}
      testId="get-started-trial"
      action={status.trial_ai_credit_on
        ? <DoneMark>On</DoneMark>
        : <Button variant="outline" size="sm" onClick={() => turnOn.mutate(true)} disabled={turnOn.isPending} data-testid="get-started-trial-on">Turn on</Button>}
    >
      {TRIAL_AI_CREDIT_TEXT}
    </Option>
  )
}

/** A step's choices. Once it is finished they stay the same, with what is done marked and nothing to skip. */
function StepBody({ status, step }: { status: GetStartedStatus; step: GetStartedStep }) {
  const navigate = useNavigate()
  const { skip, skipMCP } = useGetStartedActions()
  const todo = step.state === 'todo'
  const done = step.state === 'done'
  const main = todo ? 'default' : 'outline'
  const ownKey = done && step.detail !== 'trial_ai_credit'
  // A trip ends with its step, so a finished step opens the page without one.
  const go = (t: Trip, path: string) => {
    if (todo) startTrip(t)
    navigate(path)
  }
  switch (step.id) {
    case 'ai':
      return (
        <div className="mt-2 space-y-2">
          <p className="text-sm text-muted-foreground">
            Everything you can do in OpenLoc, you can do by asking in the chat here: create projects, import translation memories, set up workflows.
          </p>
          <Option
            title="Use your own AI key"
            testId="get-started-own-key"
            action={<>
              {ownKey && <DoneMark>Added</DoneMark>}
              <Button variant={main} size="sm" onClick={() => go('ai-key', '/integrations?type=assistant')} data-testid="get-started-add-key">{ownKey ? 'Manage keys' : 'Add a key'}</Button>
            </>}
          >
            {status.trial_ai_credit
              ? 'Claude, OpenAI, Gemini, Azure or Langdock. No limit, and it keeps working after the trial.'
              : 'Claude, OpenAI, Gemini, Azure or Langdock.'}
          </Option>
          {status.trial_ai_credit && <TrialCreditOption status={status} />}
          {todo && <p className="text-xs text-muted-foreground" data-testid="get-started-ai-needed">The next steps open once the assistant has a key or the trial AI credit.</p>}
        </div>
      )
    case 'mcp':
      return (
        <div className="mt-2 space-y-2">
          <p className="text-sm text-muted-foreground">
            Everything you can do in OpenLoc, you can do by asking, from your own AI tools over MCP.
          </p>
          <Option
            title="Connect MCP"
            testId="get-started-mcp"
            action={status.mcp_connected ? <DoneMark>Connected</DoneMark> : (
              <>
                {todo && <Button variant="ghost" size="sm" onClick={() => skipMCP.mutate()} data-testid="get-started-skip-mcp">Skip for now</Button>}
                <Button variant="outline" size="sm" onClick={() => go('mcp', '/mcp-settings')} data-testid="get-started-mcp-setup">Set up MCP</Button>
              </>
            )}
          >
            Use OpenLoc from Claude and other AI tools.
          </Option>
        </div>
      )
    case 'store':
      return (
        <div className="mt-2 space-y-2">
          <p className="text-sm text-muted-foreground">
            Integrations come from the OpenLoc Integration Store. You sign in there and accept its terms. Then you come back here.
          </p>
          <div className="flex items-center gap-3">
            {done ? <DoneMark>Connected</DoneMark>
              : <Button variant={main} size="sm" onClick={() => go('store', '/integrations-store')} data-testid="get-started-store-connect">Connect to the Store</Button>}
            {todo && <Button variant="ghost" size="sm" onClick={() => skip.mutate('store')} data-testid="get-started-skip-store">Skip for now</Button>}
          </div>
          {!done && <p className="text-xs text-muted-foreground">If you skip, integrations from the Store do not work until you connect.</p>}
        </div>
      )
    case 'integrations':
      return (
        <div className="mt-2 space-y-2">
          <p className="text-sm text-muted-foreground">
            Install what your first project needs: where your content comes from, and your machine translation engines.
          </p>
          <div className="flex items-center gap-3">
            <Button variant={main} size="sm" onClick={() => go('integrations', '/integrations')} data-testid="get-started-open-integrations">Open Integrations</Button>
            {done && <DoneMark>Installed</DoneMark>}
            {todo && <Button variant="ghost" size="sm" onClick={() => skip.mutate('integrations')} data-testid="get-started-nothing-to-install">Nothing to install</Button>}
          </div>
        </div>
      )
  }
}
