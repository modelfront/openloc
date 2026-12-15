// Says that the file types with configurations are not the whole list of
// supported file types, and links to that list. Shown under the settings
// card's pickers, one per file type.
import { TextLink } from '@/components/ui/text-link'
import { SUPPORTED_FORMATS_DOC_PATH } from '@/lib/filter-formats'
import { cn } from '@/lib/utils'

export function OtherFileTypesNote({ className }: { className?: string }) {
  return (
    <p className={cn('text-xs text-muted-foreground', className)} data-testid="other-file-types-note">
      Other file types, such as Word and PowerPoint, need no configuration.{' '}
      <TextLink to={SUPPORTED_FORMATS_DOC_PATH} newTab>Supported file formats</TextLink>
    </p>
  )
}
