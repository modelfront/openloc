import { useQuery } from '@tanstack/react-query'
import { exitImpersonation, getMe } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { SessionBanner, SessionBannerAction } from './SessionBanner'

// Amber banner shown while a platform operator has opened an org, or logged
// in as one of its members. Names the org (and the member) so it's
// unmistakable whose session this is.
export function ImpersonationBanner() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  // The member's session would show the member's orgs in the org picker:
  // exit first, back to the operator's own identity.
  const exit = useMutationWithToast({
    mutationFn: exitImpersonation,
    successMessage: () => null,
    errorMessage: 'Could not exit',
    onSuccess: () => { window.location.href = '/select-org' },
  })
  const org = me?.tenant_name ?? 'this organization'
  if (me?.impersonating_user) {
    return (
      <SessionBanner action={<SessionBannerAction onClick={() => { if (!exit.isPending) exit.mutate() }}>Exit</SessionBannerAction>}>
        You&rsquo;re logged in as <strong>{me.name}</strong> ({me.email}) in <strong>{org}</strong> as a platform operator.
      </SessionBanner>
    )
  }
  return (
    <SessionBanner action={<SessionBannerAction href="/select-org">Exit</SessionBannerAction>}>
      You&rsquo;re viewing <strong>{org}</strong> as a platform operator.
    </SessionBanner>
  )
}
