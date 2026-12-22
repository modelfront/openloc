import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  getGetStarted, getManagersGetStarted, prepareFirstProject, setGetStartedHidden, skipGetStartedMCP, skipGetStartedStep,
  type GetStartedStatus,
} from '@/api/get-started'
import { getMe } from '@/api'
import { openChatWithPrompt } from '@/lib/chat-bus'
import { queryKeys } from '@/lib/query-keys'
import { isManagerRole, isVendorOrg } from '@/lib/roles'
import { useMutationWithToast } from './use-mutation-with-toast'

/** Whether the signed-in person may have the guide; undefined until /me is known. */
function useInAudience(): boolean | undefined {
  // Reads the /me the page already has, without asking again.
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe, staleTime: Infinity })
  if (!me) return undefined
  return isManagerRole(me.role) && !isVendorOrg(me) && !me.demo
}

/**
 * The Start guide for the signed-in person. Asked only of owners,
 * admins and project managers of their own organization: the server refuses
 * everyone else, and a vendor organization and the demo get no guide. A
 * platform admin viewing the organization gets it to look at (view_only).
 */
export function useGetStarted() {
  const enabled = useInAudience() === true
  return useQuery({ queryKey: queryKeys.getStarted, queryFn: getGetStarted, enabled })
}

/** A project manager's guide, for an owner or admin to look at. */
export function useManagersGetStarted(enabled: boolean) {
  return useQuery({ queryKey: queryKeys.managersGetStarted, queryFn: getManagersGetStarted, enabled })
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

/**
 * Puts the first project's message in the chat, ready to send and with writing
 * allowed, and puts the guide away as the landing page. The server may create the AI engines, the
 * routers, the workflow and the template the message names.
 */
export function useAskForFirstProject() {
  const { hide } = useGetStartedActions()
  const qc = useQueryClient()
  return useMutationWithToast({
    mutationFn: prepareFirstProject,
    successMessage: () => null,
    invalidateKeys: [
      queryKeys.aiEngines.all, queryKeys.aiRouters.all, queryKeys.mtRouters.all,
      queryKeys.stepDefinitions.all, queryKeys.workflows.all, queryKeys.templates.all, queryKeys.templates.paginated,
    ],
    onSuccess: ({ prompt }) => {
      openChatWithPrompt(prompt, { allowWrites: true })
      hide.mutate(true)
    },
    // The try may have found that the vendor rejects the key.
    onError: () => void qc.invalidateQueries({ queryKey: queryKeys.getStarted }),
  })
}
