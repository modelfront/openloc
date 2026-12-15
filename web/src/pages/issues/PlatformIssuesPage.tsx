import { useEffect } from 'react'
import { Navigate, useParams } from 'react-router-dom'
import { useAppConfig } from '@/pages/docs/DocsHost'
import { PageContainer } from '@/components/layout/PageContainer'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { TrackerFrame } from './IssuesPage'

/**
 * The support team's Reported issues, `/platform/issues` and
 * `/platform/issues/:issueId`, for platform admins. On a server that offers
 * the team's view, the page frames it: every org's issues, in the tracker's
 * own pages. On any other server the admin goes to the same place on the
 * issue tracker itself (issue numbers are the same), or, without a tracker,
 * to their own Reported issues. Anyone else goes to the projects.
 */
export function PlatformIssuesPage({ isPlatformAdmin }: { isPlatformAdmin: boolean }) {
  const { issueId } = useParams()
  const { data: config, isLoading } = useAppConfig()
  const framed = !!config?.issues && !!config.issues_team
  const target = !framed && config?.tracker_url
    ? `${config.tracker_url}/issues${issueId ? `/${encodeURIComponent(issueId)}` : ''}` : null
  useEffect(() => {
    if (isPlatformAdmin && target) window.location.replace(target)
  }, [isPlatformAdmin, target])
  if (!isPlatformAdmin) return <Navigate to="/projects" replace />
  if (framed) return <TrackerFrame trackerUrl={config.tracker_url} view="team" />
  if (isLoading || target) return <PageContainer><LoadingPlaceholder /></PageContainer>
  return <Navigate to="/issues" replace />
}
