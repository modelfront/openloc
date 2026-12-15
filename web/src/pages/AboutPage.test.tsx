// Pins what the About page shows: OpenLoc's own links always, and the
// instance's version, hosting, support and integrations from GET /api/about.
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { AboutInfo } from '../api'

vi.mock('../api', () => ({ getAbout: vi.fn() }))

import { getAbout } from '../api'
import AboutPage from './AboutPage'

const aboutMock = vi.mocked(getAbout)

const INFO: AboutInfo = {
  version: 'abc1234', release_version: 'v0.2.0', sdk_level: 3,
  host_name: 'Acme Hosting', host_url: 'https://example.com',
  app_store_connected: true, app_store_url: 'https://store.example.com',
  tracker_connected: true, tracker_url: 'https://tracker.example.com',
}

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter><AboutPage /></MemoryRouter>
    </QueryClientProvider>,
  )
}

// The value cell beside a label in a DescriptionList.
const valueOf = (card: HTMLElement, label: string) =>
  within(card).getByText(label).nextElementSibling as HTMLElement

async function instanceCard() {
  const card = screen.getByTestId('about-instance')
  await within(card).findByText('Version')
  return card
}

beforeEach(() => { aboutMock.mockReset() })

describe('AboutPage', () => {
  it('names ModelFront as the supporter and links the website and source code', () => {
    aboutMock.mockResolvedValue(INFO)
    renderPage()
    const card = screen.getByTestId('about-openloc')
    expect(within(card).getByText('The open TMS built for AI')).toBeInTheDocument()
    expect(within(card).getByRole('link', { name: /ModelFront/ })).toHaveAttribute('href', 'https://modelfront.com/')
    expect(within(valueOf(card, 'Website')).getByRole('link')).toHaveAttribute('href', 'https://openloc.com/')
    expect(within(valueOf(card, 'Source code')).getByRole('link')).toHaveAttribute('href', 'https://github.com/modelfront/openloc')
  })

  it('shows the release and commit, the host, and each connection with its address', async () => {
    aboutMock.mockResolvedValue(INFO)
    renderPage()
    const card = await instanceCard()
    expect(valueOf(card, 'Version')).toHaveTextContent('v0.2.0abc1234')
    expect(valueOf(card, 'Integration SDK level')).toHaveTextContent('3')
    const rows: [string, string, string][] = [
      ['Hosting', 'Acme Hosting', 'https://example.com'],
      ['Support', 'ModelFront', 'https://tracker.example.com'],
      ['Integrations', 'OpenLoc Integration Store', 'https://store.example.com'],
    ]
    for (const [label, name, url] of rows) {
      const cell = valueOf(card, label)
      expect(cell).toHaveTextContent(name)
      expect(within(cell).getByLabelText('On')).toBeInTheDocument()
      expect(within(cell).getByRole('link')).toHaveAttribute('href', url)
    }
  })

  it('says what is missing when nothing is set or connected', async () => {
    aboutMock.mockResolvedValue({
      ...INFO, release_version: '', host_name: '', host_url: '',
      app_store_connected: false, app_store_url: '', tracker_connected: false, tracker_url: '',
    })
    renderPage()
    const card = await instanceCard()
    expect(valueOf(card, 'Version')).toHaveTextContent(/^abc1234$/)
    expect(valueOf(card, 'Hosting')).toHaveTextContent(/^Self-hosted$/)
    expect(within(valueOf(card, 'Hosting')).queryByLabelText('On')).toBeNull()
    for (const [label, text] of [['Support', 'No tracker connected'], ['Integrations', 'No Store connected']]) {
      const cell = valueOf(card, label)
      expect(cell).toHaveTextContent(text)
      expect(within(cell).getByLabelText('Off')).toBeInTheDocument()
      expect(within(cell).queryByRole('link')).toBeNull()
    }
  })

  it('shows a host name without a link when no host address is set', async () => {
    aboutMock.mockResolvedValue({ ...INFO, host_url: '' })
    renderPage()
    const cell = valueOf(await instanceCard(), 'Hosting')
    expect(cell).toHaveTextContent(/^Acme Hosting$/)
    expect(within(cell).getByLabelText('On')).toBeInTheDocument()
    expect(within(cell).queryByRole('link')).toBeNull()
  })

  it('says so when the instance details fail to load', async () => {
    aboutMock.mockRejectedValue(new Error('boom'))
    renderPage()
    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't load the instance details: boom")
    // OpenLoc's own card needs no server data.
    expect(screen.getByTestId('about-openloc')).toBeInTheDocument()
  })
})
