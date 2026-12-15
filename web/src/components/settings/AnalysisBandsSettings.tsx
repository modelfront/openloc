// The Analysis card of the project and template settings: follow the
// organization's analysis bands and weights, or set the row's own. The
// settings editor saves each change like its other settings.
import { useQuery } from '@tanstack/react-query'
import { getOrgSettings } from '@/api'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { HelpTip } from '@/components/ui/help-tip'
import { AnalysisBandsList } from '@/components/settings/AnalysisBandsList'
import { describeWeightedBands, type AnalysisBandsSetup } from '@/lib/analysis-bands'
import { queryKeys } from '@/lib/query-keys'

export function AnalysisBandsSettings({ value, onChange, disabled, readOnly = false, entity }: {
  /** The row's own bands and weights; null follows the organization's. */
  value: AnalysisBandsSetup | null
  onChange: (bands: AnalysisBandsSetup | null) => void
  disabled: boolean
  /** A portal customer's view: the organization's settings are not theirs to
   *  read, so its bands go unnamed. */
  readOnly?: boolean
  entity: 'project' | 'template'
}) {
  const org = useQuery({ queryKey: queryKeys.orgSettings.general, queryFn: getOrgSettings, enabled: !readOnly })
  const orgBands = org.data?.analysis_bands
  const follows = value === null
  return (
    <div className="bg-card rounded-lg border border-gray-200 dark:border-gray-800 p-4 space-y-4" data-testid="analysis-bands-settings">
      <h3 className="flex items-center gap-1.5 text-sm font-medium text-gray-700 dark:text-gray-300">
        Analysis
        <HelpTip text={`The bands of the analyses of this ${entity}, and how much of each band's words count as weighted words. A change applies to analyses run afterwards.`} />
      </h3>
      <CheckboxField
        checked={follows}
        // Leaving the organization's bands starts from them.
        onChange={checked => onChange(checked ? null : (orgBands ?? null))}
        disabled={disabled || (follows && !orgBands)}
        data-testid="analysis-bands-follow-org"
        label="Use the organization's analysis bands"
        description={orgBands && describeWeightedBands(orgBands)}
      />
      {!follows && <AnalysisBandsList value={value} onChange={onChange} disabled={disabled} />}
    </div>
  )
}
