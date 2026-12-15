import type { JobResources } from '../api'
import { EmptyState } from '@/components/layout/EmptyState'
import { TextLink } from '@/components/ui/text-link'

/** What the job's project sets up, and where a manager sets it up. */
export interface ProjectSetup {
  /** Absent until the job is read: the sections then show their plain text. */
  resources?: JobResources
  /** The project's settings page; null for a user who cannot change them. */
  settingsHref: string | null
}

const MISSING: Record<keyof JobResources, string> = {
  tm: 'The project has no TM.',
  term_base: 'The project has no term base.',
  mt: 'The project has no MT engine.',
  qa_profile: 'The project has no QA profile.',
}

interface Props {
  setup?: ProjectSetup
  resource: keyof JobResources
  /** No segment is open: says so, whatever the setup. */
  idle?: boolean
  /** The resource is set up and found nothing for this segment. */
  message: string
}

/**
 * The empty line of a Resources section. It names a missing setup ("The
 * project has no TM.") so it is not mistaken for "No matches", and links a
 * manager to the project settings.
 */
export function EditorSidebarEmpty({ setup, resource, idle = false, message }: Props) {
  if (idle) return <EmptyState size="panel" message="Select a segment" />
  const missing = setup?.resources?.[resource] === false
  return (
    <EmptyState
      size="panel"
      message={missing ? MISSING[resource] : message}
      action={missing && setup?.settingsHref && (
        <TextLink to={setup.settingsHref} data-testid={`setup-${resource}`}>Set up</TextLink>
      )}
    />
  )
}
