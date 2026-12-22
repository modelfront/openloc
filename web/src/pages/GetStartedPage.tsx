// The Start page, where an owner or admin may also look at a project
// manager's steps, and the landing at "/" that sends an owner or admin
// there. The server decides who has the guide (hooks/useGetStarted.ts).
import { useState } from 'react'
import { Navigate } from 'react-router-dom'
import { Rocket } from 'lucide-react'
import { GetStartedCard } from '@/components/get-started/GetStartedCard'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageContainer } from '@/components/layout/PageContainer'
import { PageHeader } from '@/components/layout/PageHeader'
import { TextLink } from '@/components/ui/text-link'
import { useGetStartedKnown, useManagersGetStarted } from '@/hooks/useGetStarted'
import { GET_STARTED_PATH, guideShown, hasGuide } from '@/lib/get-started'

/** The line under the title for an owner or admin: whose guide it is, and a link to the other one. */
function Subtitle({ managers, viewOnly, onSwitch }: { managers: boolean; viewOnly: boolean; onSwitch: () => void }) {
  return (
    <span data-testid="get-started-subtitle">
      {`Setup guide for ${managers ? 'project managers' : 'owners and admins'}${managers || viewOnly ? ', read-only here' : ''}. `}
      <span className="text-xs">
        <TextLink onClick={onSwitch} underlined data-testid="get-started-role">
          {managers ? 'Back to the guide for owners and admins' : 'See the setup guide for project managers'}
        </TextLink>
      </span>
    </span>
  )
}

/** The card for everyone who has the guide, finished or not; everyone else goes to Projects. */
export default function GetStartedPage() {
  const { data, known } = useGetStartedKnown()
  const [managersSteps, setManagersSteps] = useState(false)
  const asManager = data?.audience === 'admin' && managersSteps
  const managers = useManagersGetStarted(asManager)
  if (!known) return <LoadingPlaceholder />
  if (!hasGuide(data)) return <Navigate to="/projects" replace />
  return (
    // Under the steps, the same space as above the title (main's pt-6), not
    // pb-24, so a window they fit in does not scroll and cut the title. A
    // narrower one keeps pb-24: the assistant's round button floats over the
    // last step there.
    <PageContainer className="xl:pb-6">
      <PageHeader
        title={<span className="flex items-center gap-2"><Rocket aria-hidden className="size-5" />Start</span>}
        documentTitle="Start"
        className="mb-3 items-baseline-last"
        subtitle={data.audience === 'admin' && <Subtitle managers={asManager} viewOnly={!!data.view_only} onSwitch={() => setManagersSteps(!asManager)} />}
      />
      {!asManager ? <GetStartedCard key="own" status={data} />
        : managers.data ? <GetStartedCard key="manager" status={managers.data} />
          : managers.isError ? <LoadFailed what="the project manager’s steps" error={managers.error} onRetry={() => { void managers.refetch() }} />
            : <LoadingPlaceholder />}
    </PageContainer>
  )
}

/** "/" lands an owner or admin on Start while the guide shows, everyone else on Projects. */
export function HomeRedirect() {
  const { data, known } = useGetStartedKnown()
  if (!known) return <LoadingPlaceholder />
  return <Navigate to={guideShown(data) && data?.audience === 'admin' ? GET_STARTED_PATH : '/projects'} replace />
}
