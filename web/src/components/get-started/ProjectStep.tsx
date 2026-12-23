// Create your first project on the Start page: by asking the assistant, or on
// the New project page while the assistant is off.
import { useNavigate } from 'react-router-dom'
import type { GetStartedStatus } from '@/api/get-started'
import { Button } from '@/components/ui/button'
import { useAskForFirstProject, useGetStartedActions } from '@/hooks/useGetStarted'
import { Actions, DoneMark, SkipButton, STEP_BODY } from './StepOption'

/** What AI translation waits for; hasKey: the key is there but cannot run. */
function translationNeeds(manager: boolean, hasKey: boolean) {
  if (manager) return `ask an admin to ${hasKey ? 'fix the' : 'add an'} AI key for translation`
  return hasKey ? 'your key for translation does not work, see Set up AI' : 'add an AI key for translation in Set up AI'
}

/** current: the step to do now, whose button is the primary one; todo: neither done nor skipped. */
export function ProjectStep({ status, done, todo, current }: { status: GetStartedStatus; done: boolean; todo: boolean; current: boolean }) {
  const navigate = useNavigate()
  const ask = useAskForFirstProject()
  const manager = status.audience === 'manager'
  const { skip } = useGetStartedActions()
  const skipButton = todo && !manager && (
    <SkipButton onClick={() => skip.mutate('project')} disabled={skip.isPending} testId="get-started-skip-project" />
  )
  const main = current ? 'default' : 'outline'
  const newProject = (
    <Button variant={main} size="sm" onClick={() => navigate('/projects/new')} data-testid="get-started-new-project">New project</Button>
  )
  const askAssistant = (
    <Button variant={main} size="sm" onClick={() => ask.mutate()} disabled={ask.isPending} data-testid="get-started-ask">Ask the assistant</Button>
  )
  const asking = (
    <p className="text-xs text-muted-foreground">Ask the assistant puts a ready message in the chat and switches it to Allow write, so the assistant can create the project. Send it, then answer with your languages and files.</p>
  )
  if (done) {
    return (
      <div className="mt-2 space-y-2" data-testid="get-started-project-done">
        <Actions>{status.assistant_ready && askAssistant}{newProject}<DoneMark>Created</DoneMark></Actions>
        {status.assistant_ready && asking}
      </div>
    )
  }
  return (
    <div className={STEP_BODY}>
      <p className="text-sm text-muted-foreground" data-testid="get-started-project-how">
        {status.translation_ready
          ? status.ai_review
            ? 'AI translates your files and checks them in one Hybrid step (QE + APE). A person finishes each file.'
            : 'AI translates your files, then people translate and review them.'
          : `People translate your files, then review them. AI cannot translate yet: ${translationNeeds(manager, !!status.translation_provider)}.`}
      </p>
      {status.assistant_ready ? (
        <>
          {status.has_project && todo && (
            <p className="text-sm text-muted-foreground" data-testid="get-started-project-by-hand">You already have a project. This step is done when the assistant creates one.</p>
          )}
          <Actions>{askAssistant}{skipButton}</Actions>
          {asking}
        </>
      ) : (
        <>
          <Actions>{newProject}{skipButton}</Actions>
          <p className="text-xs text-muted-foreground" data-testid="get-started-waiting">
            {manager ? `The AI assistant waits for an admin to ${status.assistant_key_rejected ? 'fix its' : 'add an'} AI key.` : 'The AI assistant is off, so you create this one yourself.'}
          </p>
        </>
      )}
    </div>
  )
}
