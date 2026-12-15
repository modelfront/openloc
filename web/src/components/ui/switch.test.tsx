// Pins how a disabled switch is dimmed. Base UI renders the root as a <span>
// with data-disabled, so the CSS `:disabled` state (Tailwind `disabled:`)
// never matches it; the dimming has to key on data-disabled.
import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import { Switch } from './switch'

describe('Switch', () => {
  it('dims a disabled switch through data-disabled, the attribute Base UI sets', () => {
    render(<Switch checked={false} onCheckedChange={() => {}} disabled aria-label="Edits" data-testid="s" />)
    const el = screen.getByTestId('s')
    expect(el.tagName).toBe('SPAN')
    expect(el).toHaveAttribute('data-disabled')
    expect(el.matches(':disabled')).toBe(false)
    const classes = el.className.split(/\s+/)
    expect(classes).toContain('data-[disabled]:opacity-50')
    expect(classes.some(c => c.startsWith('disabled:'))).toBe(false)
  })
})
