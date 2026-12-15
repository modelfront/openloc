// A pass-through stand-in for the tooltip: the trigger and the content both
// render in place, so a test reads tooltip text without hovering. A Hint
// renders its element alone.
// vi.mock factories are hoisted, so import this dynamically inside the factory:
//
//   vi.mock('@/components/ui/tooltip', async () => (await import('@/test/tooltip-mock')).tooltipPassthroughMock)
import { cloneElement, type ReactElement, type ReactNode } from 'react'

export const tooltipPassthroughMock = {
  Tooltip: ({ children }: { children?: ReactNode }) => children,
  TooltipTrigger: ({ children, render }: { children?: ReactNode; render?: ReactElement }) => (render ? cloneElement(render, {}, children) : children),
  TooltipContent: ({ children }: { children?: ReactNode }) => children,
  TooltipProvider: ({ children }: { children?: ReactNode }) => children,
  Hint: ({ children }: { children?: ReactNode }) => children,
}
