// The chip a task sent to a vendor organization shows while the vendor has
// not taken it on: waiting for its answer, a deadline it proposed, or a
// decline, with what that means on hover. The client's Tasks page shows it
// with viewer 'client' (the vendor named), the vendor's Tasks page with
// viewer 'vendor'. An accepted task shows nothing. The project's task matrix
// draws its own, sized for a cell (task-cell-parts).

import type { VendorAnswerFields } from '@/api'
import { Chip } from '@/components/ui/chip'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import { openVendorAnswer, vendorAnswerChip, vendorAnswerDetail, type AnswerViewer } from '@/lib/vendor-answer'

interface Props {
  task: VendorAnswerFields
  viewer: AnswerViewer
  /** The vendor organization, named on the client's chip. */
  vendorName?: string | null
  testId: string
}

export function TaskVendorAnswer({ task, viewer, vendorName, testId }: Props) {
  const answer = openVendorAnswer(task)
  if (!answer) return null
  const chip = vendorAnswerChip(answer, viewer, vendorName, task.vendor_proposed_deadline)
  return (
    <TooltipProvider delay={200}>
      <Tooltip>
        <TooltipTrigger render={<span tabIndex={0} className="inline-flex shrink-0" />}>
          <Chip color={chip.color} data-testid={testId}>{chip.label}</Chip>
        </TooltipTrigger>
        <TooltipContent className="max-w-xs">{vendorAnswerDetail(task, viewer)}</TooltipContent>
      </Tooltip>
    </TooltipProvider>
  )
}
