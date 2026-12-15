import { listConnectionItems, type ConnectionItem } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import type { ColumnDef } from '@/components/ui/data-table'
import { RelativeTime } from '@/components/ui/relative-time'
import { CursorTable } from './CursorTable'
import { shortVersion } from './connection-labels'
import { Hint } from '@/components/ui/tooltip'

const COLUMNS: ColumnDef<ConnectionItem, unknown>[] = [
  {
    id: 'path',
    header: 'Path',
    cell: ({ row }) => <Hint label={row.original.path}><span className="block truncate">{row.original.path}</span></Hint>,
  },
  {
    id: 'version',
    header: 'Version',
    size: 130,
    cell: ({ row }) => (
      <Hint label={row.original.version}><span className="font-mono text-xs">{shortVersion(row.original.version)}</span></Hint>
    ),
  },
  {
    id: 'synced_at',
    header: 'Synced',
    size: 110,
    cell: ({ row }) => <RelativeTime at={row.original.synced_at} />,
  },
]

/** The files the connection took in, each at the version last synced. */
export function ConnectionItemsTab({ connectionId }: { connectionId: number }) {
  return (
    <CursorTable
      queryKey={queryKeys.integrations.items(connectionId)}
      fetchPage={(cursor, limit) => listConnectionItems(connectionId, cursor, limit)}
      columns={COLUMNS}
      what="synced items"
      emptyMessage="Nothing synced yet. Press Sync now to take in the repository's files."
      testId="connection-items"
    />
  )
}
