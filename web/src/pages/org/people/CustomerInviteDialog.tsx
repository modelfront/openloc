import type { ReactNode } from 'react'
import { Mail } from 'lucide-react'
import { InviteDialog } from '../InviteDialog'

/**
 * The Customers list's Invite customer popup: the header's button, or, with
 * `email` and `trigger`, the Invite of a person who asked for Portal access.
 */
export function CustomerInviteDialog({ email, trigger }: {
  email?: string
  trigger?: (open: () => void) => ReactNode
}) {
  return (
    <InviteDialog
      title="Invite customer"
      description="The customer gets an email with a link to join. Customers use the translation portal and see their own projects under Projects."
      icon={<Mail />}
      roles={['customer']}
      placeholder="customer@example.com"
      testIdPrefix="customer-invite"
      guide="org.customer_invite"
      email={email}
      trigger={trigger}
    />
  )
}
