import { usd } from '@/api/trial-ai-credit'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { Chip } from '@/components/ui/chip'
import { Switch } from '@/components/ui/switch'
import { useSetTrialAICredit, useTrialAICredit } from '@/hooks/useTrialAICredit'
import { TRIAL_AI_CREDIT_TEXT } from '@/lib/get-started'

/**
 * The assistant's trial AI credit on the Assistant's integration page, while the
 * organization is offered it: the switch (owner/admin) and what is left.
 */
export function TrialAICreditCard({ canWrite }: { canWrite: boolean }) {
  const { data } = useTrialAICredit()
  const set = useSetTrialAICredit()
  if (!data?.assistant.offered) return null
  const { limit_cents: limit, spent_cents: spent } = data.assistant
  const left = Math.max(limit - spent, 0)
  return (
    <SettingsCard
      title="Trial AI credit"
      info={<Chip size="small">Trial only</Chip>}
      summary={<span className="text-sm text-muted-foreground" data-testid="trial-ai-credit-left">{`${usd(left)} of ${usd(limit)} left`}</span>}
      action={
        <Switch
          checked={data.assistant.on}
          onCheckedChange={on => set.mutate({ use: 'assistant', on })}
          disabled={!canWrite || set.isPending}
          aria-label="Trial AI credit"
          data-testid="trial-ai-credit-switch"
        />
      }
      description={TRIAL_AI_CREDIT_TEXT}
      className="mb-6"
      data-testid="trial-ai-credit"
    />
  )
}
