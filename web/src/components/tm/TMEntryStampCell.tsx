import { Hint } from '@/components/ui/tooltip'
import { formatDate } from '@/lib/datetime-format'
import { tmStampText, tmUserName } from '@/lib/tm-entry-stamps'

/**
 * A TM browser cell for who created or last changed an entry, and when: the
 * person's name over the date, stacked so the column stays narrow, with the
 * full label and time in a hint. An entry with no person recorded shows the
 * date alone.
 */
export function TMEntryStampCell({ at, by, testId }: { at?: string; by?: string; testId?: string }) {
  if (!at) return <span className="text-xs text-gray-500">—</span>
  return (
    <Hint label={tmStampText(at, by ?? '')}>
      <span className="flex min-w-0 flex-col items-start text-xs" data-testid={testId}>
        {by && <span className="text-gray-700 dark:text-gray-300 break-words">{tmUserName(by)}</span>}
        <span className="text-gray-400">{formatDate(at)}</span>
      </span>
    </Hint>
  )
}
