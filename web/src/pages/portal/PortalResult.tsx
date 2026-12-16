import { useEffect, useRef, useState, type ReactNode } from 'react'
import { usePortalRequest } from '@/hooks/usePortal'
import { useNeverBack } from '@/hooks/useNeverBack'
import { drawAttention } from '@/lib/attention'
import { cn } from '@/lib/utils'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { Progress } from '@/components/ui/progress'
import { ProjectLine } from './ProjectLine'

/**
 * One request in a card of its own: the same line as in Recent projects,
 * open from the start, with its progress while it runs (asked again every 2
 * seconds).
 */
export function PortalResult({ requestId, onDeleted, justSent }: {
  requestId: number
  onDeleted: () => void
  /** When something was last sent to it on this page: it is pointed at. */
  justSent?: number
}) {
  const query = usePortalRequest(requestId)
  const req = query.data
  const [open, setOpen] = useState(true)
  const progress = useNeverBack(req?.progress ?? 0, req?.status === 'running')
  if (query.isError && !req) return <LoadFailed what="the project" error={query.error} onRetry={() => query.refetch()} />
  if (!req) return <LoadingPlaceholder />

  return (
    <JustSentFrame justSent={justSent} running={req.status === 'running'} shown testId="portal-result-frame">
      {/* The open project's shaded body runs to the card's bottom edge: the
          card clips it to its round corners. */}
      <SettingsCard title={req.name} hideHeader flush className="overflow-hidden" data-testid="portal-result">
        <ProjectLine req={req} place="current" open={open} onToggle={() => setOpen(o => !o)} onDeleted={onDeleted} />
        {req.status === 'running' && (
          <Progress value={progress} aria-label="Translation progress" className="mx-3 mb-3 w-auto" data-testid="portal-result-progress" />
        )}
      </SettingsCard>
    </JustSentFrame>
  )
}

/**
 * The frame of what was just sent: the page points at it (scrolls it to the
 * middle and rings it) each time something is sent, and a dark outline
 * stays while it is the newest, pulsing gently while it runs.
 */
export function JustSentFrame({ justSent, running, shown, testId, children }: {
  justSent?: number
  running: boolean
  /** Its content is there (not still loading). */
  shown: boolean
  testId?: string
  children: ReactNode
}) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (justSent != null && shown && ref.current) drawAttention({ target: ref.current })
  }, [justSent, shown])
  const newest = justSent != null
  return (
    <div
      ref={ref}
      className={cn('relative rounded-lg', newest && 'ring-2 ring-foreground/70')}
      data-newest={newest || undefined}
      data-testid={testId}
    >
      {newest && running && (
        <div aria-hidden className="pointer-events-none absolute inset-0 animate-pulse rounded-lg ring-2 ring-foreground/40" />
      )}
      {children}
    </div>
  )
}
