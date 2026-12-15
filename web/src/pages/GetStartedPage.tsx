// The Get started page, and the landing at "/" that sends an owner or admin
// there. The server decides who has the guide (hooks/useGetStarted.ts).
import { Navigate } from 'react-router-dom'
import { GetStartedCard } from '@/components/get-started/GetStartedCard'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageContainer } from '@/components/layout/PageContainer'
import { PageHeader } from '@/components/layout/PageHeader'
import { useGetStartedKnown } from '@/hooks/useGetStarted'
import { GET_STARTED_PATH, guideOpen, guideShown } from '@/lib/get-started'

/** The card while a step or the first project is left; everyone else goes to Projects. */
export default function GetStartedPage() {
  const { data, known } = useGetStartedKnown()
  if (!known) return <LoadingPlaceholder />
  if (!guideOpen(data)) return <Navigate to="/projects" replace />
  return (
    <PageContainer>
      <PageHeader title="Get started" />
      <GetStartedCard />
    </PageContainer>
  )
}

/** "/" lands an owner or admin on Get started while the guide shows, everyone else on Projects. */
export function HomeRedirect() {
  const { data, known } = useGetStartedKnown()
  if (!known) return <LoadingPlaceholder />
  return <Navigate to={guideShown(data) && data?.audience === 'admin' ? GET_STARTED_PATH : '/projects'} replace />
}
