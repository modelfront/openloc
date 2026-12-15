import { CircleCheck, Hourglass, Layers } from 'lucide-react'

import { exportTMX, type TMExportScope } from '@/api'
import { DownloadOptionsMenu, type DownloadOption } from '@/components/ui/download-options-menu'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'

const OPTIONS: DownloadOption<TMExportScope>[] = [
  { id: 'all', label: 'All entries', hint: 'Confirmed and pending', icon: Layers, testId: 'tm-export-all' },
  { id: 'confirmed', label: 'Confirmed only', hint: 'Without pending entries', icon: CircleCheck, testId: 'tm-export-confirmed' },
  { id: 'pending', label: 'Pending only', hint: 'Confirmed in projects that are not finished', icon: Hourglass, testId: 'tm-export-pending' },
]

interface Props {
  tmId: number
  tmName: string
  /** The memory's pending entries; none disables "Pending only". */
  pendingCount: number
}

/** The TM page's Export TMX button: a menu of which entries to export. */
export function TMExportMenu({ tmId, tmName, pendingCount }: Props) {
  const exportMut = useMutationWithToast<void, TMExportScope>({
    mutationFn: scope => exportTMX(tmId, tmName, scope),
    successMessage: 'TMX file downloaded',
    errorMessage: 'Export failed',
  })
  return (
    <DownloadOptionsMenu
      options={OPTIONS.map(o => o.id === 'pending' && pendingCount === 0
        ? { ...o, hint: 'No pending entries', disabled: true }
        : o)}
      onSelect={scope => exportMut.mutate(scope)}
      busy={exportMut.isPending}
      label="Export TMX"
      size="sm"
      testId="tm-export-btn"
    />
  )
}
