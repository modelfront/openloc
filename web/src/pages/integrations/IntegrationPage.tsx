import { useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { Pencil, Plus, RefreshCw } from 'lucide-react'
import type { Extension, StoreApp } from '@/api'
import { sendsDataTo } from '@/lib/extensions'
import { type IntegrationRow } from '@/lib/integrations'
import { usePageTitle } from '@/hooks/usePageTitle'
import { PageContainer } from '@/components/layout/PageContainer'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { Breadcrumbs } from '@/components/layout/Breadcrumbs'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { ProviderKeysPanel } from '@/components/ai/ProviderKeysPanel'
import { TrialAICreditCard } from '@/components/ai/TrialAICreditCard'
import { IntegrationTypeChips } from '@/components/extensions/IntegrationTypeChips'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { IntegrationTrustChips } from './IntegrationTrustChips'
import { DeleteButton } from '@/components/ui/delete-button'
import { Markdown } from '@/components/markdown/Markdown'
import { TextLink } from '@/components/ui/text-link'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import { AddedChip, IntegrationMark, NeedsNewerChip } from './IntegrationList'
import { InstancesSection } from './InstancesSection'
import { RemoveIntegrationDialog, useAddIntegration } from './RemoveIntegrationDialog'
import { EditIntegrationDetailsDialog } from './EditIntegrationDetailsDialog'
import { ADMIN_ONLY_REASON, useCanWriteIntegrations, useIntegrationRows } from './useIntegrations'

/**
 * One integration, at `/integrations/<id>`: its version, a short card on
 * what it is with a link to its Store page, then everything it holds — a provider's keys and endpoint, a content connector's repos or
 * sources. At the top right, a Store integration that is not
 * added has Add integration (owner/admin); an added one has the Added chip,
 * and can be updated and removed there. An added one whose Store access
 * stopped says why at the top, and takes no new repo. Managers read.
 */
export default function IntegrationPage() {
  const { integrationId = '' } = useParams<{ integrationId: string }>()
  const canWrite = !!useCanWriteIntegrations()
  const { rows, isLoading, isFetching, failure, vendors, connectors, connections, store } = useIntegrationRows()
  const row = rows.find(r => r.id === integrationId)
  usePageTitle(row?.name)

  // A row may still be on its way: the Store answers after the rest, and
  // a zip uploaded a moment ago is in no cached list yet.
  if (isLoading || (!row && isFetching)) return <PageContainer><LoadingPlaceholder /></PageContainer>
  if (failure) return <PageContainer><LoadFailed what="integration" error={failure.error} onRetry={failure.retry} /></PageContainer>
  if (!row && store.error) {
    return <PageContainer><LoadFailed what="Store" error={store.error} onRetry={() => store.refetch()} /></PageContainer>
  }
  if (!row) return <PageContainer><EmptyState message="Integration not found." /></PageContainer>

  const own = (connections.data ?? []).filter(c => c.ext_id === row.id)
  const connector = connectors.data?.find(c => c.id === row.id)
  const addedProviders = new Set((vendors.data ?? []).filter(v => v.extension).map(v => v.provider as string))

  return (
    <TooltipProvider delay={200}>
      <PageContainer>
        <Breadcrumbs
          items={[{ label: 'Integrations', to: '/integrations' }, { label: row.name }]}
          actions={<IntegrationActions row={row} canWrite={canWrite} instances={own.length} />}
        />
        <div className="mb-6 flex flex-wrap items-center gap-2" data-testid="integration-summary" data-integration={row.id}>
          <IntegrationMark row={row} />
          <IntegrationTypeChips types={row.types} />
          <IntegrationTrustChips row={row} />
          {row.version && <Chip tooltip="The version you have" data-testid="integration-version">Version {row.version}</Chip>}
          {row.status && <Chip color={row.status.color} tooltip={row.status.hint} data-testid="integration-status">{row.status.label}</Chip>}
        </div>

        {row.stopped && (
          <Alert tone="warning" className="mb-6 max-w-prose" data-testid="integration-stopped">{row.stopped}</Alert>
        )}

        <About row={row} connector={connector} />

        {row.serverSupplied && (
          <p className="text-sm text-gray-500 dark:text-gray-400" data-testid="integration-server-supplied">
            This server supplies it. There is nothing to set up.
          </p>
        )}
        {row.purpose === 'assistant' && <TrialAICreditCard canWrite={canWrite} />}
        {row.provider && row.purpose && row.added && (
          <section data-testid="integration-keys">
            <ProviderKeysPanel
              provider={row.provider}
              purpose={row.purpose}
              vendor={vendors.data?.find(v => v.provider === row.provider)}
              installed={addedProviders}
              canWrite={canWrite}
            />
          </section>
        )}
        {row.connector && (row.added || own.length > 0) && (
          <InstancesSection connectorId={row.id} connections={own} added={row.added} canWrite={canWrite} stopped={row.stopped} />
        )}
      </PageContainer>
    </TooltipProvider>
  )
}

/**
 * What the integration is, in a few lines: its short description, who made
 * it and where it sends data. The full text stays on the Store, one click
 * away, so the controls below come first on a page used every day.
 */
function About({ row, connector }: { row: IntegrationRow; connector?: Extension }) {
  const app = row.storeApp
  const text = row.description || app?.summary
  const hosts = connector?.allowed_hosts ?? []
  if (!text && !app && !hosts.length && !row.developer && !row.heldBack && !row.storePage) return null
  return (
    <SettingsCard
      title="About"
      className="mb-6"
      data-testid="integration-about"
      action={row.storePage && (
        <TextLink href={row.storePage} newTab data-testid="integration-store-page">Open in the Store</TextLink>
      )}
    >
      <div className="max-w-prose space-y-1 text-sm">
        {text && <Markdown variant="issue" className="mb-2">{text}</Markdown>}
        {row.heldBack && (
          <p data-testid="integration-version-needs-newer">
            Version {row.heldBack.version} needs a newer OpenLoc. {row.heldBack.hint}
          </p>
        )}
        {app && <StoreLine app={app} />}
        {!app && row.developer && <p className="text-xs text-gray-500 dark:text-gray-400" data-testid="integration-developer">By {row.developer}</p>}
        {hosts.length > 0 && (
          <p className="text-xs text-gray-500 dark:text-gray-400">Sends data to: {sendsDataTo(hosts, 'the address you set')}</p>
        )}
      </div>
    </SettingsCard>
  )
}

function StoreLine({ app }: { app: StoreApp }) {
  return (
    <p className="text-xs text-gray-500 dark:text-gray-400">
      By {app.developer}{app.pricing_note && <> · {app.pricing_note}</>}
      {app.homepage && <> · <TextLink href={app.homepage} newTab tone="muted">Website</TextLink></>}
    </p>
  )
}

/**
 * Where the page says whether the organization has the integration: Add
 * integration for a Store one it does not have, else the Added
 * chip, with Update, Edit details and Remove beside it where they apply.
 */
function IntegrationActions({ row, canWrite, instances }: { row: IntegrationRow; canWrite: boolean; instances: number }) {
  const navigate = useNavigate()
  const [confirmRemove, setConfirmRemove] = useState(false)
  const [editing, setEditing] = useState(false)
  const app = row.storeApp
  const add = useAddIntegration({ update: row.added })
  const adminOnly = { disabled: !canWrite, disabledReason: canWrite ? undefined : ADMIN_ONLY_REASON }
  return (
    <>
      {!row.added && row.heldBack && <NeedsNewerChip hint={row.heldBack.hint} />}
      {app && !row.added && !row.heldBack && (
        <Button startIcon={<Plus />} loading={add.isPending} onClick={() => add.mutate(row)} {...adminOnly} data-testid="integration-add">
          Add integration
        </Button>
      )}
      {row.added && <AddedChip />}
      {app?.update_available && row.added && (
        <Button variant="outline" startIcon={<RefreshCw />} loading={add.isPending} onClick={() => add.mutate(row)} {...adminOnly}
          data-testid="integration-update">
          Update
        </Button>
      )}
      {row.extId && row.editable && canWrite && (
        <>
          <Button variant="outline" startIcon={<Pencil />} onClick={() => setEditing(true)} data-testid="integration-edit-details">
            Edit details
          </Button>
          <EditIntegrationDetailsDialog row={editing ? row : null} onClose={() => setEditing(false)} />
        </>
      )}
      {row.extId && canWrite && (
        <>
          <Tooltip>
            <TooltipTrigger render={(
              <DeleteButton aria-label={`Remove ${row.name}`} onClick={() => setConfirmRemove(true)} data-testid="integration-remove" />
            )} />
            <TooltipContent>Remove integration</TooltipContent>
          </Tooltip>
          <RemoveIntegrationDialog row={confirmRemove ? row : null} instances={instances}
            onClose={() => setConfirmRemove(false)} onRemoved={() => navigate('/integrations')} />
        </>
      )}
    </>
  )
}
