import { TriangleAlert } from 'lucide-react'
import { downloadTMImportReport, type TMImport, type TMImportReportFormat } from '@/api/tms'
import { Alert } from '@/components/ui/alert'
import { DescriptionItem, DescriptionList } from '@/components/ui/description-list'
import { LanguagePair } from '@/components/ui/language-code'
import { TextLink } from '@/components/ui/text-link'
import { Hint } from '@/components/ui/tooltip'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { importedConflictLines, otherLanguagePairs, skippedLines, type BreakdownLine } from '@/lib/tm-import-breakdown'
import { ON_CONFLICT_LABEL } from './TMConflictPolicyField'

const REPORT_FORMATS: { id: TMImportReportFormat; label: string; hint: string }[] = [
  { id: 'tmx', label: 'TMX', hint: 'The units as a TMX file, to correct and import again' },
  { id: 'csv', label: 'CSV', hint: 'A table of the units, with the reason for each' },
]

/**
 * What became of the units of one imported file: how many it holds, how many
 * went in, and why each of the others was left out. A reason that did not
 * happen is not listed. Ends with the download of the units left out, as CSV
 * or TMX, and a warning when imported units sit in a language pair the TM
 * does not declare. An import whose row carries no reasons has no report to
 * download: it says so instead.
 */
export function TMImportBreakdown({ tmId, imp, onReviewConflicts }: {
  tmId: number
  imp: TMImport
  /** Opens the review of held conflicts, from the held-for-review line. */
  onReviewConflicts?: () => void
}) {
  const lines = skippedLines(imp.breakdown)
  const conflictLines = importedConflictLines(imp.breakdown)
  const pairs = otherLanguagePairs(imp.breakdown)
  const download = useMutationWithToast<void, TMImportReportFormat>({
    mutationFn: format => downloadTMImportReport(tmId, imp.id, format),
    successMessage: 'Skipped units downloaded',
    errorMessage: 'Download failed',
  })
  return (
    <div className="space-y-3" data-testid="tm-import-breakdown">
      <DescriptionList>
        <DescriptionItem label="Units in file">
          <span data-testid="tm-import-total">{imp.total_units.toLocaleString()}</span>
        </DescriptionItem>
        <DescriptionItem label="Imported">
          <span data-testid="tm-import-imported">{imp.imported.toLocaleString()}</span>
          {conflictLines.length > 0 && <LineList lines={conflictLines} />}
        </DescriptionItem>
        <DescriptionItem label="Skipped">
          <span data-testid="tm-import-skipped">{imp.skipped.toLocaleString()}</span>
          {lines.length > 0 && <LineList lines={lines} onReviewConflicts={onReviewConflicts} />}
        </DescriptionItem>
        <DescriptionItem label="Conflicts">
          <span data-testid="tm-import-on-conflict">{ON_CONFLICT_LABEL[imp.on_conflict] ?? ON_CONFLICT_LABEL.both}</span>
        </DescriptionItem>
      </DescriptionList>

      {lines.length > 0 && (
        <p className="text-sm" data-testid="tm-import-report-download">
          <span className="mr-2">Download skipped units</span>
          {REPORT_FORMATS.map(f => (
            <Hint key={f.id} label={f.hint}>
              <TextLink
                className="mr-2"
                onClick={() => download.mutate(f.id)}
                disabled={download.isPending}
                data-testid={`tm-import-report-${f.id}`}
              >
                {f.label}
              </TextLink>
            </Hint>
          ))}
          {imp.breakdown.report_truncated && (
            <span className="text-muted-foreground">The file lists only the first part of them.</span>
          )}
        </p>
      )}
      {imp.skipped > 0 && lines.length === 0 && (
        <p className="text-sm text-muted-foreground" data-testid="tm-import-no-reasons">
          This import has no record of why its units were skipped.
        </p>
      )}

      {pairs.length > 0 && (
        <Alert tone="warning" icon={<TriangleAlert />} title="Imported in a language pair this TM does not have" data-testid="tm-import-other-pairs">
          <p>No project looks these entries up, because the TM is not used for their languages.</p>
          <ul className="mt-1">
            {pairs.map(p => (
              <li key={`${p.source}|${p.target}`}>
                {p.count.toLocaleString()} × <LanguagePair source={p.source} targets={[p.target]} />
              </li>
            ))}
          </ul>
        </Alert>
      )}
    </div>
  )
}

/** The lines under a count, each with its own count; the held-for-review
 *  line links to the review of held conflicts. */
function LineList({ lines, onReviewConflicts }: { lines: BreakdownLine[]; onReviewConflicts?: () => void }) {
  return (
    <ul className="mt-1 space-y-1 text-muted-foreground">
      {lines.map(line => (
        <li key={line.key} data-testid={`tm-import-reason-${line.key}`}>
          <span className="text-foreground">{line.count.toLocaleString()}</span> {line.label}
          {line.key === 'held_for_review' && onReviewConflicts && (
            <TextLink className="ml-2" onClick={onReviewConflicts} data-testid="tm-import-review-conflicts">Review</TextLink>
          )}
          {line.detail && <span className="block text-xs wrap-anywhere">{line.detail}</span>}
        </li>
      ))}
    </ul>
  )
}
