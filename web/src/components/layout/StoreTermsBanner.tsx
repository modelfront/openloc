import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ScrollText } from 'lucide-react'
import { acceptChangedPapers, getMe, getStoreTermsStatus } from '@/api'
import { paperNames } from '@/components/store-terms/PapersConsent'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { isAdminRole } from '@/lib/roles'
import { SessionBanner, SessionBannerAction } from './SessionBanner'

/**
 * For owners and admins while the Store changed a paper the organization
 * accepted (the Store Terms; on a server we host and share, also the hosted
 * papers): the names link to the new text, and Accept takes it for the whole
 * organization. It blocks nothing, and nobody else sees it.
 */
export function StoreTermsBanner() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const admin = isAdminRole(me?.role) && !me?.impersonating
  const { data: status } = useQuery({ queryKey: queryKeys.storeTerms, queryFn: getStoreTermsStatus, enabled: admin })
  const changed = status?.changed ?? []
  const qc = useQueryClient()
  const accept = useMutationWithToast({
    mutationFn: () => acceptChangedPapers(changed),
    successMessage: 'Terms accepted',
    errorMessage: 'The terms could not be accepted',
    invalidateKeys: [queryKeys.storeTerms],
    // A newer version in the meantime: the banner shows it.
    onError: () => { void qc.invalidateQueries({ queryKey: queryKeys.storeTerms }) },
  })
  if (!admin || changed.length === 0) return null
  return (
    <SessionBanner
      icon={ScrollText}
      data-testid="store-terms-banner"
      action={<SessionBannerAction onClick={() => { if (!accept.isPending) accept.mutate() }}>Accept</SessionBannerAction>}
    >
      {changed.length === 1 ? 'A new version of' : 'New versions of'} {paperNames(changed, 'inherit')} {changed.length === 1 ? 'is' : 'are'} in force. Accept {changed.length === 1 ? 'it' : 'them'} for your organization.
    </SessionBanner>
  )
}
