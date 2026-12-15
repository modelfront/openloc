import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, cleanup, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { TooltipProvider } from '@/components/ui/tooltip'
import { SpecialCharactersMenu, specialCharactersOffReason } from './SpecialCharactersMenu'

afterEach(cleanup)

function renderMenu(offReason: string | undefined, onInsert = vi.fn()) {
  render(<TooltipProvider><SpecialCharactersMenu offReason={offReason} onInsert={onInsert} /></TooltipProvider>)
  return onInsert
}

describe('SpecialCharactersMenu', () => {
  it('inserts the picked character', async () => {
    const onInsert = renderMenu(undefined)
    await userEvent.click(screen.getByRole('button', { name: 'Insert symbol' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: /Em dash/ }))
    expect(onInsert).toHaveBeenCalledWith('\u2014')
  })

  it('names an invisible character and shows its shortcut', async () => {
    const onInsert = renderMenu(undefined)
    await userEvent.click(screen.getByRole('button', { name: 'Insert symbol' }))
    const nbsp = await screen.findByRole('menuitem', { name: /^Non-breaking space/ })
    expect(nbsp).toHaveTextContent('Ctrl+Shift+Space')
    await userEvent.click(nbsp)
    expect(onInsert).toHaveBeenCalledWith('\u00A0')
  })

  it('leaves focus where the insert put it after a pick, not on its button', async () => {
    const onInsert = vi.fn(() => document.getElementById('caret')?.focus())
    render(
      <TooltipProvider>
        <input id="caret" aria-label="segment" />
        <SpecialCharactersMenu offReason={undefined} onInsert={onInsert} />
      </TooltipProvider>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Insert symbol' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: /Ellipsis/ }))
    await waitFor(() => expect(onInsert).toHaveBeenCalledOnce())
    expect(document.activeElement).toBe(screen.getByLabelText('segment'))
  })

  it('is off, with the reason, while no segment takes edits', () => {
    renderMenu(specialCharactersOffReason(false, false))
    const button = screen.getByRole('button', { name: 'Insert symbol' })
    expect(button).toHaveAttribute('aria-disabled', 'true')
    expect(button).not.toHaveAttribute('aria-haspopup')
  })
})

describe('specialCharactersOffReason', () => {
  it('asks for an open segment, then for an editable one', () => {
    expect(specialCharactersOffReason(false, false)).toBe('Insert a symbol: open a segment first')
    expect(specialCharactersOffReason(true, true)).toBe('Insert a symbol: this segment cannot be edited')
    expect(specialCharactersOffReason(true, false)).toBeUndefined()
  })
})
