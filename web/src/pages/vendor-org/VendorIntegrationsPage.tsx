import { useQuery } from '@tanstack/react-query'
import { getMe } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { PageHeader } from '@/components/layout/PageHeader'
import { PageContainer } from '@/components/layout/PageContainer'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { TooltipProvider } from '@/components/ui/tooltip'
import { VendorAIAccessNotice } from '@/components/ai/VendorAIAccessNotice'
import { IntegrationList } from '@/pages/integrations/IntegrationList'
import { useCanWriteIntegrations, useIntegrationRows } from '@/pages/integrations/useIntegrations'

/**
 * A vendor org's Integrations: the client's list, holding the vendor's three
 * Assistant integrations only, each opening its own page with its keys, as a
 * client's row does. A vendor org runs no engines, extensions or content
 * connectors and has no store, so there is no filter, no store notice and no
 * New integration. Admins and project managers open it (the route keeps
 * linguists out); owner/admin change the keys, as the server allows. The
 * notice on top says what the client switched off.
 */
export default function VendorIntegrationsPage() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const canWrite = !!useCanWriteIntegrations()
  const { rows, isLoading, failure } = useIntegrationRows()
  return (
    <TooltipProvider delay={200}>
      <PageContainer>
        <PageHeader title="Integrations" subtitle="The AI keys your organization's assistant answers with." />
        <VendorAIAccessNotice me={me} />
        {isLoading ? <LoadingPlaceholder />
          : failure ? <LoadFailed what="integrations" error={failure.error} onRetry={failure.retry} />
          : <IntegrationList rows={rows} canWrite={canWrite} />}
      </PageContainer>
    </TooltipProvider>
  )
}
