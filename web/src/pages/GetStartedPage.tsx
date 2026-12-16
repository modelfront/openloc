// The Start page, and the landing at "/" that sends an owner or admin
// there. The server decides who has the guide (hooks/useGetStarted.ts).
import { Navigate } from 'react-router-dom'
import { Rocket } from 'lucide-react'
import { GetStartedCard } from '@/components/get-started/GetStartedCard'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageContainer } from '@/components/layout/PageContainer'
import { PageHeader } from '@/components/layout/PageHeader'
import { useGetStartedKnown } from '@/hooks/useGetStarted'
import { GET_STARTED_PATH, guideShown, hasGuide } from '@/lib/get-started'

/** The card for everyone who has the guide, finished or not; everyone else goes to Projects. */
export default function GetStartedPage() {
  const { data, known } = useGetStartedKnown()
  if (!known) return <LoadingPlaceholder />
  if (!hasGuide(data)) return <Navigate to="/projects" replace />
  return (
    <PageContainer>
      <PageHeader
        title={<span className="flex items-center gap-2"><Rocket aria-hidden className="size-5" />Start</span>}
        documentTitle="Start"
      />
      <GetStartedCard />
    </PageContainer>
  )
}

/** "/" lands an owner or admin on Start while the guide shows, everyone else on Projects. */
export function HomeRedirect() {
  const { data, known } = useGetStartedKnown()
  if (!known) return <LoadingPlaceholder />
  return <Navigate to={guideShown(data) && data?.audience === 'admin' ? GET_STARTED_PATH : '/projects'} replace />
}
