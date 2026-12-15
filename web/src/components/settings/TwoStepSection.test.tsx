import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { TwoStepSection } from './TwoStepSection'
import { groupKey } from '@/components/auth/TwoStepSetupDialog'

const api = vi.hoisted(() => ({ getTwoStepStatus: vi.fn() }))
vi.mock('../../api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

function renderSection() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<QueryClientProvider client={client}><TwoStepSection /></QueryClientProvider>)
}

beforeEach(() => api.getTwoStepStatus.mockReset())
afterEach(cleanup)

describe('TwoStepSection', () => {
  it('keeps Turn off disabled, with the organizations that require it, while one does', async () => {
    api.getTwoStepStatus.mockResolvedValue({ enabled: true, backup_codes_left: 9, available: true, required_by: ['Example Org'] })
    renderSection()
    const off = await screen.findByRole('button', { name: 'Turn off' })
    expect(off).toHaveAttribute('aria-disabled', 'true')
    await userEvent.hover(off)
    expect(await screen.findByText('Example Org requires two-step sign-in.')).toBeInTheDocument()
  })

  it('lets a person turn it off when no organization requires it', async () => {
    api.getTwoStepStatus.mockResolvedValue({ enabled: true, backup_codes_left: 9, available: true, required_by: [] })
    renderSection()
    const off = await screen.findByRole('button', { name: 'Turn off' })
    expect(off).toBeEnabled()
    expect(off).not.toHaveAttribute('aria-disabled', 'true')
    await userEvent.click(off)
    expect(await screen.findByRole('dialog', { name: 'Turn off two-step sign-in' })).toBeInTheDocument()
  })
})

describe('groupKey', () => {
  it('groups the key in fours', () => {
    expect(groupKey('CW42BJBGD5NG3BTH')).toBe('CW42 BJBG D5NG 3BTH')
    expect(groupKey('ABCDEF')).toBe('ABCD EF')
  })
})
