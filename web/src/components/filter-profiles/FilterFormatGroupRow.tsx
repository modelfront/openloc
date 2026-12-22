// The group row of one file format in the file configurations list: the
// format's name opens and closes its configurations; beside it sit the
// extensions (the format's own, then the org's extra ones), the organization default and the number of configurations shown.

import type { FilterProfile } from '@/api'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import { SectionInfo } from '@/components/ui/section-info'
import { FILTER_FORMAT_EXTENSIONS, FILTER_FORMAT_LABELS, FILTER_FORMAT_NOTES, type FilterFormat } from '@/lib/filter-formats'
import { profileLabel } from '@/lib/segmentation'

export function FilterFormatGroupRow({ format, count, orgDefault, extraEndings = [], open, onToggle }: {
  format: FilterFormat
  /** The configurations under the row. */
  count: number
  /** The org default in effect for the format. */
  orgDefault: FilterProfile | undefined
  /** The extra file endings the format's configurations read. */
  extraEndings?: string[]
  open: boolean
  onToggle: () => void
}) {
  const label = FILTER_FORMAT_LABELS[format]
  const note = FILTER_FORMAT_NOTES[format]
  return (
    <div className="flex min-w-0 items-center gap-2">
      <DisclosureToggle open={open} onToggle={onToggle} variant="row" className="shrink-0 font-medium"
        data-testid={`filter-profile-group-${format}`}>
        {label}
      </DisclosureToggle>
      <span className="truncate text-xs text-muted-foreground">
        {[FILTER_FORMAT_EXTENSIONS[format], ...extraEndings].filter(Boolean).join(', ')}{orgDefault && ` · Org default: ${profileLabel(orgDefault)}`}
      </span>
      {note && <SectionInfo label={`About ${label} files`} size="sm">{note}</SectionInfo>}
      <span className="ml-auto shrink-0 text-xs text-muted-foreground">
        {count === 1 ? '1 configuration' : `${count} configurations`}
      </span>
    </div>
  )
}
