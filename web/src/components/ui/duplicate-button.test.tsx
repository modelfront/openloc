import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { DuplicateButton } from './duplicate-button'

describe('DuplicateButton', () => {
  it('is an icon-only button named Duplicate', async () => {
    const onClick = vi.fn()
    render(<DuplicateButton onClick={onClick} />)
    const button = screen.getByRole('button', { name: 'Duplicate' })
    expect(button).not.toHaveTextContent('Duplicate')
    await userEvent.setup().click(button)
    expect(onClick).toHaveBeenCalledOnce()
  })

  it('shows the word Duplicate with withText', () => {
    render(<DuplicateButton withText onClick={() => {}} />)
    expect(screen.getByRole('button', { name: 'Duplicate' })).toHaveTextContent('Duplicate')
  })

  it('takes a more specific accessible name', () => {
    render(<DuplicateButton aria-label="Duplicate Dim" onClick={() => {}} />)
    expect(screen.getByRole('button', { name: 'Duplicate Dim' })).toBeInTheDocument()
  })
})
