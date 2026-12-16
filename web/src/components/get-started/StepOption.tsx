// The boxes inside a step of the Start card.
import type { ReactNode } from 'react'
import { Check } from 'lucide-react'

/** One thing inside a step, to choose or already done: a title, a line on it and its button. */
export function Option({ title, badge, children, action, testId }: { title: string; badge?: ReactNode; children?: ReactNode; action?: ReactNode; testId: string }) {
  return (
    <div className="flex items-center justify-between gap-4 rounded-md border border-border p-3" data-testid={testId}>
      <div className="min-w-0">
        <p className="flex items-center gap-2 text-sm font-medium text-foreground">{title}{badge}</p>
        {children && <p className="mt-0.5 text-xs text-muted-foreground">{children}</p>}
      </div>
      {action && <div className="flex shrink-0 items-center gap-3">{action}</div>}
    </div>
  )
}

export function DoneMark({ children }: { children: string }) {
  return <span className="flex items-center gap-1 text-sm text-muted-foreground"><Check className="size-4" />{children}</span>
}
