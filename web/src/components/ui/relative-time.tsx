import { timeAgo } from '@/lib/time-ago'
import { formatDateTime } from '@/lib/datetime-format'
import { Hint } from '@/components/ui/tooltip'

/** A relative time, with the exact one on hover. */
export function RelativeTime({ at }: { at: string }) {
  return <Hint label={formatDateTime(at)}><time dateTime={at}>{timeAgo(at)}</time></Hint>
}
