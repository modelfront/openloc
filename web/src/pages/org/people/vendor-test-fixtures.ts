import type { VendorOrg } from '@/api'

/** The Acme Vendors org with no admins or pairs and every switch at its default; `over` changes what a test needs. */
export const vendorOrg = (over: Partial<VendorOrg> = {}): VendorOrg => ({
  id: 4, name: 'Acme Vendors', created_at: '2026-10-31T00:00:00Z', disabled_at: null, admins: [], language_pairs: [],
  ai_access: { mcp: true, assistant: true, edits: true }, online_only: false, linguist_comments: false,
  limits: { steps: [], domains: [] }, status: { status: 'active', on_hold_until: null, note: null }, ...over,
})
