// Set up AI on the Start page: a key or the trial AI credit for the
// assistant, a key or the trial AI credit for translation, and what needs a
// look. The two credits are separate budgets: the assistant's finishes the
// step, translation's may come later.
import { Sparkles } from 'lucide-react'
import type { GetStartedStatus } from '@/api/get-started'
import { usd, type TrialAICreditUse } from '@/api/trial-ai-credit'
import { Button } from '@/components/ui/button'
import { TextLink } from '@/components/ui/text-link'
import { useGetStartedActions } from '@/hooks/useGetStarted'
import { translationMissing, translationUndecided, type Trip } from '@/lib/get-started'
import { Option, SkipButton, SkippedMark, STEP_BODY, TitleTick } from './StepOption'

const PROVIDERS = 'Claude, OpenAI, Gemini, Azure or Langdock.'

export function AIStep({ status, todo, current, go, openCredit }: {
  status: GetStartedStatus; todo: boolean
  /** The step to do now: the key it still waits for has the primary button. */
  current: boolean
  go: (t: Trip) => void; openCredit: (use: TrialAICreditUse) => void
}) {
  return (
    <div className={STEP_BODY}>
      <p className="text-sm text-muted-foreground">
        AI answers in the chat here and translates in projects. You set it up for the whole team: without it, project managers cannot use AI either.
      </p>
      {(!todo || status.assistant_key_rejected) && <AINotice status={status} />}
      <AssistantKeyOption status={status} current={current && todo} go={go} openCredit={openCredit} />
      <TranslationKeyOption status={status} current={current && !todo} go={go} openCredit={openCredit} />
    </div>
  )
}

/** The finished step starts open while translation is neither set up nor skipped, or something does not work as set up. */
export const aiNeedsLook = (s: GetStartedStatus): boolean =>
  translationUndecided(s) || aiNotices(s).length > 0

function assistantKeyAdded(s: GetStartedStatus): boolean {
  const step = s.steps.find(st => st.id === 'ai')
  return !!s.assistant_key_rejected || (step?.state === 'done' && step.detail !== 'trial_ai_credit')
}

const aiNotices = (s: GetStartedStatus): string[] => [assistantNotice(s), translationNotice(s)].filter(l => l !== undefined)

/** What keeps the assistant or AI translation from working as set up; nothing while all is well. */
function AINotice({ status }: { status: GetStartedStatus }) {
  const lines = aiNotices(status)
  if (lines.length === 0) return null
  return (
    <div className="space-y-1 text-sm text-muted-foreground" data-testid="get-started-ai-notice">
      {lines.map(l => <p key={l}>{l}</p>)}
    </div>
  )
}

function assistantNotice({ assistant_ready, assistant_key_rejected }: GetStartedStatus) {
  if (!assistant_key_rejected) return assistant_ready ? undefined : 'The AI assistant is off: it has no working key or credit.'
  // The chat starts on the own key while there is one; the credit is a choice in it.
  return assistant_ready
    ? 'The provider rejected your assistant key. Until you fix it, choose the trial AI credit in the chat.'
    : 'The AI assistant is off: the provider rejected its key. Check it on Integrations.'
}

function translationNotice({ translation_ready, translation_provider, translation_key_rejected, translation_on_credit, trial_ai_credit_translation_used_up }: GetStartedStatus) {
  if (!translation_provider && trial_ai_credit_translation_used_up) return 'AI cannot translate: the free credit for translation is used up. Add your own key for translation.'
  if (translation_ready && translation_on_credit) {
    const needs = translation_key_rejected ? ' The provider rejected your key: check it on Integrations.'
      : translation_provider === 'azure' ? ' An Azure key needs a deployment, listed on Integrations.' : ''
    return `AI translates on the trial AI credit until your own key takes over.${needs}`
  }
  if (translation_ready || !translation_provider) return undefined
  if (translation_key_rejected) return 'AI cannot translate: the provider rejected your key. Check it on Integrations.'
  // An Azure key has no model until a deployment is listed.
  return 'AI cannot translate yet: list a deployment for your Azure key on Integrations.'
}

/** US cents as the Start page says them: "$10", "$6.40". */
const dollars = (cents: number): string => usd(cents).replace(/^US/, '')

/** A credit's limit in cents; 0 while that credit is not offered. */
const creditLimit = (s: GetStartedStatus, use: TrialAICreditUse): number =>
  (use === 'assistant' ? s.trial_ai_credit_cents : s.trial_ai_credit_translation_cents) ?? 0

/** A credit's limit as the page says it: "$10". */
export const creditAmount = (s: GetStartedStatus, use: TrialAICreditUse): string => dollars(creditLimit(s, use))

/** The server's answer: what is spent is rounded up, so cents alone would say it too early. */
export const creditUsedUp = (s: GetStartedStatus, use: TrialAICreditUse): boolean =>
  !!(use === 'assistant' ? s.trial_ai_credit_assistant_used_up : s.trial_ai_credit_translation_used_up)

/** What is left of a credit's budget: "$6.40 of $10 left". */
export function creditLeft(s: GetStartedStatus, use: TrialAICreditUse): string {
  const spent = (use === 'assistant' ? s.trial_ai_credit_assistant_spent_cents : s.trial_ai_credit_translation_spent_cents) ?? 0
  return `${dollars(Math.max(creditLimit(s, use) - spent, 0))} of ${dollars(creditLimit(s, use))} left`
}

/** One of the two credits, beside its key's buttons: one short line that opens its dialog. */
function TrialCredit({ status, on, hasKey, use, openCredit }: {
  status: GetStartedStatus; on: boolean; hasKey: boolean; use: TrialAICreditUse; openCredit: (use: TrialAICreditUse) => void
}) {
  const link = (text: string) => <TextLink onClick={() => openCredit(use)} underlined>{text}</TextLink>
  return (
    <p className="px-2 text-xs text-muted-foreground" data-testid={`get-started-trial-${use}`}>
      {on ? <>{creditUsedUp(status, use) ? `${creditAmount(status, use)} free credit used up. ` : `You added ${creditAmount(status, use)} free credit. `}{link('Manage')}</>
        : <>{!hasKey && 'No key? '}{link(`${creditAmount(status, use)} free credit`)}</>}
    </p>
  )
}

/** The app's icon for AI, as in the left menu. */
const AI_ICON = <Sparkles className="size-4 shrink-0 text-muted-foreground" aria-hidden />

function AssistantKeyOption({ status, current, go, openCredit }: { status: GetStartedStatus; current: boolean; go: (t: Trip) => void; openCredit: (use: TrialAICreditUse) => void }) {
  const added = assistantKeyAdded(status)
  return (
    <Option
      title="Add your AI key for the assistant"
      badge={status.assistant_ready ? <TitleTick /> : undefined}
      icon={AI_ICON}
      testId="get-started-own-key"
      action={<>
        <Button variant={current ? 'default' : 'outline'} size="sm" onClick={() => go('ai-key')} data-testid="get-started-add-key">{added ? 'Manage keys' : 'Add a key'}</Button>
        {!!status.trial_ai_credit_cents && (
          <TrialCredit status={status} on={!!status.trial_ai_credit_assistant_on} hasKey={added} use="assistant" openCredit={openCredit} />
        )}
      </>}
    >
      For the chat here. {PROVIDERS}
    </Option>
  )
}

function TranslationKeyOption({ status, current, go, openCredit }: { status: GetStartedStatus; current: boolean; go: (t: Trip) => void; openCredit: (use: TrialAICreditUse) => void }) {
  const added = !!status.translation_provider
  const { skip } = useGetStartedActions()
  return (
    <Option
      title="Add your AI key for translation"
      badge={status.translation_ready ? <TitleTick /> : translationMissing(status) && status.translation_skipped ? <SkippedMark /> : undefined}
      icon={AI_ICON}
      testId="get-started-translation-key"
      action={<>
        <Button variant={current ? 'default' : 'outline'} size="sm" onClick={() => go('translation-key')} data-testid="get-started-add-translation-key">{added ? 'Manage keys' : 'Add a key'}</Button>
        {!!status.trial_ai_credit_translation_cents && (
          <TrialCredit status={status} on={!!status.trial_ai_credit_translation_on} hasKey={added} use="translation" openCredit={openCredit} />
        )}
        {translationUndecided(status) && (
          <SkipButton onClick={() => skip.mutate('translation')} disabled={skip.isPending} testId="get-started-skip-translation" />
        )}
      </>}
    >
      AI translates and checks files in your projects. It can be the same key as the assistant’s. You can also set it up later.
    </Option>
  )
}
