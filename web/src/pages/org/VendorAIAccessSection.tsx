import { useState } from 'react'
import { Switch } from '@/components/ui/switch'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { setVendorAIAccess, type VendorAIAccess, type VendorOrg } from '../../api'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { AI_SWITCHES, withEditsRule } from './vendor-switches'

/**
 * What this org lets one of its vendor orgs do with AI channels, in the
 * vendor's page: one switch each, saved as it changes. Editing is off and
 * locked while both channels are off. Owner/admin, like the page.
 */
export function VendorAIAccessSection({ org }: { org: VendorOrg }) {
  // The last saved switches. Each save builds on them, not on the list row,
  // which refetches only after the save returns.
  const [saved, setSaved] = useState(org.ai_access)
  const save = useMutationWithToast({
    mutationFn: (access: VendorAIAccess) => setVendorAIAccess(org.id, access),
    successMessage: 'AI access updated',
    errorMessage: 'Failed to update AI access',
    invalidateKeys: [queryKeys.vendorOrgs.all],
    onSuccess: setSaved,
  })
  const access = withEditsRule(save.isPending && save.variables ? save.variables : saved)
  const noChannel = !access.mcp && !access.assistant
  return (
    <SettingsCard title="AI access">
      <div className="mt-2 space-y-3">
        {AI_SWITCHES.map(s => {
          const locked = s.key === 'edits' && noChannel
          return (
            <label key={s.key} className={`flex items-center gap-3 ${locked ? 'cursor-not-allowed' : 'cursor-pointer'}`}>
              <Switch
                checked={access[s.key]}
                onCheckedChange={checked => save.mutate(withEditsRule({ ...saved, [s.key]: checked }))}
                disabled={save.isPending || locked}
                aria-label={s.label}
                data-testid={`vendor-ai-${s.key}`}
              />
              <span className={`flex items-center gap-1.5 text-sm font-medium ${locked ? 'text-gray-400 dark:text-gray-500' : 'text-gray-900 dark:text-gray-100'}`}>
                <s.Icon className="size-4 shrink-0" aria-hidden="true" />
                {s.label}
              </span>
            </label>
          )
        })}
      </div>
    </SettingsCard>
  )
}
