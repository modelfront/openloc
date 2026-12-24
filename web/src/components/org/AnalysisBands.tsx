import { useAttentionTarget } from '@/hooks/useAttention'
import { ORG_ANALYSIS_BANDS_KEY } from '@/pages/org/org-paths'
import { useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ChartColumn } from 'lucide-react'
import { Button, NOTHING_CHANGED_REASON } from '@/components/ui/button'
import { QueryBoundary } from '@/components/layout/QueryBoundary'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { AnalysisBandsList } from '@/components/settings/AnalysisBandsList'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { describeBands, sameSetup, type AnalysisBandsSetup } from '@/lib/analysis-bands'
import { queryKeys } from '@/lib/query-keys'
import { getOrgSettings, updateOrgSettings } from '../../api'

/** The organization's analysis bands and the weight of each, which every
 *  project and template without bands of its own follows. Owner/admin, like
 *  the whole tab. */
function AnalysisBandsSection() {
  const target = useAttentionTarget(ORG_ANALYSIS_BANDS_KEY)
  const queryClient = useQueryClient()
  const settingsQuery = useQuery({
    queryKey: queryKeys.orgSettings.general,
    queryFn: getOrgSettings,
  })
  // What is typed: a valid setup, null while it cannot be saved, undefined
  // when nothing was edited since the last save.
  const [typed, setTyped] = useState<AnalysisBandsSetup | null | undefined>(undefined)
  const save = useMutationWithToast({
    mutationFn: (setup: AnalysisBandsSetup) => updateOrgSettings({ analysis_bands: setup }),
    successMessage: 'Analysis bands saved',
    errorMessage: 'Failed to save analysis bands',
    invalidateKeys: [queryKeys.orgSettings.general, queryKeys.job.allLeverage],
    onSuccess: (updated) => {
      queryClient.setQueryData(queryKeys.orgSettings.general, updated)
      setTyped(undefined)
    },
  })

  return (
    <SettingsCard
      ref={settingsQuery.data ? target : undefined}
      title="Analysis bands"
      icon={<ChartColumn />}
      summary={settingsQuery.data && describeBands(settingsQuery.data.analysis_bands.fuzzy.map(f => f.min))}
      description="A band's weight is how much of its words count as weighted words. Analyses already run keep their bands and weights."
    >
      <QueryBoundary query={settingsQuery} what="analysis bands">{settings => {
        const saved = settings.analysis_bands
        const changed = typed != null && !sameSetup(typed, saved)
        return (<div className="max-w-md">
          <AnalysisBandsList value={saved} onEdit={setTyped} disabled={save.isPending} testId="org-analysis-bands" />
          <div className="mt-4 flex justify-end">
            <Button
              onClick={() => typed && save.mutate(typed)}
              disabled={save.isPending || !changed}
              disabledReason={typed === null ? 'Fix the bands first.' : changed ? undefined : NOTHING_CHANGED_REASON}
              data-testid="org-analysis-bands-save"
            >
              {save.isPending ? 'Saving…' : 'Save bands'}
            </Button>
          </div>
        </div>)
      }}</QueryBoundary>
    </SettingsCard>
  )
}

export default AnalysisBandsSection
