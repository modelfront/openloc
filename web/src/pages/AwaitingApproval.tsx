import { useEffect, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Navigate } from 'react-router-dom'
import { Clock } from 'lucide-react'
import { getAuthConfig, getMe, START_TRIAL_PATH } from '../api'
import { isPortalHost } from '../lib/portal-host'
import { queryKeys } from '../lib/query-keys'
import { isAdminRole, isVendorOrg } from '../lib/roles'
import { AuthCard } from '../components/auth/AuthCard'
import { HostedAuthScreen } from '../components/auth/HostedAuthScreen'
import { OtherRegionCard, OTHER_REGION_TITLE } from '../components/auth/OtherRegionCard'
import { SignedInAs } from '../components/auth/SignedInAs'
import { TextLink } from '../components/ui/text-link'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { usePageTitle } from '../hooks/usePageTitle'
import { useOtherRegion } from '../hooks/useOtherRegion'

// Shown while a self-serve org signup is awaiting operator approval.
// The owner holds a valid tenant token but the pending-gate blocks the app;
// /auth/me still works (identity-scoped) and reports org_pending. We refetch
// periodically so the screen advances to the app the moment an operator
// approves — no manual reload or re-login needed.
export default function AwaitingApproval() {
  const { data: me } = useQuery({
    queryKey: queryKeys.auth.me,
    queryFn: getMe,
    refetchInterval: 15000,
  })
  const config = useQuery({ queryKey: queryKeys.auth.config, queryFn: getAuthConfig })
  // A vendor org whose client org is not approved is closed with it.
  const clientInactive = me?.tenant_status === 'client_inactive'
  // A vendor org its client turned off (offboarding).
  const vendorDisabled = me?.tenant_status === 'vendor_disabled'
  // An org made here while the domain's real one is in another region: it got
  // no trial, waits for approval or is turned off. The Portal's own host
  // names no regions.
  const mayBeElsewhere = !isPortalHost() && !!me?.org_pending && !me.membership_disabled && !me.trial_waiting
    && (me.tenant_status === 'pending' || me.tenant_status === 'rejected' || me.tenant_status === 'suspended')
  const { instance: elsewhere, checking } = useOtherRegion(config, mayBeElsewhere)
  usePageTitle(elsewhere ? OTHER_REGION_TITLE : me?.membership_disabled ? 'Access disabled' : clientInactive || vendorDisabled ? 'Not available' : 'Awaiting approval')

  // Approved (or the org was never gated) → drop into the app.
  const approved = !!me && !!me.tenant_id && !me.org_pending && !me.membership_disabled
  useEffect(() => {
    if (approved) window.location.assign('/')
  }, [approved])
  if (approved) return null
  // Not under review: it waits for its owner or admin to start the trial, on
  // the app's host alone.
  const trialDue = !!me?.trial_waiting && isAdminRole(me.role)
  if (trialDue && !isPortalHost()) return <Navigate to={START_TRIAL_PATH} replace />

  // A disabled/declined org gets a different message than one under review.
  const disabled = me?.tenant_status === 'suspended' || me?.tenant_status === 'rejected'
  const orgName = me?.tenant_name ?? 'Your organization'
  // The org disabled this person's access: an admin turned it off, or, in a
  // vendor org, 90 days without use. The copy names neither: the admin knows.
  const memberDisabled = !!me?.membership_disabled
  // A person blocked in one org may still work in another.
  const otherOrgs = <TextLink to="/select-org">Open another organization</TextLink>
  const notice: { title: string; text: ReactNode; foot?: ReactNode } = memberDisabled
    ? {
        title: `Your access to ${orgName} is disabled`,
        text: `${isVendorOrg(me)
          ? `Ask an admin of ${orgName} to enable it. Access also ends after 90 days without use.`
          : `Ask an owner or admin of ${orgName} to enable it.`} This page updates once they do.`,
        foot: otherOrgs,
      }
    : vendorDisabled
      ? {
          title: `${orgName} is not available`,
          text: 'The organization this vendor works for has turned off its access. This page updates if it is turned on again.',
          foot: otherOrgs,
        }
      : clientInactive
        ? {
            title: `${orgName} is not available`,
            text: 'The organization this vendor works for is not active right now. This page updates once it is.',
            foot: otherOrgs,
          }
        : disabled
          ? {
              title: `${orgName} is not active`,
              text: 'This organization isn’t currently available. If you think this is a mistake, contact our team and we’ll take a look.',
            }
          : trialDue
            ? {
                title: `${orgName} is not set up yet`,
                text: 'Set it up in the app first: sign in at the address your team uses for OpenLoc and start the free trial there.',
                foot: 'This page updates once the trial has started.',
              }
          : me?.shared_access?.state === 'trial_refused'
            ? {
                title: `No new trial for ${orgName}`,
                text: <span data-testid="trial-refused">{me.shared_access.reason}</span>,
                foot: 'This page updates after you buy managed hosting.',
              }
            : {
                title: 'Your organization is under review',
                text: <><strong>{orgName}</strong> has been created. Our team reviews new organizations before activation. You’ll get an email as soon as it’s approved — then you can invite your team and get started.</>,
                foot: 'This page updates automatically once you’re approved.',
              }

  if (elsewhere || checking) {
    return (
      <HostedAuthScreen config={config.data} account={<SignedInAs me={me} />}>
        {elsewhere ? <OtherRegionCard instance={elsewhere} /> : <LoadingPlaceholder />}
      </HostedAuthScreen>
    )
  }

  return (
    <HostedAuthScreen config={config.data} account={<SignedInAs me={me} />}>
      <AuthCard icon={<Clock />} iconTone="amber" title={notice.title} subtitle={notice.text}>
        {notice.foot && <p className="text-xs text-gray-500 dark:text-gray-400">{notice.foot}</p>}
      </AuthCard>
    </HostedAuthScreen>
  )
}
