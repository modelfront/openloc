// AnalysisExportMenu — downloads a saved analysis as CSV or XLSX: the icon
// beside Delete on its row in ProjectAnalysesTab (`row`), or an outline
// Download button with its label in the analysis's Expand view (`button`).
// Only a completed analysis has numbers to export.

import { FileSpreadsheet, FileText } from 'lucide-react'

import { exportAnalysis, type AnalysisExportFormat } from '../api/analyses'
import type { AnalysisRow } from '@/lib/analyses-source'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { DownloadOptionsMenu, type DownloadOption } from './ui/download-options-menu'

const OPTIONS: DownloadOption<AnalysisExportFormat>[] = [
  { id: 'xlsx', label: 'Excel (XLSX)', icon: FileSpreadsheet },
  { id: 'csv', label: 'CSV', icon: FileText },
]

export function AnalysisExportMenu({ analysis, exportFile = exportAnalysis, variant = 'row' }: {
  analysis: AnalysisRow
  variant?: 'row' | 'button'
  /** Where the file comes from; the client's export by default. */
  exportFile?: (id: number, format: AnalysisExportFormat) => Promise<void>
}) {
  const download = useMutationWithToast<void, AnalysisExportFormat>({
    mutationFn: format => exportFile(analysis.id, format),
    successMessage: (_, format) => `${OPTIONS.find(o => o.id === format)!.label} downloaded`,
    errorMessage: 'Could not download the analysis',
  })

  return (
    <DownloadOptionsMenu
      options={OPTIONS.map(o => ({ ...o, testId: `analysis-export-${analysis.id}-${o.id}` }))}
      onSelect={format => download.mutate(format)}
      busy={download.isPending}
      disabled={analysis.status !== 'completed'}
      {...(variant === 'row'
        ? { variant: 'ghost', color: 'muted', hoverColor: 'muted', iconOnly: true, ariaLabel: `Download ${analysis.name}` }
        : { size: 'sm' })}
      testId={`analysis-export-${analysis.id}`}
    />
  )
}
