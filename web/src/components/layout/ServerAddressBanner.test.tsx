import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import fs from 'node:fs'
import path from 'node:path'
import { SOURCE_URL } from '@/lib/source-code'
import { BASE_URL_GUIDE, ServerAddressBanner } from './ServerAddressBanner'

const getMe = vi.fn()
const getAppConfig = vi.fn()
vi.mock('@/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getMe: () => getMe(),
  getAppConfig: () => getAppConfig(),
}))

const here = window.location.origin

function renderBanner() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={qc}><ServerAddressBanner /></QueryClientProvider>)
}

// Let both answers land before checking that nothing rendered.
const settled = async () => {
  await waitFor(() => expect(getMe).toHaveBeenCalled())
  await waitFor(() => expect(getAppConfig).toHaveBeenCalled())
  await new Promise(r => setTimeout(r, 0))
}

describe('ServerAddressBanner', () => {
  beforeEach(() => {
    getMe.mockReset().mockResolvedValue({ role: 'owner' })
    getAppConfig.mockReset().mockResolvedValue({ app_url: 'http://localhost:8080' })
  })

  it.each(['owner', 'admin'])('shows an %s both addresses when the browser is not at the server address', async (role) => {
    getMe.mockResolvedValue({ role })
    renderBanner()
    expect(await screen.findByTestId('server-address-banner')).toHaveTextContent(
      `This server’s address is set to http://localhost:8080, but you opened it at ${here}. Email links, the Store connection and some other things may not work.`,
    )
    expect(screen.getByRole('link', { name: /Fix BASE_URL/ })).toHaveAttribute('href', `${SOURCE_URL}/blob/main/deploy/README.md#2-configure`)
  })

  it.each(['manager', 'linguist'])('shows a %s nothing', async (role) => {
    getMe.mockResolvedValue({ role })
    renderBanner()
    await settled()
    expect(screen.queryByTestId('server-address-banner')).not.toBeInTheDocument()
  })

  it.each([here, `${here}/`, `${here}/app/`])('shows nothing when the server address is the browser origin (%s)', async (appURL) => {
    getAppConfig.mockResolvedValue({ app_url: appURL })
    renderBanner()
    await settled()
    expect(screen.queryByTestId('server-address-banner')).not.toBeInTheDocument()
  })

  it('shows nothing when the server names no address', async () => {
    getAppConfig.mockResolvedValue({ app_url: '' })
    renderBanner()
    await settled()
    expect(screen.queryByTestId('server-address-banner')).not.toBeInTheDocument()
  })

  it.each(['not a url', 'localhost:8080', 'tms.example.com:8080'])('shows the address as it is set when it is not an http(s) address (%s)', async (appURL) => {
    getAppConfig.mockResolvedValue({ app_url: appURL })
    renderBanner()
    expect(await screen.findByTestId('server-address-banner')).toHaveTextContent(
      `This server’s address is set to ${appURL}, but you opened it at ${here}.`,
    )
  })
})

// The link goes to the public repo's copy of the self-host guide; this checks
// that the file is still there and still has the heading the anchor names.
describe('BASE_URL_GUIDE', () => {
  it('points at a heading of the self-host guide', () => {
    const [file, anchor] = BASE_URL_GUIDE.replace(`${SOURCE_URL}/blob/main/`, '').split('#')
    const guide = fs.readFileSync(path.resolve(__dirname, '../../../..', file), 'utf8')
    // GitHub's anchor for a heading: lowercase, punctuation dropped, spaces to dashes.
    const anchors = [...guide.matchAll(/^#{1,6} (.+)$/gm)].map(m => m[1].trim().toLowerCase().replace(/[^\p{L}\p{N} _-]/gu, '').replace(/ /g, '-'))
    expect(anchors).toContain(anchor)
  })
})
