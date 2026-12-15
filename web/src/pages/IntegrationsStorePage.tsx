import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { toast } from 'sonner'
import { Store, Send, RefreshCw } from 'lucide-react'
import {
  getMe, getAppStoreStatus, getAppStoreReport, startAppStoreConnect, disconnectAppStore, syncAppStore,
  type AppStoreStatus, type AppStoreUsage, type AppStoreReportOrganization,
} from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { storePlanLabel } from '@/lib/store-plan'
import { isAdminRole } from '@/lib/roles'
import { currentTrip, GET_STARTED_PATH } from '@/lib/get-started'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { PageContainer } from '@/components/layout/PageContainer'
import { PageHeader } from '@/components/layout/PageHeader'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Chip, type ChipColor } from '@/components/ui/chip'
import { DataTable } from '@/components/ui/data-table'
import ConfirmDialog from '@/components/ConfirmDialog'
import { AllowedIntegrationsCard } from '@/components/extensions/AllowedIntegrationsCard'
import { APP_STORE_COMING_SOON_PATH } from './AppStoreComingSoonPage'
import { formatDate, formatDateTime } from '@/lib/datetime-format'
import { DescriptionList, DescriptionItem } from '@/components/ui/description-list'

// The connection's state as a chip. A state the store adds later shows as its text.
const STATE_CHIPS: Record<string, { color: ChipColor; label: string }> = {
  trial: { color: 'yellow', label: 'Trial' },
  active: { color: 'green', label: 'Connected' },
  expired: { color: 'red', label: 'Expired' },
  revoked: { color: 'red', label: 'Revoked' },
  key_ran_out: { color: 'yellow', label: 'Key ran out' },
  unknown_instance: { color: 'grey', label: 'Not connected' },
}

// The server sends a state for every connected server, and for a hosted one
// the store refused before its first report.
function stateChip(status: AppStoreStatus): { color: ChipColor; label: string } {
  if (!status.state) return { color: 'grey', label: 'Not connected' }
  return STATE_CHIPS[status.state] ?? { color: 'grey', label: status.state }
}

// States the Store answers a report with when it refuses it.
const REFUSED_STATES = new Set(['expired', 'revoked', 'unknown_instance'])

/** A disconnect the Store could not be told of: what the next connect asks for. */
export const STORE_NOT_TOLD = 'Disconnected here, but the Store could not be reached. When you connect again, the Store asks you to disconnect the old server first.'


// syncRefusal is what to tell the admin when the Store refused the report a
// sync sent, null when it took it.
function syncRefusal(status: AppStoreStatus): string | null {
  if (status.last_error) return `The Store refused the report: ${status.last_error}`
  return status.state && REFUSED_STATES.has(status.state) ? status.line : null
}

// The outcome the server sends back after the store, in ?result=.
const RESULT_MESSAGES: Record<string, { ok: boolean; text: string }> = {
  connected: { ok: true, text: 'This server is connected to the Store.' },
  sales: { ok: true, text: 'Thank you. Our team will contact you about a commercial license.' },
  cancelled: { ok: false, text: 'The Store connection was cancelled.' },
  expired: { ok: false, text: 'The connection took too long or was started elsewhere. Connect again.' },
  error: { ok: false, text: 'The Store connection failed. Try again later.' },
  second_server: {
    ok: false,
    text: 'Another server already uses this connection. Disconnect that server in the OpenLoc Integration Store, or write to support@openloc.com.',
  },
}

function formatTime(iso?: string) {
  return iso ? formatDateTime(iso) : '—'
}

/**
 * Where this organization's integrations come from. The store connection is
 * the whole server's: instance admins only (platform admins, or an org owner
 * when the server has none). Allowed integrations is the organization's:
 * owners and admins.
 */
export default function IntegrationsStorePage() {
  const { data: me } = useQuery({ queryKey: queryKeys.me.all, queryFn: getMe })
  if (!me) return null
  return (
    <PageContainer>
      <PageHeader title="OpenLoc Integration Store" subtitle="Where this organization's connectors and AI providers come from." />
      <div className="space-y-5">
        {me.is_instance_admin && <StoreConnection />}
        {isAdminRole(me.role) && <AllowedIntegrationsCard canWrite />}
      </div>
    </PageContainer>
  )
}

/** This server's Store connection and what it reports. */
function StoreConnection() {
  const [params, setParams] = useSearchParams()
  const navigate = useNavigate()
  const [confirmDisconnect, setConfirmDisconnect] = useState(false)
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: queryKeys.appStore.status,
    queryFn: getAppStoreStatus,
  })

  // Announce the outcome once, then drop it from the address. A connect
  // started from Get started goes back to the Get started page for the next step.
  const result = params.get('result')
  useEffect(() => {
    if (!result) return
    const msg = RESULT_MESSAGES[result] ?? RESULT_MESSAGES.error
    if (msg.ok) toast.success(msg.text)
    else toast.error(msg.text)
    if (result === 'connected' && currentTrip() === 'store') navigate(GET_STARTED_PATH, { replace: true })
    else setParams(p => { p.delete('result'); return p }, { replace: true })
  }, [result, setParams, navigate])

  const connect = useMutationWithToast({
    mutationFn: startAppStoreConnect,
    successMessage: () => null,
    onSuccess: ({ redirect_url, coming_soon }) => {
      if (coming_soon || !redirect_url) navigate(APP_STORE_COMING_SOON_PATH)
      else window.location.assign(redirect_url)
    },
  })
  // A sync can bring or take away the shared mark, the organizations'
  // access and the counted days.
  const sync = useMutationWithToast({
    mutationFn: syncAppStore,
    successMessage: s => syncRefusal(s) ? null : 'Synced with the Store.',
    onSuccess: s => {
      const refusal = syncRefusal(s)
      if (refusal) toast.error(refusal)
    },
    invalidateKeys: [queryKeys.appStore.status, queryKeys.appStore.report, queryKeys.appStore.catalog, queryKeys.about,
      queryKeys.orgUsage, queryKeys.auth.me, queryKeys.auth.config, queryKeys.getStarted],
  })
  const disconnect = useMutationWithToast({
    mutationFn: disconnectAppStore,
    // A Store that could not be told still lists this server: its connect
    // page offers to disconnect it, so the admin knows the next step.
    successMessage: d => d.store_told ? 'Disconnected from the Store.' : null,
    onSuccess: d => {
      if (!d.store_told) toast.warning(STORE_NOT_TOLD)
    },
    invalidateKeys: [queryKeys.appStore.status, queryKeys.appStore.report, queryKeys.appStore.catalog, queryKeys.about,
      queryKeys.getStarted],
  })

  if (isLoading) return <LoadingPlaceholder />
  if (error || !data) return <LoadFailed what="Store connection" error={error} onRetry={() => refetch()} />
  return (
    <>
      <ConnectionCard
        status={data}
        connecting={connect.isPending}
        onConnect={() => connect.mutate()}
        syncing={sync.isPending}
        onSync={() => sync.mutate()}
        onDisconnect={() => setConfirmDisconnect(true)}
      />
      <ReportCard connected={data.connected} />
      <ConfirmDialog
        open={confirmDisconnect}
        onOpenChange={setConfirmDisconnect}
        title="Disconnect from the Store?"
        description="This server stops reporting to the Store, and the Store forgets this connection. Integrations added from the Store stop working at once, until you connect again. Pre-installed and custom integrations keep working. Connect again with the same Store account, at this server's address, to keep your plan."
        actionLabel="Disconnect"
        onConfirm={() => disconnect.mutate()}
        testId="app-store-disconnect-confirm"
      />
    </>
  )
}

function ConnectionCard({ status, connecting, onConnect, syncing, onSync, onDisconnect }: {
  status: AppStoreStatus
  connecting: boolean
  onConnect: () => void
  syncing: boolean
  onSync: () => void
  onDisconnect: () => void
}) {
  const chip = stateChip(status)
  const action = <>
    {(status.connected || status.managed) && (
      <Button variant="outline" size="sm" startIcon={<RefreshCw />} onClick={onSync} disabled={syncing} data-testid="app-store-sync">Sync now</Button>
    )}
    {!status.managed && (status.connected
      ? <Button variant="outline" size="sm" onClick={onDisconnect} data-testid="app-store-disconnect">Disconnect</Button>
      : <Button size="sm" onClick={onConnect} disabled={connecting} data-testid="app-store-connect" data-guide="store.connect">Connect to the Store</Button>)}
  </>
  return (
    <SettingsCard
      title="OpenLoc Integration Store connection"
      icon={<Store />}
      summary={<Chip color={chip.color} data-testid="app-store-state">{chip.label}</Chip>}
      action={action}
      description={status.connected
        ? 'This server reports to the Store once a day, which renews its access.'
        : 'Connecting opens the Store, where you sign in with your work email, accept the Store Terms and choose how you use OpenLoc. Free access is for organizations that translate their own content.'}
      data-testid="app-store-connection"
    >
      {status.warn && (
        <Alert tone="warning" title={status.line} className="mb-4" data-testid="app-store-warning">{status.reason || null}</Alert>
      )}
      {status.last_error && (
        <Alert tone="error" title="The Store refused the last report" className="mb-4">{status.last_error}</Alert>
      )}
      {status.connected && (
        <DescriptionList>
          <DescriptionItem label="Plan">{status.plan ? storePlanLabel(status.plan) : '—'}</DescriptionItem>
          {!status.managed && <>
            <DescriptionItem label="Connected by">{status.admin_email}</DescriptionItem>
            <DescriptionItem label="Connected">{formatTime(status.connected_at)}</DescriptionItem>
          </>}
          {status.key_expires_at && <DescriptionItem label="Access valid until">{formatTime(status.key_expires_at)}</DescriptionItem>}
          <DescriptionItem label="Last report">{formatTime(status.last_report_at)}</DescriptionItem>
          {status.since && <DescriptionItem label="Since">{formatTime(status.since)}</DescriptionItem>}
          {/* The store's end dates are UTC days, as in the store and its emails. */}
          {status.license_ends_at && <DescriptionItem label="License ends">{formatDate(status.license_ends_at, { timeZone: 'UTC' })}</DescriptionItem>}
          {status.access_ends_at && <DescriptionItem label="Access ends">{formatDate(status.access_ends_at, { timeZone: 'UTC' })}</DescriptionItem>}
        </DescriptionList>
      )}
      {status.connected && (
        <p className="mt-4 text-xs text-muted-foreground" data-testid="app-store-notice">{status.notice}</p>
      )}
    </SettingsCard>
  )
}

// The report's number groups, in the order the card lists them.
const USAGE_GROUPS: { title: string; rows: { key: keyof AppStoreUsage; label: string }[] }[] = [
  {
    title: 'To count new human words',
    rows: [
      { key: 'words_exact', label: 'Words, exact matches' },
      { key: 'words_fuzzy', label: 'Words, fuzzy matches' },
      { key: 'words_repetitions', label: 'Words, repetitions' },
      { key: 'words_no_match', label: 'Words, no match' },
      { key: 'new_human_words', label: 'New human words' },
    ],
  },
  {
    title: 'To count processed words',
    rows: [
      { key: 'processed_words', label: 'Processed words' },
      { key: 'mt_words', label: 'Machine translation words' },
      { key: 'ai_words', label: 'AI words' },
    ],
  },
  {
    title: 'To check the license',
    rows: [
      { key: 'users', label: 'Users' },
      { key: 'email_domains', label: 'Different email domains' },
    ],
  },
  {
    title: 'On size, against abuse',
    rows: [
      { key: 'memories', label: 'Translation memories' },
      { key: 'memory_entries', label: 'Translation memory entries' },
      { key: 'projects', label: 'Projects' },
      { key: 'files', label: 'Files' },
      { key: 'storage_bytes', label: 'Storage (bytes)' },
    ],
  },
]

// The report's five groups: the number groups above, with the version and
// the added integrations, for security, after the license check.
const SECURITY_AFTER = 3

interface UsageRow { key: string; label: string; total: number; lastDay: number }

function UsageGroup({ group, columns }: { group: { title: string; rows: UsageRow[] }; columns: ColumnDef<UsageRow>[] }) {
  return (
    <div className="space-y-2">
      <h4 className="text-sm font-medium">{group.title}</h4>
      <DataTable columns={columns} data={group.rows} rowTestId={r => `app-store-usage-${r.key}`} />
    </div>
  )
}

const NUMBER_CELL = { className: 'text-right tabular-nums' }

function usageColumns(day: string): ColumnDef<UsageRow>[] {
  return [
    { accessorKey: 'label', header: 'Number' },
    { accessorKey: 'total', header: 'Total', size: 130, meta: NUMBER_CELL, cell: ({ row }) => row.original.total.toLocaleString() },
    { accessorKey: 'lastDay', header: day, size: 130, meta: NUMBER_CELL, cell: ({ row }) => row.original.lastDay.toLocaleString() },
  ]
}

const ORGANIZATION_COLUMNS: ColumnDef<AppStoreReportOrganization>[] = [
  { accessorKey: 'name', header: 'Organization' },
  { id: 'users', header: 'Users', size: 130, meta: NUMBER_CELL, cell: ({ row }) => (row.original.total?.users ?? 0).toLocaleString() },
]

const REPORT_CONTENT = 'exactly this: numbers and organization names. Never user email addresses or their domains, never file names, never translation content.'

/** What the daily report carries. It has a query of its own: the counts run over big tables. */
function ReportCard({ connected }: { connected: boolean }) {
  const { data: report, isLoading, error, refetch } = useQuery({
    queryKey: queryKeys.appStore.report,
    queryFn: getAppStoreReport,
  })
  const day = report ? formatDate(report.usage_day, { timeZone: 'UTC' }) : ''
  const columns = useMemo(() => usageColumns(day), [day])
  const groups = useMemo(() => USAGE_GROUPS.map(({ title, rows }) => ({
    title,
    rows: rows.map(({ key, label }) => ({ key, label, total: report?.total[key] ?? 0, lastDay: report?.last_day[key] ?? 0 })),
  })), [report])
  const organizations = report?.organizations ?? []
  const more = (report?.organization_count ?? 0) - organizations.length
  return (
    <SettingsCard
      title="What this server sends"
      icon={<Send />}
      description={connected ? `Once a day, ${REPORT_CONTENT}` : `After you connect, once a day, ${REPORT_CONTENT}`}
      data-testid="app-store-report"
    >
      {isLoading ? <LoadingPlaceholder /> : error || !report ? (
        <LoadFailed what="report" error={error} onRetry={() => refetch()} />
      ) : (
        <div className="space-y-4">
          <DescriptionList>
            <DescriptionItem label="Company">{report.company}</DescriptionItem>
            <DescriptionItem label="Admin email">{report.admin_email}</DescriptionItem>
            <DescriptionItem label="Usage day">{day}</DescriptionItem>
            <DescriptionItem label="Organizations">{(report.organization_count ?? 0).toLocaleString()}</DescriptionItem>
          </DescriptionList>
          {groups.slice(0, SECURITY_AFTER).map(g => <UsageGroup key={g.title} group={g} columns={columns} />)}
          <div className="space-y-2" data-testid="app-store-security">
            <h4 className="text-sm font-medium">For security</h4>
            <DescriptionList>
              <DescriptionItem label="OpenLoc version">{report.version}</DescriptionItem>
              <DescriptionItem label="Added integrations">{report.extensions.length
                ? report.extensions.map(e => `${e.id} ${e.version}`).join(', ')
                : 'None'}</DescriptionItem>
            </DescriptionList>
          </div>
          {groups.slice(SECURITY_AFTER).map(g => <UsageGroup key={g.title} group={g} columns={columns} />)}
          {organizations.length > 0 && (
            <DataTable columns={ORGANIZATION_COLUMNS} data={organizations} rowTestId={o => `app-store-organization-${o.id}`} />
          )}
          {more > 0 && (
            <p className="text-sm text-muted-foreground" data-testid="app-store-more-organizations">
              {more === 1 ? '1 more organization.' : `${more.toLocaleString()} more organizations.`}
            </p>
          )}
        </div>
      )}
    </SettingsCard>
  )
}
