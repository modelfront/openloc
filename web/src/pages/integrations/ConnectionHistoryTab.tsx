import { useId, useMemo, useState } from 'react'
import { listConnectionRuns, type ConnectionRun } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import type { ColumnDef } from '@/components/ui/data-table'
import { Chip, chipTextClass } from '@/components/ui/chip'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import { LanguageCode } from '@/components/ui/language-code'
import { TextLink } from '@/components/ui/text-link'
import { RelativeTime } from '@/components/ui/relative-time'
import { deliveryLinkLabel } from '@/lib/cms-connectors'
import { CursorTable } from './CursorTable'
import { RUN_KIND_LABELS, runStatusChip, syncRunSummary } from './connection-labels'

/** The paths a sync left out and why, behind a toggle. */
function SkippedList({ skipped }: { skipped: ConnectionRun['skipped'] }) {
  const [open, setOpen] = useState(false)
  const id = useId()
  return (
    <div>
      <DisclosureToggle open={open} onToggle={() => setOpen(o => !o)} controls={id} data-testid="connection-run-skipped-toggle">
        {open ? 'Hide skipped files' : 'Show skipped files'}
      </DisclosureToggle>
      {open && (
        <ul id={id} className="mt-1 space-y-0.5 text-xs text-muted-foreground" data-testid="connection-run-skipped">
          {skipped.map(s => (
            <li key={s.path}><span className="font-mono">{s.path}</span>: {s.reason}</li>
          ))}
        </ul>
      )}
    </div>
  )
}

/** What one run did: a sync's counts and its project, a delivery's language and link, a failure's error. */
export function RunDetails({ run, connectorId }: { run: ConnectionRun; connectorId: string }) {
  return (
    <div className="space-y-1 py-1 text-sm">
      {run.kind === 'sync' ? (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <span>{syncRunSummary(run)}</span>
          {run.project_id && <TextLink to={`/projects/${run.project_id}`}>Open project</TextLink>}
        </div>
      ) : (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          {run.target_language && <LanguageCode code={run.target_language} />}
          {run.external_url && <TextLink href={run.external_url} newTab>{deliveryLinkLabel(connectorId)}</TextLink>}
        </div>
      )}
      {run.status === 'failed' && run.error && <p className={chipTextClass('red')}>{run.error}</p>}
      {run.skipped?.length > 0 && <SkippedList skipped={run.skipped} />}
    </div>
  )
}

const columns = (connectorId: string): ColumnDef<ConnectionRun, unknown>[] => [
  {
    id: 'started_at',
    header: 'Started',
    size: 110,
    cell: ({ row }) => <RelativeTime at={row.original.started_at} />,
  },
  {
    id: 'kind',
    header: 'Kind',
    size: 90,
    cell: ({ row }) => RUN_KIND_LABELS[row.original.kind] ?? 'Other',
  },
  {
    id: 'status',
    header: 'Status',
    size: 120,
    cell: ({ row }) => {
      const chip = runStatusChip(row.original.status)
      return <Chip color={chip.color} data-testid="connection-run-status">{chip.label}</Chip>
    },
  },
  {
    id: 'details',
    header: 'Details',
    cell: ({ row }) => <RunDetails run={row.original} connectorId={connectorId} />,
  },
]

/** Every sync and delivery of the connection, newest first. */
export function ConnectionHistoryTab({ connectionId, connectorId }: { connectionId: number; connectorId: string }) {
  const cols = useMemo(() => columns(connectorId), [connectorId])
  return (
    <CursorTable
      queryKey={queryKeys.integrations.runs(connectionId)}
      fetchPage={(cursor, limit) => listConnectionRuns(connectionId, cursor, limit)}
      columns={cols}
      what="sync history"
      emptyMessage="No syncs yet. Press Sync now to run the first one."
      testId="connection-runs"
    />
  )
}
