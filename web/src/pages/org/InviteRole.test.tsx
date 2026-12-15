import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import type { Invite } from '../../api'
import { InviteRole } from './InviteRole'

const base = { id: 9, email: 'boss@acme.test', role: 'admin', expires_at: '2026-12-01T00:00:00Z', created_at: '2026-11-24T00:00:00Z' }

describe('InviteRole', () => {
  it('marks a pending vendor invite as Invited, beside the vendor it names', () => {
    render(<InviteRole invite={{ ...base, kind: 'vendor_org', vendor_org_name: 'Acme Vendors' } as Invite} />)
    expect(screen.getByTestId('invite-vendor-name-9')).toHaveTextContent('Acme Vendors')
    expect(screen.getByTestId('invite-vendor-status-9')).toHaveTextContent('Invited')
  })

  it('drops Invited from a vendor invite once it is accepted', () => {
    render(<InviteRole invite={{ ...base, kind: 'vendor_org', vendor_org_name: 'Acme Vendors', accepted_at: '2026-11-25T00:00:00Z' } as Invite} />)
    expect(screen.getByTestId('invite-vendor-name-9')).toHaveTextContent('Acme Vendors')
    expect(screen.queryByTestId('invite-vendor-status-9')).toBeNull()
  })

  it('gives a member invite its role and no status', () => {
    render(<InviteRole invite={{ ...base, kind: 'member', role: 'linguist' } as Invite} />)
    expect(screen.getByText('Linguist')).toBeInTheDocument()
    expect(screen.queryByText('Invited')).toBeNull()
  })
})
