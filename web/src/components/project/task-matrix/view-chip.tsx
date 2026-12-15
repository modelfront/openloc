// A view's name, "View 1", as a chip: the group row of its files on Tasks,
// the head of its tasks on the step's Views list, and a joined file's cell in
// the Expand view, which adds how far the view is ("View 1 · 0/2 tasks
// done") and opens its menu. The number is the view's place on its step in
// the order views were made (viewNumbers).
import type { ReactNode } from 'react'
import { Group } from 'lucide-react'
import { Chip, ChipButton, type ChipButtonProps } from '@/components/ui/chip'

interface ViewName {
  number: number
  /** Shown after the name: "0/2 tasks done". */
  detail?: string
  /** Shown last, inside the chip: a menu's chevron. */
  children?: ReactNode
}

const name = ({ number, detail }: ViewName) => `View ${number}${detail ? ` · ${detail}` : ''}`

export function ViewChip(props: ViewName) {
  return (
    <Chip color="blue" icon={<Group />} data-testid="view-chip">
      {name(props)}
      {props.children}
    </Chip>
  )
}

/** The chip as a button: the trigger of the joined file's menu. */
export function ViewChipButton({ number, detail, children, ...props }: ViewName & Omit<ChipButtonProps, 'color' | 'icon'>) {
  return (
    <ChipButton color="blue" icon={<Group />} {...props}>
      {name({ number, detail })}
      {children}
    </ChipButton>
  )
}
