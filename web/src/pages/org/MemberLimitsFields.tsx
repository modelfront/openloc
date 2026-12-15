import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import { MultiCombobox } from '@/components/ui/combobox'
import { FormField } from '@/components/ui/form-field'
import {
  getVendorLimitOptions,
  listLabels,
  listStepDefinitions,
  type AssigneeLimits,
  type Label,
  type LimitValue,
} from '../../api'
import { queryKeys } from '../../lib/query-keys'

/** A set of limits by id: an empty list means any. */
export interface LimitIds {
  steps: number[]
  domains: number[]
}

export const limitIds = (l: AssigneeLimits | undefined): LimitIds => ({
  steps: (l?.steps ?? []).map(v => v.id),
  domains: (l?.domains ?? []).map(v => v.id),
})

const sameIds = (a: number[], b: number[]) => a.length === b.length && a.every(id => b.includes(id))

/** Same steps and domains, in any order. */
export const sameLimits = (a: LimitIds, b: LimitIds) => sameIds(a.steps, b.steps) && sameIds(a.domains, b.domains)

/** The steps and domains a picker offers. */
export interface LimitOptions {
  steps: LimitValue[]
  domains: LimitValue[]
}

/** The built-in Domain label. */
const isDomainLabel = (l: Label) => l.system_key === 'domain'

/**
 * What a member's or a vendor org's limits may hold. In a client org: the
 * step library's steps a person works (human, hybrid) and the Domain label's
 * values. In a vendor org: only what its client allows it.
 */
export function useLimitOptions(vendor: boolean): LimitOptions | undefined {
  const steps = useQuery({ queryKey: queryKeys.stepDefinitions.all, queryFn: listStepDefinitions, enabled: !vendor })
  const labels = useQuery({ queryKey: queryKeys.labels.all, queryFn: listLabels, enabled: !vendor })
  const vendorOptions = useQuery({ queryKey: queryKeys.vendorWork.limitOptions, queryFn: getVendorLimitOptions, enabled: vendor })
  return useMemo(() => {
    if (vendor) return vendorOptions.data
    if (!steps.data || !labels.data) return undefined
    return {
      steps: steps.data.filter(s => s.step_type === 'human' || s.step_type === 'hybrid').map(s => ({ id: s.id, name: s.name })),
      domains: (labels.data.find(isDomainLabel)?.values ?? []).map(v => ({ id: v.id, name: v.value })),
    }
  }, [vendor, vendorOptions.data, steps.data, labels.data])
}

/** The options, plus any current value they no longer hold, so its chip still names it. */
function toOptions(offered: LimitValue[], current: LimitValue[]) {
  const all = [...offered, ...current.filter(c => !offered.some(o => o.id === c.id))]
  return all.map(v => ({ value: String(v.id), label: v.name }))
}

/**
 * The Steps and Domains fields of a member or a vendor org: several values,
 * or Any step / Any domain, which stands alone (an empty list).
 */
export function MemberLimitsFields({ value, onChange, options, current, disabled, testIdPrefix }: {
  value: LimitIds
  onChange: (value: LimitIds) => void
  options: LimitOptions
  /** The saved limits, so a value no longer offered keeps its name. */
  current?: AssigneeLimits
  disabled?: boolean
  /** `member` → `member-steps`, `member-domains`. */
  testIdPrefix: string
}) {
  const stepOptions = useMemo(() => toOptions(options.steps, current?.steps ?? []), [options.steps, current?.steps])
  const domainOptions = useMemo(() => toOptions(options.domains, current?.domains ?? []), [options.domains, current?.domains])
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <FormField label="Steps">
        <MultiCombobox
          wrap
          anyLabel="Any step"
          value={value.steps.map(String)}
          onChange={picked => onChange({ ...value, steps: picked.map(Number) })}
          options={stepOptions}
          disabled={disabled}
          className="w-full"
          aria-label="Steps"
          data-testid={`${testIdPrefix}-steps`}
        />
      </FormField>
      <FormField label="Domains">
        <MultiCombobox
          wrap
          anyLabel="Any domain"
          value={value.domains.map(String)}
          onChange={picked => onChange({ ...value, domains: picked.map(Number) })}
          options={domainOptions}
          disabled={disabled}
          className="w-full"
          aria-label="Domains"
          data-testid={`${testIdPrefix}-domains`}
        />
      </FormField>
    </div>
  )
}
