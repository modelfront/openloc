import { Navigate, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { getAuthConfig, getMe, listOrgs } from '../api'
import { queryKeys } from '../lib/query-keys'
import { SELECT_ORG_PATH } from '../lib/auth-paths'
import { nextFrom, withNext } from '../lib/safe-redirect'
import { usePageTitle } from '../hooks/usePageTitle'
import { useOtherRegion } from '../hooks/useOtherRegion'
import { CreateOrgCard } from '../components/CreateOrgCard'
import { JoinOrgCard, joinOrgTitle } from '../components/auth/JoinOrgCard'
import { OtherRegionCard, OTHER_REGION_TITLE } from '../components/auth/OtherRegionCard'
import { HostedAuthScreen } from '../components/auth/HostedAuthScreen'
import { SignedInAs } from '../components/auth/SignedInAs'
import { AuthLoadCard } from '@/components/auth/AuthLoadCard'

// Where a person with no organization lands after signing in: they create one
// (self-serve signup) or, when their email domain already has one, ask its
// admins to invite them. When the domain's organization is in another region
// and none is active here, they go there instead. Anyone who has an organization goes to the org picker.
export default function CreateOrgPage() {
  const [params] = useSearchParams()
  const orgs = useQuery({ queryKey: queryKeys.auth.orgs, queryFn: listOrgs })
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const config = useQuery({ queryKey: queryKeys.auth.config, queryFn: getAuthConfig })

  const hasOrg = !!orgs.data?.length
  const blocked = me.data?.signup_blocked
  const { instance: elsewhere, checking } = useOtherRegion(config, !!me.data && !!orgs.data && !hasOrg && blocked !== 'domain_taken')
  const loading = orgs.isLoading || me.isLoading || checking || hasOrg
  usePageTitle(loading ? null : elsewhere ? OTHER_REGION_TITLE : blocked ? joinOrgTitle(blocked) : 'Create your organization')

  if (hasOrg) return <Navigate to={withNext(SELECT_ORG_PATH, nextFrom(params))} replace />

  const failed = orgs.isError ? { what: 'organizations', query: orgs } : !loading && !me.data ? { what: 'account', query: me } : null
  return (
    <HostedAuthScreen config={config.data} account={<SignedInAs me={me.data} />}>
      <div className="w-full max-w-sm">
        {!loading && !failed && elsewhere ? (
          <OtherRegionCard instance={elsewhere} />
        ) : !loading && !failed && blocked && me.data ? (
          <JoinOrgCard block={blocked} me={me.data} hosted={!!config.data?.papers?.length || !!config.data?.hosting_region} />
        ) : (
          <div className="space-y-4">
            {loading || failed ? (
              <AuthLoadCard failed={failed} />
            ) : (
              <CreateOrgCard email={me.data?.email} />
            )}
          </div>
        )}
      </div>
    </HostedAuthScreen>
  )
}
