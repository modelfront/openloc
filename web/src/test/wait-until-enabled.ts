import { expect } from 'vitest'
import { waitFor } from '@testing-library/react'

/**
 * Waits until a click on the button works, and returns the button. Use it, not
 * `toBeEnabled()` or `not.toBeDisabled()`, for a `Button` with a
 * `disabledReason` or a `tooltip`: while blocked it is `aria-disabled`, not
 * `disabled`, and those two matchers read only `disabled`.
 */
export async function waitUntilEnabled(button: () => HTMLElement): Promise<HTMLElement> {
  await waitFor(() => {
    expect(button()).toBeEnabled()
    expect(button()).not.toHaveAttribute('aria-disabled', 'true')
  })
  return button()
}
