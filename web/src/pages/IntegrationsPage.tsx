// Integrations: one flat list of everything OpenLoc can work with — the
// providers it ships with, the integrations the organization added and the
// Store's other ones; under it, a button to the Store, which also lists the
// integrations not built yet. A filter row narrows it by name, type, added or not, and trust level. Each
// row opens the integration's own page, where its keys or repos are managed;
// the list itself only removes an added integration.
import { useMemo, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { ExternalLink } from 'lucide-react'
import { getMe } from '@/api'
import { filterIntegrations, parseIntegrationFilters } from '../lib/integrations'
import { queryKeys } from '../lib/query-keys'
import { PageContainer } from '@/components/layout/PageContainer'
import { PageHeader } from '@/components/layout/PageHeader'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { CreateButton } from '@/components/ui/create-button'
import { TextLink } from '@/components/ui/text-link'
import { TooltipProvider } from '@/components/ui/tooltip'
import { IntegrationFilterBar } from './integrations/IntegrationFilterBar'
import { IntegrationList } from './integrations/IntegrationList'
import { NewIntegrationDialog } from './integrations/NewIntegrationDialog'
import { ADMIN_ONLY_REASON, useCanWriteIntegrations, useIntegrationRows } from './integrations/useIntegrations'

export function IntegrationsPage() {
  const [params] = useSearchParams()
  const filters = useMemo(() => parseIntegrationFilters(params), [params])
  const canWrite = !!useCanWriteIntegrations()
  const { data: me } = useQuery({ queryKey: queryKeys.me.all, queryFn: getMe })
  const { rows, isLoading, failure, vendors, connectors, connections, store } = useIntegrationRows()
  const visible = useMemo(() => filterIntegrations(rows, filters), [rows, filters])
  const instances = useMemo(() => {
    const counts = new Map<string, number>()
    for (const c of connections.data ?? []) counts.set(c.ext_id, (counts.get(c.ext_id) ?? 0) + 1)
    return counts
  }, [connections.data])
  const [newOpen, setNewOpen] = useState(false)
  const addedProviders = useMemo(() => new Set<string>([
    ...(connectors.data ?? []).map(c => c.provider),
    ...(vendors.data ?? []).filter(v => v.extension).map(v => v.provider),
  ]), [connectors.data, vendors.data])

  return (
    <TooltipProvider delay={200}>
      <PageContainer>
        <PageHeader
          title="Integrations"
          actions={(
            <CreateButton
              onClick={() => setNewOpen(true)}
              disabled={!canWrite}
              disabledReason={canWrite ? undefined : ADMIN_ONLY_REASON}
              data-testid="integration-new"
              data-guide="integrations.new"
            >
              New integration
            </CreateButton>
          )}
        />

        {/* Without the Store the list still holds everything that works
            here; the notice says why it holds no more, and who can change it. */}
        {store.error ? (
          <div className="mb-4"><LoadFailed what="Store" error={store.error} onRetry={() => store.refetch()} /></div>
        ) : store.data && store.data.state !== 'connected' ? (
          <Alert tone="warning" className="mb-4" data-testid="store-not-connected" data-state={store.data.state}>
            {store.data.message}
            {store.data.state === 'unavailable'
              ? <> <TextLink onClick={() => store.refetch()}>Try again</TextLink></>
              : me?.is_instance_admin && <> <TextLink to="/integrations-store" data-testid="store-connect-link">Open the Store settings</TextLink></>}
          </Alert>
        ) : null}

        {rows.some(r => r.heldBack) && (
          <Alert tone="warning" className="mb-4" data-testid="integrations-need-newer">
            Some integrations need a newer OpenLoc. Upgrade OpenLoc to install or update them.
          </Alert>
        )}

        <IntegrationFilterBar />

        {isLoading ? <LoadingPlaceholder />
          : failure ? <LoadFailed what="integrations" error={failure.error} onRetry={failure.retry} />
          : visible.length === 0 ? <EmptyState message="No integrations match these filters." />
          : <IntegrationList rows={visible} canWrite={canWrite} instances={instances} />}

        {store.data?.store_url && (
          <div className="mt-4 flex justify-center">
            <Button variant="outline" size="sm" nativeButton={false} role="link"
              render={<a href={store.data.store_url} target="_blank" rel="noopener noreferrer" />}
              endIcon={<ExternalLink aria-hidden />} data-testid="integrations-store-link">
              See more integrations in the Store
            </Button>
          </div>
        )}

        <NewIntegrationDialog open={newOpen} onOpenChange={setNewOpen} added={addedProviders} developerUrl={store.data?.developer_url} />
      </PageContainer>
    </TooltipProvider>
  )
}
