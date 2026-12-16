import { useQuery } from '@tanstack/react-query'
import { getMe } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { useAppConfig } from '@/pages/docs/DocsHost'

/**
 * Whether this session can send a report to the support team. Reports go to
 * the deployment's operators, so the server must have a tracker connection;
 * the Playground takes no writes; and a platform operator viewing an
 * organization works issues on the tracker itself. A caller that a
 * signed-out visitor can see passes `signedIn`, so nobody is asked who they
 * are and sent to sign-in for it.
 */
export function useCanReportIssues(signedIn = true): boolean {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe, enabled: signedIn })
  const { data: config } = useAppConfig()
  return signedIn && !!me && !!config?.issues && !me.demo && !me.impersonating
}
