import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

type Props = {
  /** Message shown when the list/collection is empty. */
  message: ReactNode
  /** `page`: centered and padded under a list. `panel`: one small line in a
   *  dense side panel (the editor's Resources sections). */
  size?: 'page' | 'panel'
  /** A link after the message, for an empty state the user can fix ("Set up").
   *  List pages leave it out: their "Create" button is in the PageHeader. */
  action?: ReactNode
  /** Extra classes merged with the base classes. */
  className?: string
}

const SIZE_CLASS = {
  page: 'text-gray-500 dark:text-gray-400 text-center py-8',
  panel: 'text-[10px] text-gray-400 px-1',
} as const

/** Muted empty-state message. No icon, no button. */
export function EmptyState({ message, size = 'page', action, className }: Props) {
  return (
    <p className={cn(SIZE_CLASS[size], className)}>
      {message}
      {action && <> {action}</>}
    </p>
  )
}
