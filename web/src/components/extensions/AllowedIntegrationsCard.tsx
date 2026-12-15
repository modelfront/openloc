import { useQuery } from '@tanstack/react-query'
import { ShieldCheck } from 'lucide-react'
import { getExtensionPolicy, setExtensionPolicy, type ExtensionTier } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { loadFailure } from '@/lib/load-failure'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { ExtensionTierChip } from '@/components/ui/chip-presets'

const TIER_DESCRIPTIONS: Record<ExtensionTier, string> = {
  verified: 'From the Store, reviewed by OpenLoc.',
  sideloaded: 'A zip file uploaded here, not from the Store.',
}

/**
 * Which trust levels of integration the org may add, from the store or as a
 * zip: content connectors and QE/APE providers alike. The providers OpenLoc
 * comes with are always allowed. `canWrite` (owner/admin) changes it, and
 * each change saves at once; it decides what may be added from then on.
 */
export function AllowedIntegrationsCard({ canWrite }: { canWrite: boolean }) {
  const policyQuery = useQuery({ queryKey: queryKeys.extensionPolicy.all, queryFn: getExtensionPolicy })
  const failure = loadFailure(policyQuery)
  const save = useMutationWithToast({
    mutationFn: setExtensionPolicy,
    successMessage: 'Allowed integrations saved',
    errorMessage: 'Saving allowed integrations failed',
    invalidateKeys: [queryKeys.extensionPolicy.all],
  })
  const policy = policyQuery.data
  // The value being saved, so a second click builds on the first.
  const allowed = save.isPending && save.variables ? save.variables : policy?.allowed_tiers ?? []

  const toggle = (tier: ExtensionTier, on: boolean) => {
    const next = on ? [...allowed, tier] : allowed.filter(t => t !== tier)
    save.mutate((policy?.tiers ?? []).filter(t => next.includes(t)))
  }

  return (
    <SettingsCard
      title="Allowed integrations"
      icon={<ShieldCheck />}
      description="Which integrations owners and admins of this organization may add, by who vouches for them. The integrations OpenLoc comes with are always allowed, and added ones keep working when you change this."
      data-testid="extension-policy"
    >
      {policyQuery.isLoading ? (
        <LoadingPlaceholder size="sm" />
      ) : failure ? (
        <LoadFailed what="allowed integrations" error={failure.error} onRetry={failure.retry} />
      ) : (
        <div className="space-y-1" role="group" aria-label="Allowed integrations">
          {(policy?.tiers ?? []).map(tier => (
            <CheckboxField
              key={tier}
              checked={allowed.includes(tier)}
              onChange={on => toggle(tier, on)}
              disabled={!canWrite || save.isPending}
              label={<ExtensionTierChip tier={tier} />}
              description={TIER_DESCRIPTIONS[tier]}
              data-testid={`extension-policy-${tier}`}
            />
          ))}
        </div>
      )}
    </SettingsCard>
  )
}
