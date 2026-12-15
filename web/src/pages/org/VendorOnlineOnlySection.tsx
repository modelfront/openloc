import { setVendorOnlineOnly, type VendorOrg } from '../../api'
import { VendorSwitchSection } from './VendorSwitchSection'
import { ONLINE_ONLY_SWITCH } from './vendor-switches'

/**
 * Whether one of this org's vendor orgs works its tasks online only, in the
 * vendor's page: one switch, saved as it changes. Owner/admin, like the
 * page.
 */
export function VendorOnlineOnlySection({ org }: { org: VendorOrg }) {
  return (
    <VendorSwitchSection
      title="File access"
      item={ONLINE_ONLY_SWITCH}
      value={org.online_only}
      save={onlineOnly => setVendorOnlineOnly(org.id, onlineOnly)}
      successMessage="File access updated"
      errorMessage="Failed to update file access"
      hint="The vendor works in the CAT editor only. It can’t download files, the bilingual XLIFF or the QA report, or update from an XLIFF."
      testId="vendor-online-only"
    />
  )
}
