// A vendor organization answers each task its client sends it: it accepts
// it, declines it with a reason (the task goes back to the client), or
// proposes another deadline, which the client approves or rejects. Until it
// accepts, nobody at the vendor works the task. An accepted task shows
// nothing extra; the other answers show a chip.

import type { ProjectTask, VendorAnswer, VendorAnswerFields } from '@/api'
import type { ChipColor } from '@/components/ui/chip'
import { formatDateTime, formatDayMonth } from './datetime-format'

/** An answer that shows a chip: everything but accepted. */
export type OpenVendorAnswer = Exclude<VendorAnswer, 'accepted'>

/** Who looks: the client that sent the task, or the vendor that answers it. */
export type AnswerViewer = 'client' | 'vendor'

const COLORS: Record<OpenVendorAnswer, ChipColor> = { waiting: 'yellow', proposed: 'blue', declined: 'red' }

/** The chip's label and colour for one answer; vendor names the vendor org
 *  on the client's side, proposed is the deadline the vendor asks for. */
export function vendorAnswerChip(answer: OpenVendorAnswer, viewer: AnswerViewer, vendor?: string | null, proposed?: string | null) {
  const who = vendor || 'the vendor'
  const asked = proposed ? `Proposed due: ${formatDayMonth(proposed)}` : 'Proposed due'
  const label: Record<OpenVendorAnswer, string> = viewer === 'client'
    ? { waiting: `Waiting for ${who}`, proposed: asked, declined: `Declined by ${who}` }
    : { waiting: 'Waiting for your answer', proposed: asked, declined: 'Declined' }
  return { label: label[answer], color: COLORS[answer] }
}

/** The answer a task shows a chip for, or null for none (accepted, or never
 *  sent to a vendor). */
export function openVendorAnswer(t: VendorAnswerFields): OpenVendorAnswer | null {
  const a = t.vendor_answer
  return a === 'waiting' || a === 'proposed' || a === 'declined' ? a : null
}

/** The answer a group of tasks shows, the most pressing first: a decline,
 *  then a proposal, then a wait. Returns the task it comes from. */
export function leadingVendorAnswer<T extends VendorAnswerFields>(tasks: T[]): { answer: OpenVendorAnswer; task: T } | null {
  for (const answer of ['declined', 'proposed', 'waiting'] as const) {
    const task = tasks.find(t => openVendorAnswer(t) === answer)
    if (task) return { answer, task }
  }
  return null
}

/** The chip a group of tasks shows for its vendor's answer: the leading
 *  answer, its task, and the label and colour, naming the vendor that
 *  declined or the one that holds the task. Null for none. */
export function leadingAnswerChip<T extends VendorAnswerFields & Pick<ProjectTask, 'declined_by_vendor_name' | 'vendor_org_name'>>(tasks: T[], viewer: AnswerViewer) {
  const lead = leadingVendorAnswer(tasks)
  if (!lead) return null
  const vendor = lead.answer === 'declined' ? lead.task.declined_by_vendor_name : lead.task.vendor_org_name
  return { ...lead, chip: vendorAnswerChip(lead.answer, viewer, vendor, lead.task.vendor_proposed_deadline) }
}

/** One line on what the answer means, for the chip's tooltip. */
export function vendorAnswerDetail(t: VendorAnswerFields, viewer: AnswerViewer): string {
  switch (openVendorAnswer(t)) {
    case 'waiting':
      return viewer === 'client'
        ? `${t.vendor_sent_at ? `Sent ${formatDateTime(t.vendor_sent_at)}. ` : ''}The vendor has not accepted it yet.`
        : 'Accept it, decline it or propose another deadline. Nobody can work on it until you accept it.'
    case 'proposed': {
      const at = t.vendor_proposed_deadline ? formatDateTime(t.vendor_proposed_deadline) : ''
      return viewer === 'client'
        ? `The vendor asks for ${at}. Approve or reject it on the project's Tasks tab.`
        : `You proposed ${at}. The client approves or rejects it.`
    }
    case 'declined':
      return `Reason: ${t.vendor_decline_reason ?? ''}`
    default:
      return ''
  }
}

/** The tasks of a selection that wait for the client's verdict on a deadline. */
export const proposedTasks = (tasks: ProjectTask[]) => tasks.filter(t => t.vendor_answer === 'proposed')

/** The tasks of a selection that wait for the vendor's answer (or its own proposal). */
export const unansweredTasks = <T extends VendorAnswerFields>(tasks: T[]) =>
  tasks.filter(t => t.vendor_answer === 'waiting' || t.vendor_answer === 'proposed')
