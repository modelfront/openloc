import { memo, useMemo, useState } from 'react'
import { isReviewFormat } from '@/api/download'
import type { RejectReason, RejectedRow, ReimportChange, ReimportResult } from '@/api/files'
import { TrackedChange } from '@/components/TrackedChange'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { DataTable, type ColumnDef } from '@/components/ui/data-table'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { count } from '@/lib/plural'
import { UPDATE_SOURCE_LABELS } from '@/lib/file-update'

/** What the user chose in the preview, sent with the apply. */
export interface ImportChoices {
  confirmChanged: boolean
  reviewer: string
  keepLocks: boolean
}

const STATUS_LABEL: Record<string, string> = {
  needs_review: 'Draft',
  approved: 'Confirmed',
  auto_approved: 'Auto-approved',
}

const REJECT_REASON_LABEL: Record<RejectReason, string> = {
  tags: 'a tag is missing, extra or out of order',
  source_changed: 'the row has no segment ID and its source text changed since the export',
  unknown_row: 'the row matches no segment',
  duplicate: 'a second row for the same segment',
}

/** Why a row was not imported. A changed source on a row that kept its
 *  segment ID comes from an Excel sort of some columns only. */
function rejectReasonLabel(row: RejectedRow): string {
  if (row.reason === 'source_changed' && row.key) {
    return 'its source text no longer matches its segment; sort or filter the whole table, never single columns'
  }
  return REJECT_REASON_LABEL[row.reason] ?? row.reason
}

type PreviewMeta = { confirmChanged: boolean }

const columns: ColumnDef<ReimportChange>[] = [
  { id: 'number', header: '#', size: 56, cell: ({ row }) => <span className="tabular-nums text-muted-foreground">{row.original.number}</span> },
  { id: 'source', header: 'Source', cell: ({ row }) => <span className="whitespace-pre-wrap">{row.original.source}</span> },
  {
    id: 'change', header: 'Target', cell: ({ row }) => (
      <span className="whitespace-pre-wrap" data-testid="import-preview-change">
        <TrackedChange removed={row.original.old_text} added={row.original.new_text} />
      </span>
    ),
  },
  {
    id: 'status', header: 'Status', size: 170, cell: ({ row, table }) => {
      // The dry run ran without the choice; "Confirmed" turns its drafts into confirmations.
      const confirmed = (table.options.meta as PreviewMeta | undefined)?.confirmChanged
      const newStatus = confirmed && row.original.new_status === 'needs_review' ? 'approved' : row.original.new_status
      const from = STATUS_LABEL[row.original.old_status] ?? row.original.old_status
      const to = STATUS_LABEL[newStatus] ?? newStatus
      return <span className="text-muted-foreground">{from === to ? to : `${from} → ${to}`}</span>
    },
  },
]

const previewRowTestId = () => 'import-preview-row'

/** The changed segments. Memoized: typing the reviewer's name does not
 *  re-render, and re-diff, up to 1,000 rows. */
const PreviewTable = memo(function PreviewTable({ changes, confirmChanged }: { changes: ReimportChange[]; confirmChanged: boolean }) {
  const meta = useMemo<PreviewMeta>(() => ({ confirmChanged }), [confirmChanged])
  return <DataTable columns={columns} data={changes} meta={meta} rowTestId={previewRowTestId} />
})

interface Props {
  open: boolean
  fileName: string
  /** The dry run's report; kept while the dialog closes. */
  result: ReimportResult | null
  applying: boolean
  onApply: (choices: ImportChoices) => void
  onCancel: () => void
  /** The import is for a filtered view task: the file's other segments are other tasks'. */
  viewTask?: boolean
}

/**
 * The preview of an import (XLIFF or review file): what changes, what is
 * skipped and why, then Apply. A review file asks what status the changed
 * segments take and who the reviewer is; an XLIFF that unlocks segments asks
 * whether to keep them locked.
 */
export function ImportPreviewDialog({ open, fileName, result, applying, onApply, onCancel, viewTask = false }: Props) {
  return (
    // Stays open while the import runs, so a close cannot drop the request's
    // result or the typed reviewer name.
    <Dialog open={open} keepOpen={applying} onOpenChange={open => { if (!open) onCancel() }}>
      <DialogContent className="sm:max-w-5xl" data-testid="import-preview">
        {/* Keyed by the file, so a new pick starts from fresh choices. */}
        {result && <PreviewBody key={fileName} open={open} fileName={fileName} result={result} applying={applying} onApply={onApply} onCancel={onCancel} viewTask={viewTask} />}
      </DialogContent>
    </Dialog>
  )
}

function PreviewBody({ fileName, result: r, applying, onApply, onCancel, viewTask }: Props & { result: ReimportResult }) {
  const review = isReviewFormat(r.format)
  const [status, setStatus] = useState<'review' | 'confirmed'>('review')
  const [reviewer, setReviewer] = useState(r.suggested_reviewer ?? '')
  const [keepLocks, setKeepLocks] = useState(false)

  const changes = r.updated + r.status_changed + r.locked + (keepLocks ? 0 : r.unlocked)
  const nothing = changes === 0 && r.comments === 0
  const summary = [
    count(r.updated, 'segment') + ' changed',
    r.status_changed > 0 ? `${count(r.status_changed, 'segment')} ${r.status_changed === 1 ? 'takes' : 'take'} the file's status` : null,
    r.approved_overwritten > 0 ? `${count(r.approved_overwritten, 'confirmed segment')} overwritten` : null,
    r.locked > 0 ? `${r.locked.toLocaleString()} locked` : null,
    r.unlocked > 0 && !keepLocks ? `${r.unlocked.toLocaleString()} unlocked` : null,
    review ? `${count(r.comments, 'comment')} added` : null,
  ].filter(Boolean).join(' · ')
  const skipped = [
    r.skipped_locked > 0 ? `${count(r.skipped_locked, 'locked segment')}` : null,
    r.skipped_held > 0 ? `${count(r.skipped_held, 'segment')} someone has open in the editor` : null,
  ].filter(Boolean)

  return (
    <>
      <DialogHeader>
        <DialogTitle>{UPDATE_SOURCE_LABELS[review ? r.format : 'xliff_reimport']}</DialogTitle>
        <DialogDescription>
          {fileName}: <span data-testid="import-preview-summary">{summary}</span>
        </DialogDescription>
      </DialogHeader>

      <div className="space-y-3 overflow-y-auto max-h-[60vh]">
        {r.rejected > 0 && (
          <Alert tone="warning" title={`${count(r.rejected, 'row')} not imported`} data-testid="import-preview-rejected">
            <ul className="mt-1 space-y-0.5">
              {(r.rejected_rows ?? []).map(row => (
                <li key={`${row.number}-${row.key ?? ''}-${row.reason}`}>{row.number ? `Row ${row.number}` : 'A row'}: {rejectReasonLabel(row)}</li>
              ))}
              {r.rejected_truncated && <li>…and more</li>}
            </ul>
            <p className="mt-1">Fix these segments in the editor, or correct the file and import it again.</p>
          </Alert>
        )}
        {!review && r.extra_in_upload > 0 && (
          <Alert tone="warning" title={`${count(r.extra_in_upload, 'segment')} in the file not in this task`} data-testid="import-preview-extra">
            <p className="mt-1">{r.extra_in_upload === 1 ? 'It' : 'They'} will not be imported. {viewTask
              ? 'Only the segments of this view task change.'
              : 'Download the XLIFF again after splitting or joining segments.'}</p>
          </Alert>
        )}
        {skipped.length > 0 && (
          <p className="text-sm text-muted-foreground" data-testid="import-preview-skipped">
            Not changed: {skipped.join(', ')}.
          </p>
        )}
        {r.changes.length > 0 && (
          <>
            <PreviewTable changes={r.changes} confirmChanged={review && status === 'confirmed'} />
            {r.changes_truncated && (
              <p className="text-xs text-muted-foreground">Showing the first {r.changes.length.toLocaleString()} of {r.updated.toLocaleString()} changed segments.</p>
            )}
          </>
        )}

        {review && (
          <div className="grid gap-3">
            <FormField label="Import edited segments as">
              <ChoiceToggle
                value={status}
                onChange={setStatus}
                options={[
                  { value: 'review', label: 'Draft' },
                  { value: 'confirmed', label: 'Confirmed' },
                ]}
                aria-label="Status of edited segments"
                data-testid="import-preview-status"
              />
            </FormField>
            <FormField label="Reviewer">
              <Input
                value={reviewer}
                onChange={e => setReviewer(e.target.value)}
                maxLength={200}
                placeholder="Name of the person who reviewed the file"
                data-testid="import-preview-reviewer"
              />
            </FormField>
          </div>
        )}
        {!review && r.unlocked > 0 && (
          <CheckboxField
            checked={keepLocks}
            onChange={setKeepLocks}
            label="Keep locked segments locked"
            description={`The file unlocks ${count(r.unlocked, 'locked segment')}. Keep them locked and unchanged.`}
            data-testid="import-preview-keep-locks"
          />
        )}
      </div>

      <DialogFooter>
        <Button variant="outline" onClick={onCancel} disabled={applying}>Cancel</Button>
        <Button
          onClick={() => onApply({ confirmChanged: review && status === 'confirmed', reviewer: review ? reviewer : '', keepLocks })}
          loading={applying}
          disabled={nothing}
          disabledReason={nothing ? 'The file changes nothing.' : undefined}
          data-testid="import-preview-apply"
        >
          Import
        </Button>
      </DialogFooter>
    </>
  )
}
