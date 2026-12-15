import { Power } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { queryKeys } from '../../lib/query-keys'

/**
 * Enable for a member a vendor org disabled, in the member dialog and in a
 * vendor's window, and for a whole vendor org its client turned off. The
 * lists reload; onEnabled updates the window.
 */
export function EnableAccessButton({ email, enable, onEnabled, label = 'Enable', successMessage, invalidateKeys = [] }: {
  /** Who gets access back: a member's email or a vendor org's name. */
  email: string
  enable: () => Promise<unknown>
  onEnabled?: () => void
  label?: string
  successMessage?: string
  /** Keys to reload besides the Members and Vendors lists. */
  invalidateKeys?: readonly (readonly unknown[])[]
}) {
  const mut = useMutationWithToast({
    mutationFn: enable,
    successMessage: successMessage ?? `${email} can use the organization again`,
    errorMessage: 'Failed to enable access',
    invalidateKeys: [queryKeys.members.all, queryKeys.vendorOrgs.all, ...invalidateKeys],
    onSuccess: () => onEnabled?.(),
  })
  return (
    <Button
      type="button"
      size="xs"
      variant="outline"
      // Solid in dark mode too: the outline's own fill is see-through, and
      // the button sits on a disabled person's yellow tint.
      className="dark:bg-card dark:hover:bg-muted"
      startIcon={<Power />}
      loading={mut.isPending}
      onClick={() => mut.mutate()}
      aria-label={`${label} ${email}`}
    >
      {label}
    </Button>
  )
}
