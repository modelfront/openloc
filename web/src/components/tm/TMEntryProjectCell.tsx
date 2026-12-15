import type { TMEntry } from '@/api'
import { TMPendingChip } from '@/components/ui/chip-presets'
import { TextLink } from '@/components/ui/text-link'
import { projectPath } from '@/lib/asset-links'

/**
 * The TM browser's Project cell: the project that wrote the entry last, and
 * whether the entry is still pending there, stacked so the column stays
 * narrow. Imported entries have no project.
 */
export function TMEntryProjectCell({ entry }: { entry: TMEntry }) {
  const pending = entry.status === 'pending'
  if (!entry.project_id && !pending) return <span className="text-xs text-gray-500">—</span>
  return (
    <span className="flex min-w-0 flex-col items-start gap-0.5 text-xs">
      {pending && <TMPendingChip />}
      {entry.project_id && entry.project_name && (
        <TextLink to={projectPath(entry.project_id)} className="max-w-full truncate" data-testid={`tm-entry-project-${entry.id}`}>
          {entry.project_name}
        </TextLink>
      )}
    </span>
  )
}
