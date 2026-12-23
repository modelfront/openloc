import { useEffect, useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { toast } from 'sonner'
import { Store, Send, RefreshCw, Activity } from 'lucide-react'
import {
  getMe, getAppStoreStatus, getAppStoreReport, getAppStoreFeatureUse, startAppStoreConnect, disconnectAppStore, syncAppStore, setAppStoreFeatureUse,
  type AppStoreStatus, type AppStoreFeatureUse, type AppStoreUsage, type AppStoreReportOrganization, type AppStoreFirstSteps,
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
import { Switch } from '@/components/ui/switch'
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
        {me.is_instance_admin && <StoreConnection email={me.email} />}
        {isAdminRole(me.role) && <FeatureUseCard />}
        {isAdminRole(me.role) && <AllowedIntegrationsCard canWrite />}
      </div>
    </PageContainer>
  )
}

/** This server's Store connection and what it reports. email is the caller's login. */
function StoreConnection({ email }: { email: string }) {
  const [params, setParams] = useSearchParams()
  const navigate = useNavigate()
  const [confirmDisconnect, setConfirmDisconnect] = useState(false)
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: queryKeys.appStore.status,
    queryFn: getAppStoreStatus,
  })

  // Announce the outcome once, then drop it from the address. A connect
  // begun on Start goes back to the Start page for the next step.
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
        email={email}
        status={data}
        connecting={connect.isPending}
        onConnect={() => connect.mutate()}
        syncing={sync.isPending}
        onSync={() => sync.mutate()}
        onDisconnect={() => setConfirmDisconnect(true)}
      />
      <ReportCard status={data} />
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

function ConnectionCard({ email, status, connecting, onConnect, syncing, onSync, onDisconnect }: {
  email: string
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
        : <>
          Connecting opens the Store, where you sign in, accept the Store Terms and choose how you use OpenLoc. Free access is for organizations that translate their own content.
          {!status.managed && <span className="mt-1 block" data-testid="app-store-same-email">Sign in to the Store with <strong>{email}</strong>, your OpenLoc login. The Store accepts work emails only.</span>}
        </>}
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

// Only a server we host and share sends email domains.
const SHARED_ORGANIZATION_COLUMNS: ColumnDef<AppStoreReportOrganization>[] = [...ORGANIZATION_COLUMNS, { id: 'email_domain', header: 'Email domain', cell: ({ row }) => row.original.email_domain ?? '—' }]

// The report's feature names as the preview shows them, in its order.
const FEATURE_LABELS: Record<string, string> = {
  projects: 'Projects', files: 'Files', editor: 'Editor', tm: 'Translation memories', terms: 'Terminology',
  mt: 'Machine translation', ai_steps: 'AI steps', qa: 'QA', workflows: 'Workflows', views: 'Views',
  vendors: 'Vendors', portal: 'Portal', assistant: 'Assistant', dashboards: 'Dashboards',
  integrations: 'Integrations', api: 'API', mcp: 'MCP',
}
const FEATURE_ORDER = Object.keys(FEATURE_LABELS)
// A feature the preview does not know yet goes last.
function featureRank(f: string) {
  const i = FEATURE_ORDER.indexOf(f)
  return i < 0 ? FEATURE_ORDER.length : i
}

/** An organization's feature use as one line: "Editor 5, MCP 2". */
function featureUseLine(uses?: Record<string, number>): string {
  const entries = Object.entries(uses ?? {}).sort(([a], [b]) => featureRank(a) - featureRank(b))
  if (!entries.length) return '—'
  return entries.map(([f, n]) => `${FEATURE_LABELS[f] ?? f} ${n.toLocaleString()}`).join(', ')
}

const FEATURE_USE_COLUMNS: ColumnDef<AppStoreReportOrganization>[] = [
  { id: 'active_users', header: 'Active users', size: 130, meta: NUMBER_CELL, cell: ({ row }) => (row.original.active_users ?? 0).toLocaleString() },
  { id: 'feature_uses', header: 'Uses per feature', cell: ({ row }) => featureUseLine(row.original.feature_uses) },
]

// Each step with how many the organization has in total: projects and files
// from its usual numbers, the other three from its step counts.
const FIRST_STEPS: { key: keyof AppStoreFirstSteps; label: string; total: (o: AppStoreReportOrganization) => number }[] = [
  { key: 'project', label: 'Projects created', total: o => o.total?.projects ?? 0 },
  { key: 'file', label: 'Files uploaded', total: o => o.total?.files ?? 0 },
  { key: 'confirmed_segment', label: 'Segments confirmed', total: o => o.steps_total?.confirmed_segments ?? 0 },
  { key: 'ai_key', label: 'AI keys added', total: o => o.steps_total?.ai_keys ?? 0 },
  { key: 'invite', label: 'Invites sent', total: o => o.steps_total?.invites ?? 0 },
]

const FIRST_STEP_COLUMNS: ColumnDef<AppStoreReportOrganization>[] = [
  ...FIRST_STEPS.map(({ key, label, total }): ColumnDef<AppStoreReportOrganization> => ({
    id: key, header: label, size: 150,
    cell: ({ row }) => {
      const day = row.original.first_steps?.[key]
      // A day with no time: UTC, so no zone moves it.
      return day ? `${formatDate(day, { timeZone: 'UTC' })} · ${total(row.original).toLocaleString()}` : '—'
    },
  })),
]

/** Feature use and first steps of the organization signed in to, while the server counts them. */
function FeatureUseTables({ organizations, day }: { organizations: AppStoreReportOrganization[]; day: string }) {
  return (
    <>
      <div className="space-y-2">
        <h4 className="text-sm font-medium">Feature use on {day}</h4>
        <DataTable columns={FEATURE_USE_COLUMNS} data={organizations} rowTestId={o => `app-store-feature-use-${o.id}`} />
      </div>
      <div className="space-y-2">
        <h4 className="text-sm font-medium">First steps</h4>
        <p className="text-xs text-muted-foreground">The date each was first done, and how many times in total. Only dates and counts are sent.</p>
        <DataTable columns={FIRST_STEP_COLUMNS} data={organizations} rowTestId={o => `app-store-first-steps-${o.id}`} />
      </div>
    </>
  )
}

/** The organization's own feature use setting: owner/admin only, so a member of another role never asks for it.
 *  Only the switch changes it, and the switch invalidates it, so the card and the report share one read. */
function useFeatureUse(enabled: boolean) {
  return useQuery({ queryKey: queryKeys.appStore.featureUse, queryFn: getAppStoreFeatureUse, enabled, staleTime: Infinity })
}

/** The organization's own feature use switch, for its owner or admin, on a server the Store does not share; a shared one always sends feature use.
 *  The cached setting follows the click at once, so the report tables it hides go with it; a failed save puts it back. */
function FeatureUseCard() {
  const queryClient = useQueryClient()
  const { data, error, refetch } = useFeatureUse(true)
  const setCached = (send: boolean) =>
    queryClient.setQueryData<AppStoreFeatureUse>(queryKeys.appStore.featureUse, old => old && { ...old, send })
  const mutation = useMutationWithToast({
    mutationFn: setAppStoreFeatureUse,
    successMessage: (_, send) => send ? 'This organization sends feature use.' : 'This organization no longer sends feature use.',
    errorMessage: 'Could not change feature use',
    invalidateKeys: [queryKeys.appStore.featureUse, queryKeys.appStore.status, queryKeys.appStore.report],
    onError: (_, send) => setCached(!send),
  })
  if (data?.shared || (!data && !error)) return null
  const toggle = (send: boolean) => {
    setCached(send)
    mutation.mutate(send)
  }
  return (
    <SettingsCard title="Feature use" icon={<Activity />} data-testid="app-store-feature-use">
      {!data ? <LoadFailed what="feature use setting" error={error} onRetry={() => refetch()} /> : (
        <label className="flex cursor-pointer items-start gap-3">
          <Switch
            checked={data.send}
            onCheckedChange={toggle}
            loading={mutation.isPending}
            aria-label="Send feature use"
            data-testid="app-store-feature-use-switch"
          />
          <span>
            <span className="block text-sm font-medium">Send feature use</span>
            <span className="block text-xs text-muted-foreground">
              Counts of how this organization uses OpenLoc. No names, emails or content.
            </span>
          </span>
        </label>
      )}
    </SettingsCard>
  )
}

const REPORT_CONTENT = 'exactly this: numbers and organization names. Never user email addresses or their domains, never file names, never translation content.'
const REPORT_CONTENT_WITH_DOMAINS = 'exactly this: numbers, organization names and each organization’s email domain. Never user email addresses, never file names, never translation content.'

/** What the daily report carries. It has a query of its own: the counts run over big tables. */
function ReportCard({ status }: { status: AppStoreStatus }) {
  const connected = status.connected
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
  const { data: me } = useQuery({ queryKey: queryKeys.me.all, queryFn: getMe })
  // Read only by an owner or admin; for anyone else the report alone decides.
  const { data: featureUse } = useFeatureUse(isAdminRole(me?.role))
  const organizations = report?.organizations ?? []
  const content = status.shared ? REPORT_CONTENT_WITH_DOMAINS : REPORT_CONTENT
  const more = (report?.organization_count ?? 0) - organizations.length
  // Feature use is each organization's own: the tables show only the one signed in to,
  // and only when the report carries its feature use (it sends it).
  const own = organizations.filter(o => me?.tenant_id !== undefined && o.id === String(me.tenant_id)
    && (o.feature_uses !== undefined || o.first_steps !== undefined || o.active_users !== undefined))
  return (
    <SettingsCard
      title="What this server sends"
      icon={<Send />}
      description={connected ? `Once a day, ${content}` : `After you connect, once a day, ${content}`}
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
            <DataTable columns={status.shared ? SHARED_ORGANIZATION_COLUMNS : ORGANIZATION_COLUMNS} data={organizations} rowTestId={o => `app-store-organization-${o.id}`} />
          )}
          {featureUse?.send !== false && own.length > 0 && <FeatureUseTables organizations={own} day={day} />}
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
