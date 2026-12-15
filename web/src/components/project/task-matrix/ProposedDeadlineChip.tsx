// A task's "Proposed due: <date>" chip for the client's managers: a click opens a
// menu that names the vendor's date in full and answers it, for every task
// of the cell or row that carries a proposal.

import { ChevronDown } from 'lucide-react'

import type { ProjectTask } from '@/api'
import { formatDateTime } from '@/lib/datetime-format'
import { proposedTasks } from '@/lib/vendor-answer'
import { ChipButton, type ChipProps } from '@/components/ui/chip'
import { DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuLabel, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { useDeadlineVerdict } from './VendorDeadlineVerdict'

interface Props {
  projectId: number
  /** The task whose proposal the chip names. */
  lead: ProjectTask
  /** Every task of the cell or row; those with a proposal are answered. */
  tasks: ProjectTask[]
  label: string
  size?: ChipProps['size']
}

export function ProposedDeadlineChip({ projectId, lead, tasks, label, size }: Props) {
  const verdict = useDeadlineVerdict(projectId)
  const proposed = proposedTasks(tasks)
  const answer = (approve: boolean) => verdict.mutate({ tasks: proposed, approve })
  return (
    // The cell or row under the chip selects itself on a click or on Enter;
    // a press on the chip or in its menu (a portal, but still a React child)
    // stays here.
    <span
      className="inline-flex min-w-0 max-w-full"
      onClick={e => e.stopPropagation()}
      onKeyDown={e => { if (e.key === 'Enter' || e.key === ' ') e.stopPropagation() }}
    >
      <DropdownMenu>
        <DropdownMenuTrigger
          render={<ChipButton size={size} color="blue" className="min-w-0 max-w-full" data-testid="task-vendor-answer-chip" data-answer="proposed" />}
        >
          <span className="truncate">{label}</span>
          {/* A matrix cell's small chip shares its line with the word count:
              the date keeps the room the arrow would take. */}
          {size !== 'small' && <ChevronDown aria-hidden="true" />}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" data-testid="proposed-deadline-menu">
          <DropdownMenuGroup>
            <DropdownMenuLabel>The vendor asks for {formatDateTime(lead.vendor_proposed_deadline)}</DropdownMenuLabel>
            <DropdownMenuItem disabled={verdict.isPending} onClick={() => answer(true)} data-testid="chip-approve-deadline">
              Approve deadline
            </DropdownMenuItem>
            <DropdownMenuItem disabled={verdict.isPending} onClick={() => answer(false)} data-testid="chip-reject-deadline">
              Reject deadline
            </DropdownMenuItem>
          </DropdownMenuGroup>
        </DropdownMenuContent>
      </DropdownMenu>
    </span>
  )
}
