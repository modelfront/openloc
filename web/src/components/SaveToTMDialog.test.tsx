// What the Save to TM dialog tells a manager before and after the run: whether
// the project lets AI-approved segments in, what was already up to date, and
// which languages have no translation memory to write to.

import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { render, screen, cleanup, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import SaveToTMDialog from './SaveToTMDialog'
import type { SaveToTMSummary } from '../api'

const mockGetProjectSettings = vi.fn()

vi.mock('../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api')>()
  return { ...actual, getProjectSettings: (...a: unknown[]) => mockGetProjectSettings(...a) }
})

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() } }))

function summary(over: Partial<SaveToTMSummary> = {}): SaveToTMSummary {
  return {
    written: 0, unchanged: 0, tm_writes: 0, no_write_tm_languages: [],
    skipped: { empty: 0, unconfirmed: 0, auto_approved: 0, no_write_tm: 0 },
    ...over,
  }
}

function setup(result: SaveToTMSummary, languages?: string[]) {
  const save = vi.fn().mockResolvedValue(result)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <SaveToTMDialog open onOpenChange={vi.fn()} projectId={7} subject="guide.docx" languages={languages} save={save} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return { save }
}

beforeEach(() => {
  mockGetProjectSettings.mockReset().mockResolvedValue({ project: { tm_save_auto_approved: false } })
})
afterEach(cleanup)

describe('SaveToTMDialog', () => {
  it('lets the user pick target languages when the file has several, and sends only the ticked ones', async () => {
    const user = userEvent.setup()
    const { save } = setup(summary(), ['de', 'fr', 'ja'])
    expect(screen.getByTestId('save-to-tm-languages-fr')).toBeChecked()
    await user.click(screen.getByTestId('save-to-tm-languages-fr'))
    await user.click(screen.getByTestId('save-to-tm-confirm'))
    expect(save.mock.calls[0][0]).toEqual({ include_unconfirmed: false, target_languages: ['de', 'ja'] })
  })

  it('cannot save with no language ticked; Select all ticks them again', async () => {
    const user = userEvent.setup()
    const { save } = setup(summary(), ['de', 'fr'])
    await user.click(screen.getByTestId('save-to-tm-languages-clear'))
    expect(screen.getByTestId('save-to-tm-confirm')).toHaveAttribute('aria-disabled', 'true')
    await user.click(screen.getByTestId('save-to-tm-confirm'))
    expect(save).not.toHaveBeenCalled()
    await user.click(screen.getByTestId('save-to-tm-languages-select-all'))
    await user.click(screen.getByTestId('save-to-tm-confirm'))
    expect(save.mock.calls[0][0]).toEqual({ include_unconfirmed: false, target_languages: ['de', 'fr'] })
  })

  it('says why Save is disabled while no language is ticked', async () => {
    const user = userEvent.setup()
    setup(summary(), ['de', 'fr'])
    await user.click(screen.getByTestId('save-to-tm-languages-clear'))
    await user.hover(screen.getByTestId('save-to-tm-confirm'))
    expect(await screen.findByText('Tick at least one language to save.')).toBeInTheDocument()
  })

  it('names the languages it saved in the result', async () => {
    const user = userEvent.setup()
    setup(summary({ written: 3, tm_writes: 3 }), ['de', 'fr', 'ja'])
    await user.click(screen.getByTestId('save-to-tm-languages-fr'))
    await user.click(screen.getByTestId('save-to-tm-confirm'))
    expect(await screen.findByTestId('save-to-tm-result-languages')).toHaveTextContent(/^Target languages: de, ja\.$/i)
  })

  it('names no languages in the result when there was nothing to pick', async () => {
    const user = userEvent.setup()
    setup(summary({ written: 1, tm_writes: 1 }), ['de'])
    await user.click(screen.getByTestId('save-to-tm-confirm'))
    await screen.findByTestId('save-to-tm-result')
    expect(screen.queryByTestId('save-to-tm-result-languages')).not.toBeInTheDocument()
  })

  it('shows no language list for one language or a job, and sends no languages', async () => {
    const user = userEvent.setup()
    const { save } = setup(summary(), ['de'])
    expect(screen.queryByTestId('save-to-tm-languages')).not.toBeInTheDocument()
    await user.click(screen.getByTestId('save-to-tm-confirm'))
    expect(save.mock.calls[0][0]).toEqual({ include_unconfirmed: false })
  })

  it('says before the run that AI-approved segments are left out, with a link to change it', async () => {
    setup(summary())
    const line = await screen.findByTestId('save-to-tm-ai-setting')
    expect(line).toHaveTextContent('Segments approved by an AI step or the assistant are left out')
    expect(within(line).getByRole('link', { name: 'Choose a TM profile' })).toHaveAttribute('href', '/projects/7/settings')
    expect(mockGetProjectSettings).toHaveBeenCalledWith(7)
  })

  it('says they are included and links to the profile that controls the setting', async () => {
    mockGetProjectSettings.mockResolvedValue({ project: { tm_save_auto_approved: true }, tm_profile: { id: 3 } })
    setup(summary())
    expect(await screen.findByTestId('save-to-tm-ai-setting')).toHaveTextContent('are included')
    expect(screen.getByRole('link', { name: 'Change in TM profile' })).toHaveAttribute('href', '/memories/profiles/3')
  })

  it('tells new segments apart from ones the memory already held', async () => {
    const user = userEvent.setup()
    setup(summary({ written: 2, unchanged: 6, tm_writes: 8 }))
    await user.click(screen.getByTestId('save-to-tm-confirm'))
    expect(await screen.findByTestId('save-to-tm-result')).toHaveTextContent(
      'Saved 2 segments to translation memory. 6 other segments were already up to date.')
  })

  it('says the memory was already up to date when nothing changed', async () => {
    const user = userEvent.setup()
    setup(summary({ unchanged: 1, tm_writes: 1 }))
    await user.click(screen.getByTestId('save-to-tm-confirm'))
    expect(await screen.findByTestId('save-to-tm-result')).toHaveTextContent(
      'Translation memory was already up to date for 1 segment.')
  })

  it('names the languages with no translation memory to write to and links to the settings', async () => {
    const user = userEvent.setup()
    setup(summary({ written: 3, tm_writes: 3, no_write_tm_languages: ['ja', 'it'], skipped: { empty: 0, unconfirmed: 0, auto_approved: 0, no_write_tm: 9 } }))
    await user.click(screen.getByTestId('save-to-tm-confirm'))
    const row = await screen.findByTestId('save-to-tm-skipped-no_write_tm')
    expect(row).toHaveTextContent('9 segments: no translation memory with Write for ja, it')
    expect(within(row).getByRole('link', { name: 'Add one in project settings' })).toHaveAttribute('href', '/projects/7/settings')
  })
})
