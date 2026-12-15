import { useQuery } from '@tanstack/react-query'
import { getMe } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { isManagerRole, isVendorOrg } from '@/lib/roles'
import type { VendorCompletion } from '@/components/CompleteStepDialog'

/**
 * Who completes a step in a vendor organization, for the Complete step
 * dialogs: undefined outside one. A vendor's linguist hands a step in; its
 * admins and project managers deliver it or hand it in too, and only deliver
 * a step already `handedIn`, starting from its linguist's `handInNote`.
 */
export function useVendorCompletion(handedIn = false, handInNote?: string | null): VendorCompletion | undefined {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  if (!isVendorOrg(me)) return undefined
  return { manager: isManagerRole(me?.role), clientName: me?.client_org_name ?? 'your client', handedIn, handInNote: handInNote ?? undefined }
}
