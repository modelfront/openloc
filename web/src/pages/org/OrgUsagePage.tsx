import { useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { BarChart3 } from 'lucide-react'
import { getMe, getOrgUsage, type OrgUsage, type OrgUsageMonth } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { formatDate, formatMonth } from '@/lib/datetime-format'
import { formatFileSize } from '@/lib/file-size'
import { storePlanLabel } from '@/lib/store-plan'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { Chip } from '@/components/ui/chip'
import { DataTable } from '@/components/ui/data-table'
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list'
import { OrgPageFrame } from './OrgPageFrame'

const NUMBER_CELL = { className: 'text-right tabular-nums' }

const COLUMNS: ColumnDef<OrgUsageMonth>[] = [
  { accessorKey: 'month', header: 'Month', cell: ({ row }) => formatMonth(row.original.month) },
  { accessorKey: 'new_human_words', header: 'New human words', size: 160, meta: NUMBER_CELL, cell: ({ row }) => row.original.new_human_words.toLocaleString() },
  { accessorKey: 'processed_words', header: 'Processed words', size: 160, meta: NUMBER_CELL, cell: ({ row }) => row.original.processed_words.toLocaleString() },
  { accessorKey: 'storage_bytes', header: 'Storage', size: 120, meta: NUMBER_CELL, cell: ({ row }) => formatFileSize(row.original.storage_bytes) },
]

/** From this share of a limit on, the page says it is almost reached. */
const ALMOST = 0.9

/**
 * The plan's numbers of a year (a test organization: of a month) next to what
 * counts against them: the words since the period began, the storage now. A full storage refuses a new file.
 * Past the processed words, bulk machine work runs on the day's allowance.
 */
function PlanLimits({ usage }: { usage: OrgUsage }) {
  const l = usage.limits
  const used = usage.used
  if (!l || !used) return null
  const words = (n: number) => n.toLocaleString()
  const storage = l.storage_bytes ?? 0
  const today = usage.today
  const rows = [
    { label: 'Processed words', limit: l.processed_words ?? 0, used: used.processed_words, show: words },
    { label: 'New human words', limit: l.new_human_words ?? 0, used: used.new_human_words, show: words },
  ].filter(r => r.limit > 0)
  if (rows.length === 0 && storage <= 0) return null
  // A test organization's limits are per month; past a word limit its new work stops.
  const month = l.period === 'month'
  const monthUsedUp = month && rows.some(r => r.used >= r.limit)
  return (
    <div className="p-4 space-y-2" data-testid="org-usage-limits">
      <p className="text-sm font-medium">
        {month ? 'Used this month' : 'Used of the plan'}{usage.period_start ? `: words since ${formatDate(usage.period_start, { timeZone: 'UTC' })}, storage today` : ''}
      </p>
      <DescriptionList>
        {rows.map(r => (
          <DescriptionItem key={r.label} label={r.label}>{r.show(r.used)} of {r.show(r.limit)} per {month ? 'month' : 'year'}</DescriptionItem>
        ))}
        {today && (
          <DescriptionItem label="Allowance today">
            <span className="inline-flex items-center gap-2" data-testid="org-usage-today">
              {words(today.used)} of {words(today.allowed)} words
              {today.used >= today.allowed && <Chip color="yellow">Used</Chip>}
            </span>
          </DescriptionItem>
        )}
        {storage > 0 && (
          <DescriptionItem label="Storage">
            <span className="inline-flex items-center gap-2">
              {formatFileSize(used.storage_bytes)} of {formatFileSize(storage)}
              {used.storage_bytes >= storage
                ? <Chip color="red">Full</Chip>
                : used.storage_bytes >= storage * ALMOST && <Chip color="yellow">Almost full</Chip>}
            </span>
          </DescriptionItem>
        )}
      </DescriptionList>
      <p className="text-sm text-muted-foreground">
        {usage.limits_scope === 'server' && 'These numbers are for the whole server: all its organizations count together. '}
        {storage > 0 && 'A new file must fit in the storage. Deleting projects frees storage.'}
      </p>
      {monthUsedUp && (
        <p className="text-sm text-muted-foreground" data-testid="org-usage-month-note">
          The words of this month are used: new work stops until next month (UTC). Work in the editor goes on.
        </p>
      )}
      {today && (
        <p className="text-sm text-muted-foreground" data-testid="org-usage-today-note">
          The processed words of the plan are used. Machine pre-translation and AI steps now run on an allowance of words a day, counted in UTC.
          When the day's allowance is used, a run waits and goes on by itself the next day. Work in the editor is not slowed.
        </p>
      )}
    </div>
  )
}

/**
 * The Organization page's Usage tab: new human words, processed words and
 * storage per month, the same numbers the daily report sends the
 * Store. Owner/admin: the routes in App.tsx send everyone else away.
 */
export default function OrgUsagePage() {
  const { data, isLoading, error, refetch } = useQuery({ queryKey: queryKeys.orgUsage, queryFn: getOrgUsage })
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const access = me?.shared_access
  const trialEnds = access?.state === 'trial' && access.access_ends_at ? `, ends on ${formatDate(access.access_ends_at, { timeZone: 'UTC' })}` : ''
  const summary = data?.counted_through
    ? `Counted through ${formatDate(data.counted_through, { timeZone: 'UTC' })}${data.plan ? ` · Plan: ${storePlanLabel(data.plan)}${trialEnds}` : ''}`
    : undefined
  return (
    <OrgPageFrame>
      <SettingsCard
        title="Usage"
        icon={<BarChart3 />}
        summary={summary}
        description="New human words are words with no match that a person confirms. Processed words are every word that goes through OpenLoc. Storage is the size of the files of your projects. Words are counted once a day, in UTC."
        flush
        data-testid="org-usage"
      >
        {isLoading ? <LoadingPlaceholder /> : error || !data ? (
          <LoadFailed what="usage" error={error} onRetry={() => refetch()} />
        ) : (
          <>
            <PlanLimits usage={data} />
            {data.months.length === 0 ? (
              <p className="p-4 text-sm text-muted-foreground" data-testid="org-usage-empty">Nothing counted yet. The first day is counted the day after.</p>
            ) : (
              <DataTable columns={COLUMNS} data={[...data.months].reverse()} rowTestId={m => `org-usage-${m.month}`} />
            )}
          </>
        )}
      </SettingsCard>
    </OrgPageFrame>
  )
}
