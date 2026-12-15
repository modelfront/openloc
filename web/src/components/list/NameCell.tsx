import type { ReactNode } from 'react'

/**
 * A table's first cell in two lines: the name, with an optional chip after
 * it, over a quiet second line (an email, a count). Both lines truncate.
 * Built from spans, so it may sit inside a button that opens the row.
 */
export function NameCell({ name, sub, chip }: {
  /** The name: plain text, or a Link that opens the row. */
  name: ReactNode
  sub: ReactNode
  chip?: ReactNode
}) {
  return (
    <span className="block min-w-0">
      <span className="flex min-w-0 items-center gap-1.5">
        <span className="truncate text-sm font-medium text-gray-900 dark:text-gray-100">{name}</span>
        {chip}
      </span>
      <span className="block truncate text-xs text-gray-500 dark:text-gray-400">{sub}</span>
    </span>
  )
}
