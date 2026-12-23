import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { listTMImports, type TMImport } from '@/api/tms'
import { QueryBoundary } from '@/components/layout/QueryBoundary'
import { EmptyState } from '@/components/layout/EmptyState'
import { Alert } from '@/components/ui/alert'
import { Chip, type ChipColor } from '@/components/ui/chip'
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import { formatDateTime } from '@/lib/datetime-format'
import { queryKeys } from '@/lib/query-keys'
import { isUnfinishedImport, unfinishedImportText } from '@/lib/tm-import-breakdown'
import { TMImportBreakdown } from './TMImportBreakdown'

interface Props {
  tmId: number
  open: boolean
  onClose: () => void
  /** The import to show opened: the one that just finished. Without it the
   *  latest import is the open one. */
  openImportId?: number | null
  /** Opens the review of the conflicts imports held. */
  onReviewConflicts?: () => void
}

const STATUS: Record<string, { label: string; color: ChipColor }> = {
  pending: { label: 'Waiting', color: 'grey' },
  processing: { label: 'Importing', color: 'blue' },
  completed: { label: 'Completed', color: 'green' },
  failed: { label: 'Failed', color: 'red' },
}

/** How often the open list is read again while an import waits or runs. */
const POLL_MS = 3000

function statusOf(imp: TMImport) {
  return Object.hasOwn(STATUS, imp.status) ? STATUS[imp.status] : { label: imp.status, color: 'grey' as const }
}

/**
 * The TM's latest imports, newest first: each with its file, when it ran,
 * how it ended and what became of the file's units. Opens after an import
 * finishes, on that import, and from the Import history item of the TM
 * browser's Import menu.
 */
export function TMImportHistoryDialog({ tmId, open, onClose, openImportId, onReviewConflicts }: Props) {
  const query = useQuery({
    queryKey: queryKeys.tm.imports(tmId),
    queryFn: () => listTMImports(tmId),
    enabled: open,
    // An import can wait or run long after the page that started it is gone.
    refetchInterval: q => q.state.data?.some(isUnfinishedImport) ? POLL_MS : false,
  })
  return (
    <Dialog open={open} onOpenChange={v => !v && onClose()}>
      <DialogContent className="sm:max-w-xl max-h-[80vh] flex flex-col" data-testid="tm-import-history">
        <DialogHeader>
          <DialogTitle>Import history</DialogTitle>
          <DialogDescription>The last 10 files imported into this TM, newest first.</DialogDescription>
        </DialogHeader>
        <div className="overflow-y-auto flex-1 -mx-6 px-6">
          <QueryBoundary query={query} what="imports">
            {imports => imports.length === 0
              ? <EmptyState message="Nothing has been imported into this TM yet." size="panel" />
              : <ImportList key={openImportId ?? imports[0].id} tmId={tmId} imports={imports} initialOpen={openImportId ?? imports[0].id} onReviewConflicts={onReviewConflicts} />}
          </QueryBoundary>
        </div>
      </DialogContent>
    </Dialog>
  )
}

function ImportList({ tmId, imports, initialOpen, onReviewConflicts }: {
  tmId: number
  imports: TMImport[]
  initialOpen: number
  onReviewConflicts?: () => void
}) {
  const [openId, setOpenId] = useState<number | null>(initialOpen)
  return (
    <ul className="divide-y divide-border">
      {imports.map(imp => {
        const isOpen = imp.id === openId
        const status = statusOf(imp)
        const noCounts = unfinishedImportText(imp)
        const bodyId = `tm-import-${imp.id}`
        return (
          <li key={imp.id} className="py-3" data-testid="tm-import-row" data-import-id={imp.id}>
            <div className="flex items-center gap-2">
              <DisclosureToggle
                variant="row"
                open={isOpen}
                onToggle={() => setOpenId(isOpen ? null : imp.id)}
                controls={bodyId}
                className="flex-1"
              >
                <span className="truncate">{imp.file_name}</span>
              </DisclosureToggle>
              <span className="shrink-0 text-xs text-muted-foreground">{formatDateTime(imp.created_at)}</span>
              <Chip color={status.color} className="shrink-0" data-testid="tm-import-status">{status.label}</Chip>
            </div>
            {isOpen && (
              <div id={bodyId} className="mt-3 space-y-3 pl-5.5">
                {imp.status === 'failed' && (
                  <Alert tone="error" data-testid="tm-import-error">{imp.error_message || 'The import failed.'}</Alert>
                )}
                {noCounts
                  ? <p className="text-sm text-muted-foreground" data-testid="tm-import-no-counts">{noCounts}</p>
                  : <TMImportBreakdown tmId={tmId} imp={imp} onReviewConflicts={onReviewConflicts} />}
              </div>
            )}
          </li>
        )
      })}
    </ul>
  )
}
