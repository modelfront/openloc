import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { SettingsCard } from '@/components/layout/SettingsCard'
import ConfirmDialog from '@/components/ConfirmDialog'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { isVendorOrg } from '@/lib/roles'
import { deleteCurrentOrg, deleteOrgWarning, getMe } from '../../api'

/**
 * The owner deletes the organization. Hidden for everyone else, and in the
 * Playground, a test organization, a vendor organization and while a platform
 * operator views the organization. Stays usable in a read-only organization:
 * deleting is one of the writes the server still takes there.
 */
export function DeleteOrgSection() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const [open, setOpen] = useState(false)
  const remove = useMutationWithToast({
    mutationFn: deleteCurrentOrg,
    // The page reloads at once, so a toast would not be seen.
    successMessage: () => null,
    errorMessage: 'Could not delete the organization',
    // The org is gone for its members: a full load drops every cached query,
    // and the org picker comes next.
    onSuccess: () => window.location.assign('/select-org'),
  })

  const shown = me?.role === 'owner' && !me.demo && me.test_of == null && !isVendorOrg(me) && !me.impersonating
  if (!shown) return null
  const org = me.tenant_name ?? 'The organization'

  return (
    <SettingsCard
      title="Delete organization"
      icon={<Trash2 />}
      description="Deletes the organization for every member, with its test organization and its vendor organizations. You cannot undo this."
    >
      <Button variant="destructive" size="sm" onClick={() => setOpen(true)} disabled={remove.isPending}>
        Delete organization
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title="Delete organization?"
        description={deleteOrgWarning(org)}
        actionLabel="Delete organization"
        onConfirm={() => remove.mutate()}
      />
    </SettingsCard>
  )
}
