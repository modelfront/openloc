import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import WordCountSettings from './WordCountSettings'

const api = vi.hoisted(() => ({ getOrgSettings: vi.fn(), updateOrgSettings: vi.fn() }))
vi.mock('../../api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }))
vi.mock('sonner', () => ({ toast }))

const base = { open_registration: false, domain: null }

function renderSettings() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <WordCountSettings />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  api.getOrgSettings.mockReset()
  api.updateOrgSettings.mockReset()
  toast.success.mockReset()
})
afterEach(cleanup)

describe('WordCountSettingsSection', () => {
  it('turning the switch off sends only the word count choice and shows the saved state', async () => {
    api.getOrgSettings
      .mockResolvedValueOnce({ ...base, count_numbers_as_words: true })
      .mockResolvedValue({ ...base, count_numbers_as_words: false })
    api.updateOrgSettings.mockResolvedValue({ ...base, count_numbers_as_words: false })
    renderSettings()

    const toggle = await screen.findByRole('switch', { name: 'Count numbers as words' })
    expect(toggle).toBeChecked()
    expect(screen.getByRole('region', { name: 'Word count' })).toHaveTextContent('Numbers count as words')

    await userEvent.click(toggle)

    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Numbers no longer count as words in new uploads'))
    expect(api.updateOrgSettings).toHaveBeenCalledWith({ count_numbers_as_words: false })
    expect(screen.getByRole('switch', { name: 'Count numbers as words' })).not.toBeChecked()
    expect(screen.getByText(/is not counted as a word/)).toBeInTheDocument()
  })
})
