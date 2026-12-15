import { useQuery } from '@tanstack/react-query'
import { getProjectSettings } from '../api'
import { queryKeys } from '../lib/query-keys'

/**
 * The project's MT router, for every Apply MT menu: whether there is one (the
 * server refuses Apply MT without it) and the words that name it. Unknown —
 * still loading, or settings this user may not read — counts as having one, so
 * the action stays available and the server keeps the last word.
 */
export function useProjectMTRouter(projectId: number, enabled: boolean) {
  const { data } = useQuery({
    queryKey: queryKeys.project.settings(projectId),
    queryFn: () => getProjectSettings(projectId),
    enabled,
  })
  const noRouter = data !== undefined && !data.project.mt_router_id
  const routerName = data?.project.mt_router_name ?? undefined
  return {
    noRouter,
    routerName,
    /** The router's name in quotes, or "the project's MT router" before it is known. */
    using: routerName ? `“${routerName}”` : "the project's MT router",
    noRouterMessage: 'No MT router: pick one in the project settings, under Machine translation',
  }
}
