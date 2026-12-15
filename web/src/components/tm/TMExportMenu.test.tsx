import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

import { TMExportMenu } from './TMExportMenu'
import { menuItem } from '@/test/menu'

const exportTMX = vi.fn().mockResolvedValue(undefined)
vi.mock('@/api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api')>()
  return { ...actual, exportTMX: (...args: unknown[]) => exportTMX(...args) }
})

const renderMenu = (pendingCount = 3) => render(
  <QueryClientProvider client={new QueryClient()}>
    <TMExportMenu tmId={7} tmName="Marketing" pendingCount={pendingCount} />
  </QueryClientProvider>,
)

beforeEach(() => exportTMX.mockClear())
afterEach(cleanup)

describe('TMExportMenu', () => {
  it('names the button Export TMX', () => {
    renderMenu()
    expect(screen.getByTestId('tm-export-btn')).toHaveTextContent('Export TMX')
  })

  it('disables Pending only when the memory has no pending entries, and says why', async () => {
    renderMenu(0)
    await userEvent.click(screen.getByTestId('tm-export-btn'))
    const pending = await menuItem('tm-export-pending')
    expect(pending).toHaveAttribute('data-disabled')
    expect(pending).toHaveTextContent('No pending entries')
    expect(await menuItem('tm-export-all')).not.toHaveAttribute('data-disabled')
  })

  for (const scope of ['all', 'confirmed', 'pending'] as const) {
    it(`exports ${scope} entries from its menu item`, async () => {
      renderMenu()
      await userEvent.click(screen.getByTestId('tm-export-btn'))
      await userEvent.click(await menuItem(`tm-export-${scope}`))
      expect(exportTMX).toHaveBeenCalledWith(7, 'Marketing', scope)
    })
  }
})
