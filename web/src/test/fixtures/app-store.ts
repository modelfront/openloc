import type { AppStoreReport, AppStoreStatus } from '../../api'

export const TEST_STORE_NOTICE = 'OpenLoc is under the Business Source License. Write to licensing@example.com.'

/** The daily report with no organizations listed. */
export const TEST_STORE_REPORT: AppStoreReport = {
  company: 'Acme', admin_email: 'owner@acme.example', version: 'abc123',
  extensions: [{ id: 'github', version: '1.0.0', tier: 'verified' }],
  usage_day: '2026-11-29', last_day: {}, total: { users: 3 },
}

export const TEST_STORE_NOT_CONNECTED: AppStoreStatus = {
  connected: false, managed: false, store_url: 'https://store.example.com',
  line: 'This server is not connected to the Store.', notice: TEST_STORE_NOTICE, warn: false,
  shared: false,
}

export const TEST_STORE_CONNECTED: AppStoreStatus = {
  ...TEST_STORE_NOT_CONNECTED, connected: true, plan: 'own_content', company: 'Acme', admin_email: 'owner@acme.example',
  connected_at: '2026-11-09T10:00:00Z', key_expires_at: '2026-12-09T10:00:00Z', last_report_at: '2026-11-09T11:00:00Z',
  state: 'active', since: '2026-11-09T10:00:00Z', line: "This server's Store access is active.",
}
