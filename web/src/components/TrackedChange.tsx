import { renderRanges } from '@/lib/segment-decorations'
import { MAX_DIFF_LENGTH } from '@/lib/text-diff'
import { TRACK_DELETE_CLASS, TRACK_INSERT_CLASS, trackChangeRanges } from '@/lib/track-changes'
import { cn } from '@/lib/utils'
import { Hint } from '@/components/ui/tooltip'

const plain = (s: string) => s

/**
 * One change: the removed words struck through and the added ones marked,
 * word by word, as the editor's track changes and the segment history show
 * them. A side too long for the word diff, or a change that only adds or only
 * removes, shows whole.
 */
export function TrackedChange({ removed, added }: { removed: string; added: string }) {
  if (removed && added && removed.length <= MAX_DIFF_LENGTH && added.length <= MAX_DIFF_LENGTH) {
    return <>{renderRanges(added, trackChangeRanges(added, removed), 0, 'c', plain)}</>
  }
  return (
    <>
      {removed && <Hint label="Removed"><del className={cn('block w-fit', TRACK_DELETE_CLASS)}>{removed}</del></Hint>}
      {added && <Hint label="Added"><ins className={cn('block w-fit no-underline', TRACK_INSERT_CLASS)}>{added}</ins></Hint>}
    </>
  )
}
