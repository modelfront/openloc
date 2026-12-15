import { describe, it, expect } from 'vitest'
import { isAdminOnly, assistantAllowed, commentsReachClient, downloadsAllowed, editorRole, isAdminRole, isManagerRole, isLinguistRole, isCustomerRole, roleLabel, memberRoles, inviteRoles, mayChangeAccess, mayEnable } from './roles'

describe('roles', () => {
  it('isAdminRole is true only for owner/admin', () => {
    expect(isAdminRole('owner')).toBe(true)
    expect(isAdminRole('admin')).toBe(true)
    for (const r of ['project_manager', 'linguist', '', null, undefined]) {
      expect(isAdminRole(r)).toBe(false)
    }
  })

  it('isManagerRole is true for owner/admin/project_manager', () => {
    for (const r of ['owner', 'admin', 'project_manager']) {
      expect(isManagerRole(r)).toBe(true)
    }
    for (const r of ['linguist', '', null, undefined]) {
      expect(isManagerRole(r)).toBe(false)
    }
  })

  it('isLinguistRole is true only for linguist', () => {
    expect(isLinguistRole('linguist')).toBe(true)
    for (const r of ['owner', 'admin', 'project_manager', '', null, undefined]) {
      expect(isLinguistRole(r)).toBe(false)
    }
  })

  it('roleLabel maps each role to its sentence-case label', () => {
    expect(roleLabel('owner')).toBe('Owner')
    expect(roleLabel('admin')).toBe('Admin')
    expect(roleLabel('project_manager')).toBe('Project manager')
    expect(roleLabel('linguist')).toBe('Linguist')
    expect(roleLabel('customer')).toBe('Customer')
    expect(roleLabel('requester')).toBe('Customer')
  })

  it('isCustomerRole is true only for customer, which is neither manager nor linguist', () => {
    expect(isCustomerRole('customer')).toBe(true)
    expect(isCustomerRole('requester')).toBe(true)
    expect(isManagerRole('customer')).toBe(false)
    expect(isLinguistRole('customer')).toBe(false)
    for (const r of ['owner', 'admin', 'project_manager', 'linguist', '', null, undefined]) {
      expect(isCustomerRole(r)).toBe(false)
    }
  })

  it('roleLabel falls back to the raw value for unknown/empty roles', () => {
    expect(roleLabel('reviewer')).toBe('reviewer')
    expect(roleLabel('')).toBe('')
    expect(roleLabel(null)).toBe('')
    expect(roleLabel(undefined)).toBe('')
  })
})

describe('memberRoles', () => {
  it('lists the roles most powerful first, without owner or customer in a vendor org', () => {
    expect(memberRoles(false)).toEqual(['owner', 'admin', 'project_manager', 'linguist', 'customer'])
    expect(memberRoles(true)).toEqual(['admin', 'project_manager', 'linguist'])
  })
})

describe('inviteRoles', () => {
  it('offers customer in a customer org only; a vendor org has no portal', () => {
    expect(inviteRoles(false)).toEqual(['admin', 'project_manager', 'linguist', 'customer'])
    expect(inviteRoles(true)).toEqual(['project_manager', 'linguist'])
  })
})

describe('editorRole', () => {
  it("works a vendor org's member as a linguist of the client, whatever their vendor role", () => {
    expect(editorRole({ role: 'admin', tenant_kind: 'vendor' })).toBe('linguist')
    expect(editorRole({ role: 'project_manager', tenant_kind: 'vendor' })).toBe('linguist')
    expect(editorRole({ role: 'project_manager', tenant_kind: 'customer' })).toBe('project_manager')
    expect(editorRole(undefined)).toBeUndefined()
  })
})

describe('assistantAllowed', () => {
  it('is off for a customer, and in a vendor org whose client switched the assistant off', () => {
    const access = { mcp: true, edits: true }
    expect(assistantAllowed({ tenant_kind: 'vendor', vendor_ai_access: { ...access, assistant: false } })).toBe(false)
    expect(assistantAllowed({ tenant_kind: 'vendor', vendor_ai_access: { ...access, assistant: true } })).toBe(true)
    expect(assistantAllowed({ tenant_kind: 'customer' })).toBe(true)
    expect(assistantAllowed(undefined)).toBe(true)
    expect(assistantAllowed({ tenant_kind: 'customer', role: 'customer' })).toBe(false)
    expect(assistantAllowed({ tenant_kind: 'customer', role: 'linguist' })).toBe(true)
  })
})

describe('downloadsAllowed', () => {
  it('is off only in a vendor org whose client keeps its work online only', () => {
    expect(downloadsAllowed({ tenant_kind: 'vendor', vendor_online_only: true })).toBe(false)
    expect(downloadsAllowed({ tenant_kind: 'vendor', vendor_online_only: false })).toBe(true)
    expect(downloadsAllowed({ tenant_kind: 'vendor' })).toBe(true)
    // Only a vendor org's flag counts.
    expect(downloadsAllowed({ tenant_kind: 'customer', vendor_online_only: true })).toBe(true)
    expect(downloadsAllowed(undefined)).toBe(true)
  })
})

describe('mayChangeAccess', () => {
  it('in an ordinary org lets an owner or admin act only on a lower role', () => {
    expect(mayChangeAccess('owner', 'admin', false)).toBe(true)
    expect(mayChangeAccess('owner', 'owner', false)).toBe(false)
    expect(mayChangeAccess('admin', 'project_manager', false)).toBe(true)
    expect(mayChangeAccess('admin', 'customer', false)).toBe(true)
    expect(mayChangeAccess('admin', 'requester', false)).toBe(true)
    expect(mayChangeAccess('admin', 'admin', false)).toBe(false)
    expect(mayChangeAccess('admin', 'owner', false)).toBe(false)
  })

  it('in a vendor org lets an admin act on another admin', () => {
    expect(mayChangeAccess('admin', 'admin', true)).toBe(true)
    expect(mayChangeAccess('admin', 'linguist', true)).toBe(true)
  })

  it('never lets a project manager, a linguist or an unknown role act', () => {
    expect(mayChangeAccess('project_manager', 'linguist', false)).toBe(false)
    expect(mayChangeAccess('linguist', 'customer', false)).toBe(false)
    expect(mayChangeAccess(undefined, 'linguist', false)).toBe(false)
    expect(mayChangeAccess('owner', 'mystery', false)).toBe(false)
  })
})

describe('mayEnable', () => {
  it('after an email change lets any owner or admin enable, but only an owner an owner', () => {
    expect(mayEnable('admin', 'admin', false, 'email_changed')).toBe(true)
    expect(mayEnable('admin', 'linguist', false, 'email_changed')).toBe(true)
    expect(mayEnable('admin', 'owner', false, 'email_changed')).toBe(false)
    expect(mayEnable('owner', 'owner', false, 'email_changed')).toBe(true)
    expect(mayEnable('project_manager', 'linguist', false, 'email_changed')).toBe(false)
    expect(mayEnable('admin', 'admin', true, 'email_changed')).toBe(true)
  })

  it('for any other reason keeps the rank rule', () => {
    expect(mayEnable('admin', 'admin', false, 'offboarded')).toBe(false)
    expect(mayEnable('owner', 'admin', false, 'inactive')).toBe(true)
    expect(mayEnable('owner', 'owner', false, null)).toBe(false)
  })

  it('isAdminOnly is true for owner and admin alone in a client org, never in a vendor org', () => {
    expect(isAdminOnly(['owner'])).toBe(true)
    expect(isAdminOnly(['admin'])).toBe(true)
    expect(isAdminOnly(['admin', 'linguist'])).toBe(false)
    expect(isAdminOnly(['project_manager'])).toBe(false)
    expect(isAdminOnly([])).toBe(false)
    expect(isAdminOnly(['admin'], true)).toBe(false)
  })
})

describe('commentsReachClient', () => {
  it("is off only for a vendor org's linguist the client does not allow", () => {
    expect(commentsReachClient({ tenant_kind: 'vendor', role: 'linguist' })).toBe(false)
    expect(commentsReachClient({ tenant_kind: 'vendor', role: 'linguist', vendor_linguist_comments: false })).toBe(false)
    expect(commentsReachClient({ tenant_kind: 'vendor', role: 'linguist', vendor_linguist_comments: true })).toBe(true)
    // The vendor's admins and project managers always may.
    expect(commentsReachClient({ tenant_kind: 'vendor', role: 'admin' })).toBe(true)
    expect(commentsReachClient({ tenant_kind: 'vendor', role: 'project_manager', vendor_linguist_comments: false })).toBe(true)
    // Only a vendor org's flag counts.
    expect(commentsReachClient({ tenant_kind: 'customer', role: 'linguist' })).toBe(true)
    expect(commentsReachClient(undefined)).toBe(true)
  })
})
