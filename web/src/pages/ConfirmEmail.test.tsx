import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'

vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return { ...actual, confirmEmailChange: vi.fn(), adoptCookieSession: vi.fn() }
})

import { adoptCookieSession, confirmEmailChange, type AuthRequestError } from '../api'
import ConfirmEmail from './ConfirmEmail'

describe('ConfirmEmail', () => {
  it('changes nothing until the click, and shows why a link was refused', async () => {
    const refused: AuthRequestError = Object.assign(new Error('This link is invalid or has expired. Ask for a new one.'), { code: 'invalid_token', status: 400 })
    vi.mocked(confirmEmailChange).mockRejectedValue(refused)
    render(<MemoryRouter initialEntries={['/confirm-email/tok']}><Routes><Route path="/confirm-email/:token" element={<ConfirmEmail />} /></Routes></MemoryRouter>)

    expect(confirmEmailChange).not.toHaveBeenCalled()
    await userEvent.click(screen.getByTestId('confirm-email-submit'))
    expect(confirmEmailChange).toHaveBeenCalledWith('tok')
    expect(await screen.findByTestId('confirm-email-error')).toHaveTextContent('This link is invalid or has expired. Ask for a new one.')
    expect(adoptCookieSession).not.toHaveBeenCalled()
  })
})
