import { useNavigate } from 'react-router-dom'
import { DuplicateButton } from '@/components/ui/duplicate-button'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'

/**
 * Opens New project prefilled from this project (`?fromProject=`). The same
 * action on the project list row (icon only) and the project page (withText).
 * Project creation is manager-level, so callers render it for managers only.
 */
export function DuplicateProjectButton({ projectId, withText, className, 'data-testid': testId }: {
  projectId: number
  withText?: boolean
  className?: string
  'data-testid'?: string
}) {
  const navigate = useNavigate()
  return (
    <Tooltip>
      <TooltipTrigger render={
        <DuplicateButton
          withText={withText}
          size={withText ? 'sm' : undefined}
          className={className}
          data-testid={testId}
          onClick={e => {
            // A list row is a link: the click must not open the project.
            e.preventDefault()
            e.stopPropagation()
            navigate(`/projects/new?fromProject=${projectId}`)
          }}
        />
      } />
      <TooltipContent>New project with the same details and settings (no files)</TooltipContent>
    </Tooltip>
  )
}
