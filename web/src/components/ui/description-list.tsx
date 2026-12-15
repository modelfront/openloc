import { createContext, useContext, type ReactNode } from 'react'
import { cn } from '@/lib/utils'

// A read-only list of labelled values: the label in grey on the left, the
// value beside it, labels sized to the longest one. Items may be wrapped in
// fragments or conditions; each is one row of the grid. `align="center"`
// centers the whole list in its box and right-aligns the labels, for a
// summary card such as the About page.

type Align = 'start' | 'center'

const AlignContext = createContext<Align>('start')

export function DescriptionList({ children, align = 'start', 'data-testid': testId }: {
  children: ReactNode
  align?: Align
  'data-testid'?: string
}) {
  return (
    <AlignContext.Provider value={align}>
      <dl
        data-testid={testId}
        className={cn(
          'grid grid-cols-[max-content_1fr] gap-x-6 text-sm',
          align === 'center' ? 'mx-auto w-fit gap-y-4' : 'gap-y-2',
        )}
      >
        {children}
      </dl>
    </AlignContext.Provider>
  )
}

export function DescriptionItem({ label, children }: { label: string; children: ReactNode }) {
  const align = useContext(AlignContext)
  return (
    <>
      <dt className={cn('text-muted-foreground', align === 'center' && 'text-right')}>{label}</dt>
      <dd className="min-w-0">{children}</dd>
    </>
  )
}
