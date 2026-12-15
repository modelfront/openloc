import { SettingsCard } from '@/components/layout/SettingsCard'
import type { VendorOrg } from '../../api'
import { MemberLimitsFields, useLimitOptions, type LimitIds } from './MemberLimitsFields'

/**
 * The steps and domains one of this org's vendor orgs may take, on the
 * vendor's page: Any by default, saved with the page's Save. Its admins
 * give their people only what is allowed here. Owner/admin, like the page.
 */
export function VendorLimitsSection({ org, value, onChange, disabled }: {
  org: VendorOrg
  value: LimitIds
  onChange: (limits: LimitIds) => void
  disabled?: boolean
}) {
  const options = useLimitOptions(false)
  return (
    <SettingsCard title="Steps and domains">
      <p className="mt-1 text-xs text-gray-500 dark:text-gray-400">
        The vendor takes only tasks of these steps and domains. Its admins can give their people only what is allowed here.
      </p>
      {options && (
        <div className="mt-2">
          <MemberLimitsFields value={value} onChange={onChange} options={options} current={org.limits} disabled={disabled} testIdPrefix="vendor-org" />
        </div>
      )}
    </SettingsCard>
  )
}
