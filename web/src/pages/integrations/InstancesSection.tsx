import { Link } from 'react-router-dom'
import type { Connection } from '@/api'
import { instanceNoun } from '@/lib/cms-connectors'
import { DataTable, type ColumnDef } from '@/components/ui/data-table'
import { Chip } from '@/components/ui/chip'
import { CreateButton } from '@/components/ui/create-button'
import { TextLink } from '@/components/ui/text-link'
import { SectionHeader } from '@/components/layout/SectionHeader'
import { EmptyState } from '@/components/layout/EmptyState'
import { RelativeTime } from '@/components/ui/relative-time'
import { connectionStatus, syncScheduleText } from './connection-labels'
import { ADMIN_ONLY_REASON } from './useIntegrations'

export const instancePath = (id: number) => `/integrations/connections/${id}`
const newInstancePath = (connectorId: string) => `/integrations/connections/new?ext=${encodeURIComponent(connectorId)}`

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

const COLUMNS: ColumnDef<Connection, unknown>[] = [
  {
    id: 'name',
    header: 'Name',
    cell: ({ row }) => (
      <TextLink to={instancePath(row.original.id)} className="block truncate" data-testid="connection-link">
        {row.original.name}
      </TextLink>
    ),
  },
  {
    id: 'status',
    header: 'Status',
    size: 160,
    cell: ({ row }) => {
      const s = connectionStatus(row.original)
      return <Chip color={s.color} data-testid="connection-status">{s.label}</Chip>
    },
  },
  {
    id: 'last_sync',
    header: 'Last sync',
    size: 110,
    cell: ({ row }) => (row.original.last_sync_at ? <RelativeTime at={row.original.last_sync_at} /> : 'Never'),
  },
  {
    id: 'schedule',
    header: 'Schedule',
    size: 180,
    cell: ({ row }) => syncScheduleText(row.original.sync_interval_minutes),
  },
]

/**
 * What a content connector syncs, on its own page: GitHub's repos, another
 * connector's sources. Owners and admins add one while the integration is
 * added and runs; the ones a removed integration left behind stay listed,
 * stopped.
 */
export function InstancesSection({ connectorId, connections, added, canWrite, stopped }: {
  connectorId: string
  /** This connector's own. */
  connections: Connection[]
  /** The integration is added, so it can take another one. */
  added: boolean
  canWrite: boolean
  /** Why the integration does not run now (its Store access stopped): Add is disabled with it. */
  stopped?: string
}) {
  const [one, many] = instanceNoun(connectorId)
  const label = `Add ${one}`
  const disabledReason = !canWrite ? ADMIN_ONLY_REASON : stopped
  return (
    <section data-testid="instances-section">
      <SectionHeader
        title={capitalize(many)}
        action={added && (disabledReason ? (
          <CreateButton disabled disabledReason={disabledReason} data-testid="instance-add">{label}</CreateButton>
        ) : (
          <CreateButton nativeButton={false} render={<Link to={newInstancePath(connectorId)} />} data-testid="instance-add">
            {label}
          </CreateButton>
        ))}
      />
      {connections.length === 0 ? <EmptyState message={`No ${many} yet.`} /> : (
        <DataTable columns={COLUMNS} data={connections} rowTestId={c => `connection-row-${c.id}`} />
      )}
    </section>
  )
}
