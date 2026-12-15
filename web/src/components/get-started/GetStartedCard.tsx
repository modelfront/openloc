// The Get started card on its own page: the steps a new organization
// takes before its first project, one open at a time. A done step shows a
// tick and a few words. The server decides who sees which step
// (hooks/useGetStarted.ts); a step that needs another page starts a trip there
// (GetStartedStrip).
import type { ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { Check, Minus } from 'lucide-react'
import type { GetStartedStatus, GetStartedStep } from '@/api/get-started'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { useGetStarted, useGetStartedActions } from '@/hooks/useGetStarted'
import { useSetTrialAICredit } from '@/hooks/useTrialAICredit'
import { usd } from '@/api/trial-ai-credit'
import { openChatWithPrompt } from '@/lib/chat-bus'
import { FIRST_PROJECT_PROMPT, guideOpen, openStep, STEP_TITLES, startTrip, stepNote, TRIAL_AI_CREDIT_TEXT, type Trip } from '@/lib/get-started'
import { cn } from '@/lib/utils'

export function GetStartedCard() {
  const navigate = useNavigate()
  const { data } = useGetStarted()
  const { hide } = useGetStartedActions()
  if (!guideOpen(data)) return null
  const s = data!
  const open = openStep(s)
  return (
    <SettingsCard
      title="Setup"
      summary={<span className="text-sm text-muted-foreground" data-testid="get-started-progress">{open ? `Step ${s.steps.indexOf(open) + 1} of ${s.steps.length}` : 'Done'}</span>}
      action={open && <Button variant="outline" size="sm" onClick={() => hide.mutate(true, { onSuccess: () => navigate('/projects') })} disabled={hide.isPending} data-testid="get-started-hide">Hide</Button>}
      data-testid="get-started"
    >
      <ol className="space-y-3">
        {s.steps.map((st, i) => (
          <StepRow key={st.id} number={i + 1} step={st} open={st === open}>
            {st === open && <StepBody status={s} step={st} />}
          </StepRow>
        ))}
      </ol>
      {!open && <FirstProject />}
      {s.audience === 'manager' && !s.assistant_ready && (
        <p className="mt-4 text-xs text-muted-foreground" data-testid="get-started-waiting">The AI assistant waits for an admin to add an AI key.</p>
      )}
    </SettingsCard>
  )
}

/** After the last step: the first project, by asking the assistant. Asking puts the guide away. */
function FirstProject() {
  const { hide } = useGetStartedActions()
  const ask = () => {
    openChatWithPrompt(FIRST_PROJECT_PROMPT)
    hide.mutate(true)
  }
  return (
    <div className="mt-4 space-y-2 border-t border-border pt-4" data-testid="get-started-done">
      <p className="text-sm font-medium text-foreground">You’re set. Create your first project.</p>
      <p className="text-sm text-muted-foreground">Ask the AI assistant. The button puts this question in the chat, ready to send:</p>
      <p className="rounded-md border border-border p-3 text-sm text-foreground" data-testid="get-started-prompt">{FIRST_PROJECT_PROMPT}</p>
      <Button size="sm" onClick={ask} data-testid="get-started-ask">Ask the assistant</Button>
    </div>
  )
}

function StepRow({ number, step, open, children }: { number: number; step: GetStartedStep; open: boolean; children?: ReactNode }) {
  const finished = step.state !== 'todo'
  return (
    <li className="flex gap-3" data-testid={`get-started-step-${step.id}`} data-state={step.state}>
      <span
        aria-hidden
        className={cn(
          'flex size-6 shrink-0 items-center justify-center rounded-full text-xs font-medium',
          finished ? 'bg-primary text-primary-foreground' : open ? 'border border-primary text-primary' : 'border border-border text-muted-foreground',
        )}
      >
        {step.state === 'done' ? <Check className="size-3.5" /> : step.state === 'skipped' ? <Minus className="size-3.5" /> : number}
      </span>
      <div className="min-w-0 flex-1 pt-0.5">
        <p className={cn('text-sm', open ? 'font-medium text-foreground' : finished ? 'text-foreground' : 'text-muted-foreground')}>
          {STEP_TITLES[step.id]}
          {finished && <span className="text-muted-foreground"> · {stepNote(step)}</span>}
        </p>
        {children}
      </div>
    </li>
  )
}

/** One choice inside the open step: a title, a line on it and its button. */
function Option({ title, badge, children, action, testId }: { title: string; badge?: ReactNode; children?: ReactNode; action?: ReactNode; testId: string }) {
  return (
    <div className="flex items-center justify-between gap-4 rounded-md border border-border p-3" data-testid={testId}>
      <div className="min-w-0">
        <p className="flex items-center gap-2 text-sm font-medium text-foreground">{title}{badge}</p>
        {children && <p className="mt-0.5 text-xs text-muted-foreground">{children}</p>}
      </div>
      {action && <div className="flex shrink-0 items-center gap-3">{action}</div>}
    </div>
  )
}

function StepBody({ status, step }: { status: GetStartedStatus; step: GetStartedStep }) {
  const navigate = useNavigate()
  const { skip, skipMCP } = useGetStartedActions()
  const turnOn = useSetTrialAICredit()
  const go = (t: Trip, path: string) => {
    startTrip(t)
    navigate(path)
  }
  const mcpRow = (
    <Option
      title="Connect MCP"
      testId="get-started-mcp"
      action={status.mcp_connected
        ? <span className="flex items-center gap-1 text-sm text-muted-foreground"><Check className="size-4" />Connected</span>
        : <>
            {step.id === 'mcp' && <Button variant="ghost" size="sm" onClick={() => skipMCP.mutate()} data-testid="get-started-skip-mcp">Skip for now</Button>}
            <Button variant="outline" size="sm" onClick={() => go('mcp', '/mcp-settings')} data-testid="get-started-mcp-setup">Set up MCP</Button>
          </>}
    >
      Use OpenLoc from Claude and other AI tools.
    </Option>
  )

  switch (step.id) {
    case 'ai':
      return (
        <div className="mt-2 space-y-2">
          <p className="text-sm text-muted-foreground">
            Everything you can do in OpenLoc, you can do by asking: in the chat here, or from your own AI tools over MCP.
            Create projects, import translation memories, set up workflows.
          </p>
          <Option
            title="Use your own AI key"
            testId="get-started-own-key"
            action={<Button size="sm" onClick={() => go('ai-key', '/integrations?type=assistant')} data-testid="get-started-add-key">Add a key</Button>}
          >
            {status.trial_ai_credit
              ? 'Claude, OpenAI, Gemini, Azure or Langdock. No limit, and it keeps working after the trial.'
              : 'Claude, OpenAI, Gemini, Azure or Langdock.'}
          </Option>
          {status.trial_ai_credit && (
            <Option
              title={`Use the ${usd(status.trial_ai_credit_cents ?? 1000)} trial AI credit`}
              badge={<Chip size="small">Trial only</Chip>}
              testId="get-started-trial"
              action={<Button variant="outline" size="sm" onClick={() => turnOn.mutate(true)} disabled={turnOn.isPending} data-testid="get-started-trial-on">Turn on</Button>}
            >
              {TRIAL_AI_CREDIT_TEXT}
            </Option>
          )}
          <p className="text-xs text-muted-foreground" data-testid="get-started-ai-needed">The next steps open once the assistant has a key or the trial AI credit. MCP is an extra.</p>
          {mcpRow}
        </div>
      )
    case 'mcp':
      return (
        <div className="mt-2 space-y-2">
          <p className="text-sm text-muted-foreground">
            Everything you can do in OpenLoc, you can do by asking, from your own AI tools over MCP.
          </p>
          {mcpRow}
        </div>
      )
    case 'store':
      return (
        <div className="mt-2 space-y-2">
          <p className="text-sm text-muted-foreground">
            Integrations come from the OpenLoc Integration Store. You sign in there and accept its terms. Then you come back here.
          </p>
          <div className="flex items-center gap-3">
            <Button size="sm" onClick={() => go('store', '/integrations-store')} data-testid="get-started-store-connect">Connect to the Store</Button>
            <Button variant="ghost" size="sm" onClick={() => skip.mutate('store')} data-testid="get-started-skip-store">Skip for now</Button>
          </div>
          <p className="text-xs text-muted-foreground">If you skip, integrations from the Store do not work until you connect.</p>
        </div>
      )
    case 'integrations':
      return (
        <div className="mt-2 space-y-2">
          <p className="text-sm text-muted-foreground">
            Install what your first project needs: where your content comes from, and your machine translation engines.
          </p>
          <div className="flex items-center gap-3">
            <Button size="sm" onClick={() => go('integrations', '/integrations')} data-testid="get-started-open-integrations">Open Integrations</Button>
            <Button variant="ghost" size="sm" onClick={() => skip.mutate('integrations')} data-testid="get-started-nothing-to-install">Nothing to install</Button>
          </div>
        </div>
      )
  }
}
