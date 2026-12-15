import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, screen } from '@testing-library/react'
import { renderAtRoute } from '@/test/router'
import DocumentPreviewPage from './DocumentPreviewPage'

vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getJob: vi.fn(async () => ({ id: 9, file_name: 'page.html' })),
  getMe: vi.fn(async () => ({ tenant_id: 7, tenant_name: 'Acme', test_of: 1 })),
}))
vi.mock('@/api/editor', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api/editor')>()),
  getDocumentPreview: vi.fn(async () => ({ kind: 'html', html: '<p>Hi</p>' })),
}))

beforeEach(() => {
  localStorage.clear()
  vi.useFakeTimers({ shouldAdvanceTime: true })
})
afterEach(() => vi.useRealTimers())

describe('DocumentPreviewPage', () => {
  it('keeps the size the user gives the window, for the next time it opens', () => {
    renderAtRoute(<DocumentPreviewPage />, { url: '/projects/2/jobs/9/preview', path: '/projects/:projectId/jobs/:jobId/preview' })
    vi.spyOn(window, 'innerWidth', 'get').mockReturnValue(1300)
    vi.spyOn(window, 'innerHeight', 'get').mockReturnValue(950)
    act(() => { window.dispatchEvent(new Event('resize')) })
    act(() => { vi.advanceTimersByTime(300) })
    expect(JSON.parse(localStorage.getItem('cat-preview-window-size')!)).toEqual({ width: 1300, height: 950 })
  })

  it('carries the mark of a test organization', async () => {
    renderAtRoute(<DocumentPreviewPage />, { url: '/projects/2/jobs/9/preview', path: '/projects/:projectId/jobs/:jobId/preview' })
    expect(await screen.findByTestId('session-banner')).toHaveTextContent('Test organization of Acme')
  })
})
