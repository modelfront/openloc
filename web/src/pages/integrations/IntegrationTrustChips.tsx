import { ExtensionTierChip, IntegrationBuiltInChip, PreinstalledChip, SourceReviewedChip } from '@/components/ui/chip-presets'
import type { IntegrationRow } from '@/lib/integrations'

/** Who vouches for an integration and where it comes from, in the Store's order. */
export function IntegrationTrustChips({ row }: { row: Pick<IntegrationRow, 'tier' | 'sourceReviewed' | 'preinstalled' | 'types'> }) {
  return (
    <>
      {row.tier && <ExtensionTierChip tier={row.tier} />}
      {row.sourceReviewed && <SourceReviewedChip />}
      {row.preinstalled && <PreinstalledChip />}
      {row.types.includes('assistant') && <IntegrationBuiltInChip />}
    </>
  )
}
