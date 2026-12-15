import { waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect } from 'vitest'

/** The open app tooltip (`components/ui/tooltip.tsx`), or null. */
export function openTooltip(): HTMLElement | null {
  return document.querySelector<HTMLElement>('[data-slot="tooltip-content"]')
}

/**
 * Hovers `el` and waits for the app's tooltip to show `text` (a string is a
 * substring match). Moves the pointer away afterwards, so the next hover
 * starts from a closed tooltip.
 */
export async function expectTooltip(el: Element, text: string | RegExp): Promise<void> {
  const user = userEvent.setup()
  await user.hover(el)
  await waitFor(() => expect(openTooltip()).toHaveTextContent(text))
  await user.unhover(el)
}

/** Hovers `el` and checks that no tooltip opens within the open delay. */
export async function expectNoTooltip(el: Element): Promise<void> {
  const user = userEvent.setup()
  await user.hover(el)
  await new Promise(r => setTimeout(r, 300))
  expect(openTooltip()).toBeNull()
  await user.unhover(el)
}
