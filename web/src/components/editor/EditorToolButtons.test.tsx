import { describe, it, expect, vi, afterEach } from 'vitest'
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { TooltipProvider } from '@/components/ui/tooltip'
import { recordSpellLanguage } from '@/lib/spellcheck-language'
import { RunQAButton, SpellCheckButton } from './EditorToolButtons'
import { NO_QA_PROFILE_REASON } from '@/lib/qa-findings'
import type { QAReport } from '@/api'
import { menuItem } from '@/test/menu'

vi.mock('@/api', () => ({
  listLanguages: async () => [
    { code: 'es', name: 'Spanish' }, { code: 'es-us', name: 'Spanish (US)' }, { code: 'tr', name: 'Turkish' },
  ],
}))

function renderButton(language: string, onClick = vi.fn()) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <TooltipProvider>
        <SpellCheckButton language={language} disabled={false} onClick={onClick} />
      </TooltipProvider>
    </QueryClientProvider>,
  )
  return onClick
}

afterEach(cleanup)

describe('SpellCheckButton', () => {
  it('shows no note before a check has said anything', () => {
    renderButton('it-ch')
    expect(screen.queryByTestId('spellcheck-language-note')).toBeNull()
  })

  it('says once that a locale without its own dictionary is checked with the general language', async () => {
    const onClick = renderButton('es-us')
    act(() => recordSpellLanguage({ requested: 'es-us', used: 'es', status: 'fallback' }))

    expect(await screen.findByText('No Spanish (US) dictionary. Spelling is checked with general Spanish.'))
      .toHaveAttribute('data-testid', 'spellcheck-language-note')
    await userEvent.click(screen.getByTestId('open-spellcheck'))
    expect(onClick).toHaveBeenCalledOnce()
  })

  it('says spell check is not available, and is off, for a language without rules', async () => {
    const onClick = renderButton('tr')
    act(() => recordSpellLanguage({ requested: 'tr', used: '', status: 'unsupported' }))

    expect(await screen.findByTestId('spellcheck-language-note')).toHaveTextContent('Spell check is not available for Turkish.')
    const button = screen.getByTestId('open-spellcheck')
    expect(button).toHaveAttribute('aria-disabled', 'true')
    // The reason shows on hover too: the note, then the tooltip in its portal.
    await userEvent.hover(button)
    await waitFor(() => expect(screen.getAllByText('Spell check is not available for Turkish.')).toHaveLength(2), { timeout: 3000 })
    await userEvent.click(button)
    expect(onClick).not.toHaveBeenCalled()
  })

  it('shows no note for a language checked as asked', () => {
    renderButton('es')
    act(() => recordSpellLanguage({ requested: 'es', used: 'es', status: 'exact' }))
    expect(screen.queryByTestId('spellcheck-language-note')).toBeNull()
  })
})

describe('RunQAButton', () => {
  const report = (profileAssigned: boolean): QAReport => ({
    summary: { error: 1, warning: 1, info: 0, ignored: 0 }, results: [], profile_assigned: profileAssigned,
  })
  const renderQA = (r: QAReport, { running = false, exporting = false } = {}) => {
    const onRun = vi.fn()
    const onExport = vi.fn()
    render(
      <TooltipProvider>
        <RunQAButton report={r} running={running} exporting={exporting} disabled={false} onRun={onRun} onExport={onExport} />
      </TooltipProvider>,
    )
    return { onRun, onExport }
  }

  it('runs QA from the main part, with the open findings in its label', async () => {
    const { onRun, onExport } = renderQA(report(true))
    const run = screen.getByTestId('run-qa-btn')
    expect(run).toHaveTextContent('QA (2)')
    await userEvent.click(run)
    expect(onRun).toHaveBeenCalledOnce()
    expect(onExport).not.toHaveBeenCalled()
  })

  it('without an export (no download allowed) runs QA and its menu has no Download QA report', async () => {
    const onRun = vi.fn()
    render(
      <TooltipProvider>
        <RunQAButton report={report(true)} running={false} exporting={false} disabled={false} onRun={onRun} />
      </TooltipProvider>,
    )
    await userEvent.click(screen.getByTestId('run-qa-btn'))
    expect(onRun).toHaveBeenCalledOnce()
    await userEvent.click(screen.getByTestId('qa-menu-btn'))
    expect(await screen.findByTestId('run-qa-scope-item')).toBeInTheDocument()
    expect(screen.queryByTestId('export-qa-report-item')).toBeNull()
  })

  it('downloads the QA report from the chevron menu', async () => {
    const { onRun, onExport } = renderQA(report(true))
    await userEvent.click(screen.getByRole('button', { name: 'More QA actions' }))
    const item = await menuItem('export-qa-report-item')
    expect(item).toHaveAttribute('role', 'menuitem')
    expect(item).toHaveTextContent('Download QA report')
    await userEvent.click(item)
    expect(onExport).toHaveBeenCalledOnce()
    expect(onRun).not.toHaveBeenCalled()
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull())
  })

  it('runs QA once on a custom scope that starts from the profile\'s scope', async () => {
    const r: QAReport = { ...report(true), profile_scope: { exclude_locked: true, exclude_origins: ['ice'], exclude_statuses: [] } }
    const { onRun, onExport } = renderQA(r)
    await userEvent.click(screen.getByRole('button', { name: 'More QA actions' }))
    await userEvent.click(await menuItem('run-qa-scope-item'))
    const dialog = await screen.findByTestId('qa-scope-run-dialog')
    expect(within(dialog).getByTestId('qa-run-scope-locked')).not.toBeChecked()
    expect(within(dialog).getByTestId('qa-run-scope-origin-ice')).not.toBeChecked()
    expect(within(dialog).getByTestId('qa-run-scope-origin-mt')).toBeChecked()

    await userEvent.click(within(dialog).getByTestId('qa-run-scope-origin-mt'))
    await userEvent.click(within(dialog).getByTestId('qa-run-scope-status-untranslated'))
    await userEvent.click(within(dialog).getByTestId('qa-run-scope-submit'))
    expect(onRun).toHaveBeenCalledExactlyOnceWith({
      exclude_locked: true, exclude_origins: ['ice', 'mt'], exclude_statuses: ['untranslated'],
    })
    expect(onExport).not.toHaveBeenCalled()
    await waitFor(() => expect(screen.queryByTestId('qa-scope-run-dialog')).toBeNull())
  })

  it('cancels a custom scope run without running QA', async () => {
    const { onRun } = renderQA(report(true))
    await userEvent.click(screen.getByRole('button', { name: 'More QA actions' }))
    await userEvent.click(await menuItem('run-qa-scope-item'))
    const dialog = await screen.findByTestId('qa-scope-run-dialog')
    expect(within(dialog).getByTestId('qa-run-scope-locked')).toBeChecked()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    expect(onRun).not.toHaveBeenCalled()
  })

  it('keeps both parts off, with the reason, while the project has no QA profile', async () => {
    const { onRun, onExport } = renderQA(report(false))
    for (const testId of ['run-qa-btn', 'qa-menu-btn']) {
      const button = screen.getByTestId(testId)
      expect(button, testId).toHaveAttribute('aria-disabled', 'true')
      await userEvent.hover(button)
      expect(await screen.findByText(NO_QA_PROFILE_REASON)).toBeInTheDocument()
      await userEvent.click(button)
      await userEvent.unhover(button)
      await waitFor(() => expect(screen.queryByText(NO_QA_PROFILE_REASON)).toBeNull())
    }
    expect(screen.queryByRole('menu')).toBeNull()
    expect(onRun).not.toHaveBeenCalled()
    expect(onExport).not.toHaveBeenCalled()
  })

  it('says it is exporting, with a spinner on the chevron, and takes no click on either part', async () => {
    const { onRun, onExport } = renderQA(report(true), { exporting: true })
    const run = screen.getByTestId('run-qa-btn')
    const menu = screen.getByTestId('qa-menu-btn')
    expect(run).toHaveTextContent('Exporting...')
    expect(menu).toHaveAttribute('aria-busy', 'true')
    expect(run).toBeDisabled()
    expect(menu).toBeDisabled()
    await userEvent.click(run)
    await userEvent.click(menu)
    expect(screen.queryByRole('menu')).toBeNull()
    expect(onRun).not.toHaveBeenCalled()
    expect(onExport).not.toHaveBeenCalled()
  })

  it('keeps both parts off while QA runs, so no export starts', async () => {
    const { onRun, onExport } = renderQA(report(true), { running: true })
    const run = screen.getByTestId('run-qa-btn')
    const menu = screen.getByTestId('qa-menu-btn')
    expect(run).toHaveTextContent('Checking...')
    expect(run).toBeDisabled()
    expect(menu).toBeDisabled()
    await userEvent.click(menu)
    expect(screen.queryByRole('menu')).toBeNull()
    expect(onRun).not.toHaveBeenCalled()
    expect(onExport).not.toHaveBeenCalled()
  })
})
