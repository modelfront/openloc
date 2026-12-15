import { describe, it, expect, vi, afterEach } from 'vitest'
import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { queryKeys } from '@/lib/query-keys'
import { recordSpellLanguage } from '@/lib/spellcheck-language'
import { ScopeSelectionBar } from './ScopeSelectionBar'

vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  listLanguages: async () => [{ code: 'km-kh', name: 'Khmer (Cambodia)' }],
}))

function renderBar(targetLanguage: string, onSpellCheck = vi.fn()) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  qc.setQueryData(queryKeys.auth.me, { role: 'owner', tenant_kind: 'customer' })
  render(
    <QueryClientProvider client={qc}>
      <ScopeSelectionBar
        projectId={1}
        picked={[1]}
        selectedCount={1}
        rowOf={() => undefined}
        rowFile={() => ({ jobId: 1, fileId: 1, canEdit: true, plainText: false })}
        isManager
        beforeRun={async () => {}}
        onClearSelection={() => {}}
        joinRefusal={null}
        onRunQA={() => {}}
        qaRunning={false}
        onSpellCheck={onSpellCheck}
        targetLanguage={targetLanguage}
        onFindReplace={() => {}}
      />
    </QueryClientProvider>,
  )
  return onSpellCheck
}

afterEach(cleanup)

// The multi-file editor's selection bar turns Spell check off, with the
// toolbar's reason, once a check finds the files' language has no spell check.
describe('ScopeSelectionBar spell check', () => {
  it('is off, with the reason, for a language without spell check', async () => {
    const onSpellCheck = renderBar('km-kh')
    // The button re-mounts inside its reason's tooltip, so it is looked up again.
    const button = () => screen.getByTestId('segment-bulk-spellcheck')
    expect(button()).not.toHaveAttribute('aria-disabled')

    act(() => recordSpellLanguage({ requested: 'km-kh', used: '', status: 'unsupported' }))
    await waitFor(() => expect(button()).toHaveAttribute('aria-disabled', 'true'))
    await userEvent.hover(button())
    expect(await screen.findByText('Spell check is not available for Khmer (Cambodia).', undefined, { timeout: 3000 })).toBeInTheDocument()
    await userEvent.click(button())
    expect(onSpellCheck).not.toHaveBeenCalled()
  })

  it('opens the dialog for a language with spell check', async () => {
    const onSpellCheck = renderBar('fr')
    act(() => recordSpellLanguage({ requested: 'fr', used: 'fr', status: 'exact' }))
    await userEvent.click(screen.getByTestId('segment-bulk-spellcheck'))
    expect(onSpellCheck).toHaveBeenCalledOnce()
  })
})
