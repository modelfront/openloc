import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { ThemeToggle } from './ThemeToggle'
import { eventPalette, type Palette } from '@/lib/palettes'

const setTheme = vi.fn()
vi.mock('@/hooks/useThemeSwitch', () => ({ useThemeSwitch: () => ({ theme: 'light', setTheme }) }))

const leaveEventTheme = vi.fn()
let event: Palette | null = null
vi.mock('@/hooks/useAppearance', () => ({
  useEventTheme: () => event,
  useAppearance: () => ({ leaveEventTheme }),
}))

beforeEach(() => {
  setTheme.mockClear()
  leaveEventTheme.mockClear()
  event = null
})

describe('ThemeToggle', () => {
  it('cycles the mode when no event theme is on', async () => {
    render(<ThemeToggle />)
    await userEvent.click(screen.getByRole('button'))
    expect(setTheme).toHaveBeenCalledWith('dark')
    expect(leaveEventTheme).not.toHaveBeenCalled()
  })

  it('turns the event theme off instead of cycling while one is on', async () => {
    event = eventPalette('halloween')
    render(<ThemeToggle />)
    const button = screen.getByRole('button', { name: 'Turn off the Halloween theme' })
    await userEvent.click(button)
    expect(leaveEventTheme).toHaveBeenCalledOnce()
    expect(setTheme).not.toHaveBeenCalled()
  })
})
