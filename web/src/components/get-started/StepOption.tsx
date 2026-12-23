// The boxes inside a step of the Start card.
import type { ReactNode } from 'react'
import { Check } from 'lucide-react'
import { Button } from '@/components/ui/button'

/** The choices under a step's title, and the space between them. */
export const STEP_BODY = 'mt-3 space-y-3'

/** One thing inside a step, to choose or already done: an icon of the place in the app it sets up, a title, a line on it and its buttons under them. */
export function Option({ title, icon, badge, children, action, testId }: { title: string; icon?: ReactNode; badge?: ReactNode; children?: ReactNode; action?: ReactNode; testId: string }) {
  return (
    <div className="space-y-3 rounded-md border border-border p-3" data-testid={testId}>
      <div className="min-w-0">
        <p className="flex items-center gap-2 text-sm font-medium text-foreground">{icon}{title}{badge}</p>
        {children && <p className="mt-1 text-xs text-muted-foreground">{children}</p>}
      </div>
      {action && <Actions>{action}</Actions>}
    </div>
  )
}

/** A row of buttons and marks; on a narrow window it goes on to the next line. */
export function Actions({ children }: { children: ReactNode }) {
  return <div className="flex flex-wrap items-center gap-3">{children}</div>
}

export function DoneMark({ children }: { children: string }) {
  return <span className="flex items-center gap-1 text-xs text-muted-foreground"><Check className="size-3.5" />{children}</span>
}

/** The tick after the title of a finished step, or of a part of one that works. */
export function TitleTick() {
  return <><Check className="size-4 shrink-0 text-primary" aria-hidden /><span className="sr-only">Done</span></>
}

/** " · Skipped" after the title of a step, or of a part of one, that was skipped. */
export function SkippedMark() {
  return <span className="text-xs font-normal text-muted-foreground"> · Skipped</span>
}

/** "Skip for now" beside a step's button, the same in every step, while there is something to skip. */
export function SkipButton({ onClick, disabled, testId }: { onClick: () => void; disabled?: boolean; testId: string }) {
  return <Button variant="ghost" size="sm" onClick={onClick} disabled={disabled} data-testid={testId}>Skip for now</Button>
}
