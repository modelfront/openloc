// Open a job in the CAT editor, on its current task, in a new tab. While its
// AI step runs (the AI-step editor lock), or when the page says the job does
// not open for this viewer, the button stays in place, disabled, and says why.
// A click never also selects the row it sits in.

import { Link } from 'react-router-dom'

import type { Job } from '@/api'
import { editorPath } from '@/lib/editor-link'
import { NEW_TAB_ATTRS } from '@/lib/new-tab'
import { isAIStepQueued, isAIStepRunning } from '@/lib/project-logic'
import { Button } from '@/components/ui/button'

/** Why a job does not open in the editor for this viewer; null when it does. */
export type OpenBlocked = (job: Job) => string | null

/** Why the job does not open now: its AI step runs, or the page's own rule. */
export function openBlockedReason(job: Job, openBlocked?: OpenBlocked): string | null {
  if (isAIStepQueued(job)) return 'The AI step is queued. The job opens when it finishes.'
  if (isAIStepRunning(job)) return 'The AI step is running. The job opens when it finishes.'
  return openBlocked?.(job) ?? null
}

interface Props {
  projectId: number
  job: Job
  /** Runs on open: the editor's tab changes what this page shows. */
  onOpen: () => void
  openBlocked?: OpenBlocked
  className?: string
}

export function OpenJobButton({ projectId, job, onOpen, openBlocked, className }: Props) {
  const blocked = openBlockedReason(job, openBlocked)
  const openProps = {
    variant: 'outline',
    size: 'xs',
    className,
    'aria-label': `Open ${job.file_name} (${job.target_language}) in the CAT editor`,
    'data-testid': `task-row-open-${job.id}`,
  } as const
  return blocked ? (
    // Capture: a disabled button runs no onClick, and the click must not
    // select the row it sits in either.
    <Button
      {...openProps}
      disabled
      disabledReason={blocked}
      onClickCapture={e => e.stopPropagation()}
    >
      Open
    </Button>
  ) : (
    <Button
      {...openProps}
      nativeButton={false}
      render={<Link to={editorPath(projectId, job.id)} {...NEW_TAB_ATTRS} />}
      onClick={e => { e.stopPropagation(); onOpen() }}
      aria-label={`${openProps['aria-label']} (new tab)`}
    >
      Open
    </Button>
  )
}
