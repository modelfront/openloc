import { setVendorLinguistComments, type VendorOrg } from '../../api'
import { VendorSwitchSection } from './VendorSwitchSection'
import { LINGUIST_COMMENTS_SWITCH } from './vendor-switches'

/**
 * Whether the linguists of one of this org's vendor orgs may write comments
 * this org reads, in the vendor's page: one switch, saved as it changes.
 * Off, only the vendor's admins and project managers may. Owner/admin, like
 * the page.
 */
export function VendorLinguistCommentsSection({ org }: { org: VendorOrg }) {
  return (
    <VendorSwitchSection
      title="Comments"
      item={LINGUIST_COMMENTS_SWITCH}
      value={org.linguist_comments}
      save={allowed => setVendorLinguistComments(org.id, allowed)}
      successMessage="Comments updated"
      errorMessage="Failed to update comments"
      hint="The vendor’s linguists can share comment threads with you and reply in threads you read. When off, only its admins and project managers can."
      testId="vendor-linguist-comments"
    />
  )
}
