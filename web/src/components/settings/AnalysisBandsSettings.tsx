// The Analysis card of the project and template settings: follow the
// organization's analysis bands and weights, or set the row's own. The
// settings editor saves each change like its other settings.
import { useQuery } from '@tanstack/react-query'
import { getOrgSettings } from '@/api'
import { useState } from 'react'
import { SlidersHorizontal, Building2, ExternalLink } from 'lucide-react'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import { getMe } from '@/api/auth'
import { isAdminRole, isVendorOrg } from '@/lib/roles'
import { NEW_TAB_ATTRS } from '@/lib/new-tab'
import { ORG_ANALYSIS_BANDS_PATH } from '@/pages/org/org-paths'
import { AnalysisBandsList, AnalysisBandsPreview } from '@/components/settings/AnalysisBandsList'
import { describeWeightedBands, type AnalysisBandsSetup } from '@/lib/analysis-bands'
import { queryKeys } from '@/lib/query-keys'

export function AnalysisBandsSettings({ value, onChange, disabled, readOnly = false }: {
  /** The row's own bands and weights; null follows the organization's. */
  value: AnalysisBandsSetup | null
  onChange: (bands: AnalysisBandsSetup | null) => void
  disabled: boolean
  /** A portal customer's view: the organization's settings are not theirs to
   *  read, so its bands go unnamed. */
  readOnly?: boolean
}) {
  const org = useQuery({ queryKey: queryKeys.orgSettings.general, queryFn: getOrgSettings, enabled: !readOnly })
  const orgBands = readOnly ? undefined : org.data?.analysis_bands
  const follows = value === null
  const [expanded, setExpanded] = useState(false)
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe, enabled: follows && !readOnly })
  return (
    <div className="bg-card rounded-lg border border-gray-200 dark:border-gray-800 p-4 space-y-4" data-testid="analysis-bands-settings">
      <ChoiceToggle
        tone="primary"
        aria-label="Analysis bands"
        data-testid="analysis-mode"
        value={follows ? 'default' : 'custom'}
        options={[
          { value: 'default', label: 'Default analysis', icon: Building2, disabled },
          { value: 'custom', label: 'Custom weights and bands', icon: SlidersHorizontal, disabled: disabled || (follows && !orgBands) },
        ]}
        onChange={mode => {
          if (mode === 'default') {
            if (follows) setExpanded(open => !open)
            else onChange(null)
          } else if (follows && orgBands) onChange(orgBands)
        }}
      />
      {follows && orgBands && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
          <DisclosureToggle open={expanded} onToggle={() => setExpanded(!expanded)} className="text-left font-normal text-muted-foreground">
            {describeWeightedBands(orgBands)}
          </DisclosureToggle>
          {isAdminRole(me?.role) && !isVendorOrg(me) && (
            <a href={ORG_ANALYSIS_BANDS_PATH} {...NEW_TAB_ATTRS}
              className="inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground hover:underline">
              Edit organization default <ExternalLink className="size-3" aria-hidden />
            </a>
          )}
        </div>
      )}
      {follows && !readOnly && org.isError && <p role="alert">Could not load the default analysis bands.</p>}
      {follows && expanded && orgBands && <AnalysisBandsPreview value={orgBands} />}
      {value && <AnalysisBandsList value={value} onChange={onChange} disabled={disabled} />}
    </div>
  )
}
