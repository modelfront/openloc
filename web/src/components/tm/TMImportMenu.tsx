import { useQuery } from '@tanstack/react-query'
import { GitCompare, History, Upload } from 'lucide-react'

import { listTMImports, type TMImport } from '@/api'
import { OptionsMenu, type MenuOption } from '@/components/ui/options-menu'
import { count } from '@/lib/plural'
import { queryKeys } from '@/lib/query-keys'

interface Props {
  tmId: number
  /** An import started here waits or runs: a second file has to wait for it. */
  importing: boolean
  /** Opens the file picker. */
  onImportFile: () => void
  onShowHistory: () => void
  /** How many held conflicts wait; the review item shows while any do. */
  conflicts: number
  onReviewConflicts: () => void
}

/** What the history option says about the TM's latest import. */
function lastImportHint(last: TMImport | undefined): string {
  if (!last) return 'No imports yet'
  if (last.status === 'completed') {
    return `Last: ${last.file_name}, ${last.imported.toLocaleString()} of ${count(last.total_units, 'unit')} imported`
  }
  const state = last.status === 'failed' ? 'failed' : last.status === 'pending' ? 'waiting' : 'in progress'
  return `Last: ${last.file_name}, ${state}`
}

/** The TM page's Import button: a menu with the file import, the import
 *  history, which names the latest import, and the review of held conflicts
 *  while any wait. */
export function TMImportMenu({ tmId, importing, onImportFile, onShowHistory, conflicts, onReviewConflicts }: Props) {
  const { data: imports } = useQuery({
    queryKey: queryKeys.tm.imports(tmId),
    queryFn: () => listTMImports(tmId),
  })
  const options: MenuOption<'file' | 'history' | 'conflicts'>[] = [
    {
      id: 'file',
      label: 'Import a file…',
      hint: importing ? 'Another import has not finished' : 'TMX, XLIFF, Excel or CSV',
      icon: Upload,
      disabled: importing,
      testId: 'tm-import-file',
    },
    {
      id: 'history',
      label: 'Import history',
      hint: lastImportHint(imports?.[0]),
      icon: History,
      separated: true,
      testId: 'tm-import-history-item',
    },
    ...(conflicts > 0 ? [{
      id: 'conflicts' as const,
      label: 'Review conflicts',
      hint: `${count(conflicts, 'unit')} ${conflicts === 1 ? 'waits' : 'wait'} for a decision`,
      icon: GitCompare,
      testId: 'tm-import-conflicts-item',
    }] : []),
  ]
  return (
    <OptionsMenu
      icon={Upload}
      label="Import"
      size="sm"
      options={options}
      onSelect={id => (id === 'file' ? onImportFile() : id === 'history' ? onShowHistory() : onReviewConflicts())}
      guide="tm.import"
      testId="tm-import-btn"
    />
  )
}
