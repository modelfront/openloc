// A task state with its count — "In progress 3" — in that state's colour, for
// the matrix legend. A toggle: on, the matrix shows only that state.

import type { TaskState } from '@/lib/task-matrix'
import { useTaskStateDisplay } from './task-state-display'
import { ChipButton } from '@/components/ui/chip'

interface Props {
  state: TaskState
  count: number
  /** The Status filter is set to this state. */
  pressed: boolean
  onClick: () => void
  'data-testid'?: string
}

export function TaskStateChip({ state, count, pressed, onClick, 'data-testid': testId }: Props) {
  const { label, color } = useTaskStateDisplay()[state]
  return (
    <ChipButton
      color={color}
      pressed={pressed}
      onClick={onClick}
      tooltip={pressed ? 'Show every state' : `Show only ${label.toLowerCase()} tasks`}
      data-testid={testId}
    >
      {label} {count.toLocaleString()}
    </ChipButton>
  )
}
