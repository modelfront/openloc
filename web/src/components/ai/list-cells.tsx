import { formatDate } from '@/lib/datetime-format'
import { Chip } from '@/components/ui/chip'

/** What an access key or a connected AI tool may do, in the same words on both lists. */
export function AccessChip({ write }: { write: boolean }) {
  return (
    <Chip color={write ? 'yellow' : 'blue'} size="small">
      {write ? 'Read and write' : 'Read only'}
    </Chip>
  )
}

/** A list's date cell: muted, and "Never" when there is no date. */
export function ListDate({ value, never = 'Never' }: { value: string | null | undefined; never?: string }) {
  return <span className="text-muted-foreground">{value ? formatDate(value) : never}</span>
}
