// The multi-file editor's Complete step: one dialog for every open file the
// user may complete. Pins what each file would leave unapproved, when
// "Approve all and complete" is offered, what the buttons send, and how a
// file that did not complete is reported.
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ScopeFile } from '@/api'
import { renderAtRoute } from '@/test/router'
import { ScopeCompleteDialog } from './ScopeCompleteDialog'

// A vendor's delivery reads how many internal comment threads it could share.
const internalThreads = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getVendorInternalThreads: (...a: unknown[]) => internalThreads(...a),
}))
beforeEach(() => { internalThreads.mockReset().mockResolvedValue([]) })

const file = (job_id: number, file_name: string): ScopeFile => ({
  job_id, file_id: job_id, file_name, file_format: 'txt', inline_html: true,
  first_row: 0, row_count: 3, step_name: 'Translation', step_assignee: 1, has_previous_step: false, step_handed_in: false,
})

function renderDialog(over: Partial<Parameters<typeof ScopeCompleteDialog>[0]> = {}) {
  const onConfirm = vi.fn()
  renderAtRoute(
    <ScopeCompleteDialog
      open
      onOpenChange={() => {}}
      files={[file(1, 'a.txt'), file(2, 'b.txt')]}
      unapproved={[{ drafts: 0, untranslated: 0, locked: 0 }, { drafts: 2, untranslated: 1, locked: 0 }]}
      pending={false}
      failures={null}
      onConfirm={onConfirm}
      {...over}
    />,
    { url: '/', path: '/' },
  )
  return onConfirm
}

describe('ScopeCompleteDialog', () => {
  it('lists each file with what it would leave unapproved', () => {
    renderDialog()
    const list = screen.getByTestId('scope-complete-files')
    expect(list).toHaveTextContent('a.txtall approved')
    expect(list).toHaveTextContent('b.txt3 not approved')
    expect(screen.getByTestId('scope-complete-unapproved')).toHaveTextContent('There are 2 drafts and 1 untranslated segment.')
  })

  it('sends the trimmed comment, with approve all only from its button', async () => {
    const onConfirm = renderDialog()
    await userEvent.type(screen.getByLabelText(/Comment for next assignee/), '  Check the terms  ')
    await userEvent.click(screen.getByTestId('complete-approve-all'))
    expect(onConfirm).toHaveBeenLastCalledWith('Check the terms', true, false, false)
    await userEvent.click(screen.getByTestId('complete-confirm'))
    expect(onConfirm).toHaveBeenLastCalledWith('Check the terms', false, false, false)
  })

  it('offers no approve all when nothing is a draft', () => {
    renderDialog({ unapproved: [{ drafts: 0, untranslated: 0, locked: 0 }, { drafts: 0, untranslated: 2, locked: 0 }] })
    expect(screen.queryByTestId('complete-approve-all')).toBeNull()
  })

  // A bilingual file can import segments locked but unconfirmed; they add to
  // each file's count and the sum, but Approve all leaves them.
  it('counts locked unconfirmed segments per file and in total, without offering approve all', () => {
    renderDialog({ unapproved: [{ drafts: 0, untranslated: 0, locked: 1 }, { drafts: 0, untranslated: 1, locked: 2 }] })
    const list = screen.getByTestId('scope-complete-files')
    expect(list).toHaveTextContent('a.txt1 not approved')
    expect(list).toHaveTextContent('b.txt3 not approved')
    expect(screen.getByTestId('scope-complete-unapproved')).toHaveTextContent('There are 3 locked unconfirmed segments and 1 untranslated segment.')
    expect(screen.queryByTestId('complete-approve-all')).toBeNull()
  })

  it('names each file that did not complete and why', () => {
    renderDialog({
      failures: [
        { job_id: 2, outcome: 'blocked', blocked: [{ id: 5, reason: 'held' }] },
        { job_id: 1, outcome: 'failed', error: { code: 'forbidden', message: 'only the assignee can complete' } },
      ],
    })
    const failures = screen.getByTestId('scope-complete-failures')
    expect(failures).toHaveTextContent('b.txt: 1 segment could not be approved')
    expect(failures).toHaveTextContent('a.txt: only the assignee can complete')
  })

  it("delivers files a vendor's linguist all handed in, and says Deliver throughout", async () => {
    const onConfirm = renderDialog({ vendor: { manager: true, clientName: 'Client Org', handedIn: true } })
    expect(screen.getByRole('heading', { name: 'Deliver 2 files' })).toBeInTheDocument()
    expect(screen.queryByTestId('complete-delivery')).toBeNull()
    expect(screen.getByTestId('complete-confirm')).toHaveTextContent(/^Deliver$/)
    expect(screen.getByTestId('complete-approve-all')).toHaveTextContent('Approve all and deliver')
    expect(screen.getByTestId('complete-approve-all')).toHaveClass('bg-blue-600')
    await userEvent.click(screen.getByTestId('complete-confirm'))
    expect(onConfirm).toHaveBeenLastCalledWith('', false, false, false)
  })

  it("sends only the deliverer's comment for handed-in files, and says the linguists' comments stay", async () => {
    const onConfirm = renderDialog({ vendor: { manager: true, clientName: 'Client Org', handedIn: true } })
    expect(screen.getByTestId('complete-comment-hint')).toHaveTextContent('are not passed on')
    await userEvent.type(screen.getByLabelText(/Comment for Client Org/), 'Checked')
    await userEvent.click(screen.getByTestId('complete-confirm'))
    expect(onConfirm).toHaveBeenLastCalledWith('Checked', false, false, false)
  })

  it("shares a vendor's internal comment threads with a delivery only when ticked, never with a hand-in", async () => {
    internalThreads.mockResolvedValue([{ job_id: 1, open_threads: 1 }, { job_id: 2, open_threads: 3 }])
    const onConfirm = renderDialog({ vendor: { manager: true, clientName: 'Client Org' } })
    const share = await screen.findByLabelText(/Share 4 internal comment threads with Client Org/)
    expect(internalThreads).toHaveBeenCalledWith([1, 2])
    await userEvent.click(screen.getByTestId('complete-confirm'))
    expect(onConfirm).toHaveBeenLastCalledWith('', false, false, false)
    await userEvent.click(share)
    await userEvent.click(screen.getByTestId('complete-confirm'))
    expect(onConfirm).toHaveBeenLastCalledWith('', false, false, true)
    // Marking the files ready to deliver shares nothing: the choice is gone.
    await userEvent.click(screen.getByTestId('complete-delivery-hand_in'))
    expect(screen.queryByTestId('share-comments')).toBeNull()
    await userEvent.click(screen.getByTestId('complete-confirm'))
    expect(onConfirm).toHaveBeenLastCalledWith('', false, true, false)
  })
})
