import { describe, it, expect } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import type { ConnectionRun } from '@/api'
import { RunDetails } from './ConnectionHistoryTab'

const RUN: ConnectionRun = {
  id: 1, kind: 'sync', status: 'succeeded', items_seen: 10, items_changed: 3, skipped: [],
  project_id: null, target_language: '', external_url: '', error: '',
  started_at: '2026-11-01T10:00:00Z', finished_at: '2026-11-01T10:01:00Z',
}

const show = (run: Partial<ConnectionRun>, connectorId = 'github') =>
  render(<MemoryRouter><RunDetails run={{ ...RUN, ...run }} connectorId={connectorId} /></MemoryRouter>)

describe('RunDetails', () => {
  it('sums up a sync and links its project', () => {
    show({ project_id: 42 })
    expect(screen.getByText('3 changed of 10')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Open project' })).toHaveAttribute('href', '/projects/42')
  })

  it('shows a delivery as its language and the pull request, in a new tab', () => {
    show({ kind: 'deliver', target_language: 'de', external_url: 'https://git.example.com/acme/docs/pull/5' })
    expect(screen.getByText('de')).toBeInTheDocument()
    const link = screen.getByRole('link', { name: /Open pull request/ })
    expect(link).toHaveAttribute('href', 'https://git.example.com/acme/docs/pull/5')
    expect(link).toHaveAttribute('target', '_blank')
    expect(screen.queryByText(/changed of/)).not.toBeInTheDocument()
  })

  it("names a delivery's link after the content system that is not a repository", () => {
    show({ kind: 'deliver', target_language: 'de', external_url: 'https://acme.zendesk.com/hc/de' }, 'zendesk')
    expect(screen.getByRole('link', { name: /^Open in Zendesk/ })).toHaveAttribute('href', 'https://acme.zendesk.com/hc/de')
  })

  it('shows the error of a failed run', () => {
    show({ status: 'failed', error: 'The access token was refused.' })
    expect(screen.getByText('The access token was refused.')).toBeInTheDocument()
  })

  it('lists skipped files behind a toggle', () => {
    show({ skipped: [{ path: 'logo.psd', reason: 'Unsupported format' }] })
    expect(screen.getByText('3 changed of 10 · 1 skipped')).toBeInTheDocument()
    expect(screen.queryByTestId('connection-run-skipped')).not.toBeInTheDocument()
    fireEvent.click(screen.getByTestId('connection-run-skipped-toggle'))
    expect(screen.getByTestId('connection-run-skipped')).toHaveTextContent('logo.psd: Unsupported format')
  })
})
