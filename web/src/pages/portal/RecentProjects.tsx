import { useState } from 'react'
import { History } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { getMe, type PortalRequest } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { useRecentPortalRequests } from '@/hooks/usePortal'
import { portalProjectsPath } from '@/lib/portal'
import { translateOnly } from '@/lib/portal-host'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { TextLink } from '@/components/ui/text-link'
import { ProjectLine } from './ProjectLine'

/**
 * The user's latest requests, each a project of its own, so a finished file
 * is one click away after the page was left. One line each, as the card of a
 * request just sent shows it, with the age in place of "Completed". All
 * projects, after the list, leads to the rest under Projects, for a role that
 * has that page here. The requests
 * already open above are not repeated; nothing shows when no other request
 * is left.
 */
export function RecentProjects({ exclude }: { exclude: number[] }) {
  const query = useRecentPortalRequests()
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  if (query.isError) return <LoadFailed what="your recent projects" error={query.error} onRetry={() => query.refetch()} />
  const requests = (query.data ?? []).filter(r => !exclude.includes(r.id))
  if (requests.length === 0) return null
  return (
    <SettingsCard
      title="Recent projects"
      icon={<History />}
      flush
      data-testid="portal-recent"
    >
      <div className="divide-y border-y">
        {requests.map(r => <RecentProject key={r.id} req={r} />)}
      </div>
      {!translateOnly(me.data?.role) && (
        <div className="px-3 py-2.5">
          <TextLink to={portalProjectsPath(me.data?.id)} newTab className="text-sm" data-testid="portal-recent-all">All projects</TextLink>
        </div>
      )}
    </SettingsCard>
  )
}

function RecentProject({ req }: { req: PortalRequest }) {
  const [open, setOpen] = useState(false)
  return (
    <div data-testid={`portal-recent-item-${req.id}`}>
      <ProjectLine req={req} place="history" open={open} onToggle={() => setOpen(o => !o)} onDeleted={() => {}} />
    </div>
  )
}
