// The Analysis card of the project and template settings: follow the
// organization's analysis bands and weights, or set the row's own. The
// settings editor saves each change like its other settings.
import { useQuery } from '@tanstack/react-query'
import { getOrgSettings } from '@/api'
import { useState } from 'react'
import { SlidersHorizontal, Building2 } from 'lucide-react'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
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
  const orgBands = readOnly ? undefined : org.data?.analysis_bands
  const follows = value === null
  const [expanded, setExpanded] = useState(false)
  const bands = value ?? orgBands
  return (
    <div className="bg-card rounded-lg border border-gray-200 dark:border-gray-800 p-4 space-y-4" data-testid="analysis-bands-settings">
      <h3 className="flex items-center gap-1.5 text-sm font-medium text-gray-700 dark:text-gray-300">
        Analysis
        <HelpTip text={`The bands of the analyses of this ${entity}, and how much of each band's words count as weighted words. A change applies to analyses run afterwards.`} />
      </h3>
      <ChoiceToggle
        tone="primary"
        aria-label="Analysis bands"
        data-testid="analysis-mode"
        value={follows ? 'default' : 'custom'}
        options={[
          { value: 'default', label: 'Default', icon: Building2, disabled },
          { value: 'custom', label: 'Custom', icon: SlidersHorizontal, disabled: disabled || (follows && !orgBands) },
        ]}
        onChange={mode => {
          if (mode === 'default') {
            if (follows) setExpanded(open => !open)
            else onChange(null)
          } else if (follows && orgBands) onChange(orgBands)
        }}
      />
      {follows && orgBands && (
        <div>
          <DisclosureToggle open={expanded} onToggle={() => setExpanded(!expanded)} summary={<span>{describeWeightedBands(orgBands)}</span>}>
            {expanded ? 'Hide default bands' : 'Show default bands'}
          </DisclosureToggle>
        </div>
      )}
      {follows && !readOnly && org.isError && <p role="alert">Could not load the default analysis bands.</p>}
      {bands && (!follows || expanded) && (
        <AnalysisBandsList key={follows ? 'default' : 'custom'} value={bands} onChange={follows ? undefined : onChange} disabled={disabled || follows} />
      )}
    </div>
  )
}
