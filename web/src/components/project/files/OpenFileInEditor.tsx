// Open a file's language in the CAT editor, from its Files row: the button
// itself for a file in one language, a menu of its languages otherwise. For
// viewers whose project page has no Tasks tab (customers). A language opens
// once its machine translation is done or an edit reopened it, as on the
// portal: never while it runs, after it failed, or when no engine translated it.

import { Link } from 'react-router-dom'
import { ChevronDown } from 'lucide-react'

import type { Job } from '@/api'
import { editorPath } from '@/lib/editor-link'
import { portalJobOpens } from '@/lib/portal'
import { NEW_TAB_ATTRS } from '@/lib/new-tab'
import { OpenJobButton, openBlockedReason, type OpenBlocked } from '@/components/project/task-matrix/OpenJobButton'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { LanguageCode } from '@/components/ui/language-code'
import { Hint } from '@/components/ui/tooltip'

/** Why a language does not open yet: its machine translation is not done. */
const notTranslated: OpenBlocked = job =>
  portalJobOpens(job) ? null : 'It opens once its machine translation is done.'

export function OpenFileInEditor({ projectId, fileId, jobs }: { projectId: number; fileId: number; jobs: Job[] }) {
  if (jobs.length === 0) return null
  if (jobs.length === 1) return <OpenJobButton projectId={projectId} job={jobs[0]} onOpen={() => {}} openBlocked={notTranslated} />
  const sorted = [...jobs].sort((a, b) => a.target_language.localeCompare(b.target_language))
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button variant="outline" size="xs" endIcon={<ChevronDown />} data-testid={`file-open-${fileId}`}>
            Open
          </Button>
        }
      />
      <DropdownMenuContent>
        {sorted.map(job => {
          const blocked = openBlockedReason(job, notTranslated)
          return (
            <Hint key={job.id} label={blocked ?? undefined}>
              <DropdownMenuItem
                disabled={blocked !== null}
                render={<Link to={editorPath(projectId, job.id)} {...NEW_TAB_ATTRS} />}
                data-testid={`file-open-${fileId}-${job.target_language}`}
              >
                <LanguageCode code={job.target_language} />
              </DropdownMenuItem>
            </Hint>
          )
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
