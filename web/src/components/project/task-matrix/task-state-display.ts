import { createContext, useContext } from 'react'
import { TASK_STATE_DISPLAY, TASK_STATES, type TaskState } from '@/lib/task-matrix'
import type { ChipColor } from '@/components/ui/chip'
import type { AnswerViewer } from '@/lib/vendor-answer'

export type TaskStateDisplay = Record<TaskState, { label: string; color: ChipColor }>

/** How a task matrix names and colours its task states. */
export interface TaskStateView {
  display: TaskStateDisplay
  /** The states the legend and the Status filter offer, in order. */
  states: readonly TaskState[]
  /** The word on a finished task's chip, before its date: "Done 12 Nov". */
  doneLabel: string
  /** Whose words a vendor's answer is shown in. */
  answerViewer: AnswerViewer
}

/** The client's view: a hand-in is the vendor's own, so it is never offered. */
export const CLIENT_TASK_STATE_VIEW: TaskStateView = {
  display: TASK_STATE_DISPLAY,
  states: TASK_STATES.filter(s => s !== 'handed_in'),
  doneLabel: 'Done',
  answerViewer: 'client',
}

/** A vendor's own view of its tasks: a task its linguist completed is green
 *  Completed until the vendor delivers it; a delivered task is blue. */
export const VENDOR_TASK_STATE_VIEW: TaskStateView = {
  display: {
    ...TASK_STATE_DISPLAY,
    handed_in: { label: 'Completed', color: 'green' },
    completed: { label: 'Delivered', color: 'blue' },
  },
  states: TASK_STATES,
  doneLabel: 'Delivered',
  answerViewer: 'vendor',
}

/** The task states' labels and colours in a task matrix; a vendor's project
 *  page provides its own. */
export const TaskStateDisplayContext = createContext<TaskStateView>(CLIENT_TASK_STATE_VIEW)

export const useTaskStateView = () => useContext(TaskStateDisplayContext)
export const useTaskStateDisplay = () => useContext(TaskStateDisplayContext).display
