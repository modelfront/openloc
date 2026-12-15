import { Mail } from 'lucide-react'
import { InviteDialog } from '../InviteDialog'
import { VendorOrgsCard } from '../VendorOrgsCard'

/**
 * The People tab's Vendors list. A vendor is its own org, linked to this one;
 * the invitee becomes its admin and invites their own team. Owner/admin,
 * customer orgs only: a vendor org has no vendors of its own.
 */
export function VendorsCard() {
  return (
    <>
      <VendorOrgsCard
        inviteAction={
          <InviteDialog
            title="Invite vendor"
            description="Creates an organization for the vendor. The person you invite becomes its admin and invites their own team."
            icon={<Mail />}
            roles={['admin']}
            emailLabel="Admin email"
            orgNameField={{ label: 'Vendor name', placeholder: 'Acme Translations' }}
            placeholder="admin@vendor.example.com"
            testIdPrefix="vendor-invite"
            guide="org.vendor_invite"
          />
        }
      />
    </>
  )
}
