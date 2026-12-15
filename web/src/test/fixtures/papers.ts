import type { Paper } from '../../api'

/** A shared server's papers, as the Store lists them. */
export const TEST_PAPERS: Paper[] = [
  { id: 'store-terms', name: 'Store Terms', url: 'https://store.example.com/terms', version: '2026-11-27', accept: true },
  { id: 'hosted-terms', name: 'Hosted Terms', url: 'https://store.example.com/hosted-terms', version: '2026-12-11', accept: true },
  { id: 'hosted-dpa', name: 'Data Processing Agreement', url: 'https://store.example.com/hosted-dpa', version: '2026-12-11', accept: true },
  { id: 'store-privacy', name: 'Store Privacy Policy', url: 'https://store.example.com/privacy', version: '2026-11-27', accept: false },
  { id: 'hosted-privacy', name: 'Hosted Privacy Notice', url: 'https://store.example.com/hosted-privacy', version: '2026-12-11', accept: false },
]
