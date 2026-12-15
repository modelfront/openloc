import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  getGetStarted, setGetStartedHidden, skipGetStartedMCP, skipGetStartedStep,
  type GetStartedStatus,
} from '@/api/get-started'
import { getMe } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { isManagerRole, isVendorOrg } from '@/lib/roles'
import { useMutationWithToast } from './use-mutation-with-toast'

/** Whether the signed-in person may have the guide; undefined until /me is known. */
function useInAudience(): boolean | undefined {
  // Reads the /me the page already has, without asking again.
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe, staleTime: Infinity })
  if (!me) return undefined
  return isManagerRole(me.role) && !isVendorOrg(me) && !me.demo && !me.impersonating
}

/**
 * The Get started guide for the signed-in person. Asked only of owners,
 * admins and project managers of their own organization: the server refuses
 * everyone else, and a vendor organization, the demo and an operator's view
 * get no guide.
 */
export function useGetStarted() {
  const enabled = useInAudience() === true
  return useQuery({ queryKey: queryKeys.getStarted, queryFn: getGetStarted, enabled })
}

/** The guide's status, and whether it is known yet: false while /me or the status loads. */
export function useGetStartedKnown(): { data: GetStartedStatus | undefined; known: boolean } {
  const audience = useInAudience()
  const { data, isPending } = useGetStarted()
  return { data, known: audience === false || (audience === true && !isPending) }
}

/** The guide's writes; each answers the guide as it now is. */
export function useGetStartedActions() {
  const qc = useQueryClient()
  const put = (s: GetStartedStatus) => qc.setQueryData(queryKeys.getStarted, s)
  const skip = useMutationWithToast({ mutationFn: skipGetStartedStep, successMessage: () => null, onSuccess: put })
  const skipMCP = useMutationWithToast({ mutationFn: skipGetStartedMCP, successMessage: () => null, onSuccess: put })
  const hide = useMutationWithToast({ mutationFn: setGetStartedHidden, successMessage: () => null, onSuccess: put })
  return { skip, skipMCP, hide }
}
