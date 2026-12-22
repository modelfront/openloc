import { describe, it, expect, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'

const resetPassword = vi.fn()
vi.mock('../api', () => ({
  resetPassword: (...args: unknown[]) => resetPassword(...args),
  needsTwoStep: () => false,
  saveLoginResult: vi.fn(),
}))

import ResetPassword from './ResetPassword'

describe('ResetPassword', () => {
  it('a new password needs an uppercase and a lowercase letter, a number and a special character', async () => {
    resetPassword.mockResolvedValue({ token: 't', needs_org_selection: true, orgs: [] })
    render(
      <MemoryRouter initialEntries={['/reset-password/tok']}>
        <Routes><Route path="/reset-password/:token" element={<ResetPassword />} /></Routes>
      </MemoryRouter>,
    )
    expect(screen.getByText('At least 8 characters, with an uppercase letter, a lowercase letter, a number and a special character.')).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('New password'), 'long-enough-password')
    await userEvent.type(screen.getByLabelText('Confirm new password'), 'long-enough-password')
    await userEvent.click(screen.getByRole('button', { name: 'Set password & sign in' }))
    expect(await screen.findByText('Use an uppercase letter, a lowercase letter, a number and a special character.')).toBeInTheDocument()
    expect(resetPassword).not.toHaveBeenCalled()

    await userEvent.clear(screen.getByLabelText('New password'))
    await userEvent.clear(screen.getByLabelText('Confirm new password'))
    await userEvent.type(screen.getByLabelText('New password'), 'A-long-passw0rd')
    await userEvent.type(screen.getByLabelText('Confirm new password'), 'A-long-passw0rd')
    await userEvent.click(screen.getByRole('button', { name: 'Set password & sign in' }))
    await waitFor(() => expect(resetPassword).toHaveBeenCalledWith('tok', 'A-long-passw0rd'))
  })
})
