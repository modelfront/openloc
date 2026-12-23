import { useQuery } from '@tanstack/react-query'
import { Languages } from 'lucide-react'
import { listOrgs } from '@/api'
import { AuthCard, AuthScreen, SignOutButton } from '@/components/auth/AuthCard'
import { TextLink } from '@/components/ui/text-link'
import { usePageTitle } from '@/hooks/usePageTitle'
import { SELECT_ORG_PATH } from '@/lib/auth-paths'
import { queryKeys } from '@/lib/query-keys'

/**
 * All that a linguist, or anyone in a vendor organization, sees on the
 * Portal's host. A person with another organization can still open that one,
 * where they may be a customer.
 */
export default function PortalUnavailablePage() {
  usePageTitle('Portal')
  const { data: orgs } = useQuery({ queryKey: queryKeys.auth.orgs, queryFn: listOrgs })
  return (
    <AuthScreen>
      <div className="w-full max-w-sm space-y-4" data-testid="portal-unavailable">
        <AuthCard icon={<Languages />} title="The Portal is not available for your role.">
          {(orgs?.length ?? 0) > 1 && (
            <p className="text-sm"><TextLink to={SELECT_ORG_PATH}>Open another organization</TextLink></p>
          )}
        </AuthCard>
        <SignOutButton />
      </div>
    </AuthScreen>
  )
}
