// The CAT editor's Complete step dialog: what it hands to onConfirm is what
// the advance request sends as the hand-off note for the next step.
import { describe, it, expect, vi, afterEach } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

import CompleteStepDialog, { type CompleteStepDialogProps } from './CompleteStepDialog'
import { renderAtRoute } from '@/test/router'

// A vendor's delivery reads how many internal comment threads it could share.
const internalThreads = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getVendorInternalThreads: (...a: unknown[]) => internalThreads(...a),
}))

afterEach(cleanup)

function renderDialog(extra: Partial<CompleteStepDialogProps> = {}) {
  const props: CompleteStepDialogProps = {
    open: true,
    onOpenChange: vi.fn(),
    stepName: 'Translation',
    isFinalStep: false,
    approvedCount: 3,
    unapproved: { drafts: 0, untranslated: 0, locked: 0 },
    canApproveAll: true,
    approveBlocked: null,
    pending: false,
    onConfirm: vi.fn(),
    onApproveAll: vi.fn(),
    ...extra,
  }
  render(<CompleteStepDialog {...props} />)
  return props
}

const commentBox = () => screen.queryByLabelText(/comment for next assignee/i)

describe('CompleteStepDialog', () => {
  it('completes with the comment written for the next assignee', async () => {
    const props = renderDialog()
    await userEvent.type(commentBox()!, 'Please check terminology')
    await userEvent.click(screen.getByRole('button', { name: 'Complete step' }))
    expect(props.onConfirm).toHaveBeenCalledWith('Please check terminology', false, false)
  })

  it('completes with an empty comment when none is written', async () => {
    const props = renderDialog()
    await userEvent.click(screen.getByRole('button', { name: 'Complete step' }))
    expect(props.onConfirm).toHaveBeenCalledWith('', false, false)
  })

  it('the final step has no next assignee, so it offers no comment box', async () => {
    const props = renderDialog({ isFinalStep: true })
    expect(commentBox()).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Complete final step' }))
    expect(props.onConfirm).toHaveBeenCalledWith('', false, false)
  })

  it('counts the drafts and untranslated segments left', () => {
    renderDialog({ unapproved: { drafts: 2, untranslated: 1, locked: 0 } })
    expect(screen.getByText('There are 2 drafts and 1 untranslated segment.')).toBeInTheDocument()
  })

  // A bilingual file can import segments locked but unconfirmed; "Approve all"
  // leaves them, so they are named but not offered for approval.
  it('names locked unconfirmed segments without offering Approve all', () => {
    renderDialog({ unapproved: { drafts: 0, untranslated: 0, locked: 2 } })
    expect(screen.getByText('There are 2 locked unconfirmed segments.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Approve all and complete' })).toBeNull()
  })

  it('Approve all and complete carries the comment for the next assignee', async () => {
    const props = renderDialog({ unapproved: { drafts: 2, untranslated: 0, locked: 0 } })
    await userEvent.type(commentBox()!, 'Check section 3')
    await userEvent.click(screen.getByRole('button', { name: 'Approve all and complete' }))
    expect(props.onApproveAll).toHaveBeenCalledWith('Check section 3', false, false)
    expect(props.onConfirm).not.toHaveBeenCalled()
  })

  it('offers Approve all only with drafts left and edits allowed', () => {
    renderDialog({ unapproved: { drafts: 0, untranslated: 2, locked: 0 } })
    expect(screen.queryByRole('button', { name: 'Approve all and complete' })).toBeNull()
    cleanup()
    renderDialog({ unapproved: { drafts: 2, untranslated: 0, locked: 0 }, canApproveAll: false })
    expect(screen.queryByRole('button', { name: 'Approve all and complete' })).toBeNull()
  })

  it('lists the segments Approve all could not approve', () => {
    renderDialog({ unapproved: { drafts: 1, untranslated: 0, locked: 0 }, approveBlocked: { toFix: ['3', '8'], held: [] } })
    const alert = screen.getByTestId('complete-approve-blocked')
    expect(alert).toHaveTextContent('The step was not completed.')
    expect(alert).toHaveTextContent('Segments 3, 8 could not be approved because of a QA error or a change made meanwhile. Fix them, then try again.')
    expect(alert).not.toHaveTextContent('someone else')
  })

  it('says which segments someone else is editing, apart from the ones to fix', () => {
    renderDialog({ unapproved: { drafts: 3, untranslated: 0, locked: 0 }, approveBlocked: { toFix: ['2'], held: ['4'] } })
    const alert = screen.getByTestId('complete-approve-blocked')
    expect(alert).toHaveTextContent('The step was not completed.')
    expect(alert).toHaveTextContent('Segment 2 could not be approved because of a QA error or a change made meanwhile. Fix it, then try again.')
    expect(alert).toHaveTextContent('Segment 4 is being edited by someone else. Try again when it is free.')
  })

  it('names only the held segments when nothing else blocked', () => {
    renderDialog({ unapproved: { drafts: 2, untranslated: 0, locked: 0 }, approveBlocked: { toFix: [], held: ['4', '6'] } })
    const alert = screen.getByTestId('complete-approve-blocked')
    expect(alert).toHaveTextContent('The step was not completed. Segments 4, 6 are being edited by someone else. Try again when they are free.')
    expect(alert).not.toHaveTextContent('QA error')
  })

  it('has no Cancel button: the ✕ closes it', () => {
    renderDialog({ unapproved: { drafts: 1, untranslated: 0, locked: 0 } })
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull()
  })

  // A failed request keeps the dialog open with the comment; Escape while the
  // request runs must not close it first.
  it('ignores Escape while completing', async () => {
    const props = renderDialog({ pending: true })
    commentBox()!.focus()
    await userEvent.keyboard('{Escape}')
    expect(props.onOpenChange).not.toHaveBeenCalledWith(false, expect.anything())
    expect(props.onOpenChange).not.toHaveBeenCalledWith(false)
  })

  it('closes on Escape when idle', async () => {
    const props = renderDialog()
    commentBox()!.focus()
    await userEvent.keyboard('{Escape}')
    expect(props.onOpenChange).toHaveBeenCalledWith(false, expect.anything())
  })

  it("hands a vendor linguist's task in, without the final step's automations", async () => {
    const props = renderDialog({ isFinalStep: true, vendor: { manager: false, clientName: 'Client Org' } })
    expect(screen.getByTestId('complete-hand-in-note')).toHaveTextContent('deliver it to Client Org')
    expect(screen.queryByTestId('complete-delivery')).toBeNull()
    expect(screen.queryByText('Completing this final step will:')).toBeNull()
    await userEvent.click(screen.getByTestId('complete-confirm'))
    expect(props.onConfirm).toHaveBeenCalledWith('', true, false)
  })

  it("lets a vendor's manager deliver now or mark the task ready to deliver", async () => {
    const props = renderDialog({ isFinalStep: true, vendor: { manager: true, clientName: 'Client Org' } })
    // Delivering is the default, and it runs the final step's automations.
    expect(screen.getByText('Completing this final step will:')).toBeInTheDocument()
    await userEvent.click(screen.getByTestId('complete-delivery-hand_in'))
    expect(screen.queryByText('Completing this final step will:')).toBeNull()
    await userEvent.click(screen.getByTestId('complete-confirm'))
    expect(props.onConfirm).toHaveBeenLastCalledWith('', true, false)

    await userEvent.click(screen.getByTestId('complete-delivery-deliver'))
    await userEvent.click(screen.getByTestId('complete-confirm'))
    expect(props.onConfirm).toHaveBeenLastCalledWith('', false, false)
  })

  it("only delivers a task its linguist already handed in, and says Deliver throughout", async () => {
    const props = renderDialog({
      isFinalStep: true, unapproved: { drafts: 2, untranslated: 0, locked: 0 },
      vendor: { manager: true, clientName: 'Client Org', handedIn: true },
    })
    expect(screen.queryByTestId('complete-delivery')).toBeNull()
    expect(screen.getByRole('heading', { name: 'Deliver "Translation"' })).toBeInTheDocument()
    expect(screen.queryByText(/sends this task/)).toBeNull()
    expect(screen.getByText('Completing this final step will:')).toBeInTheDocument()
    expect(screen.getByTestId('complete-confirm')).toHaveTextContent(/^Deliver$/)
    expect(screen.getByTestId('complete-approve-all')).toHaveTextContent('Approve all and deliver')
    expect(screen.getByTestId('complete-approve-all')).toHaveClass('bg-blue-600')
    await userEvent.click(screen.getByTestId('complete-confirm'))
    expect(props.onConfirm).toHaveBeenCalledWith('', false, false)
  })

  it("fills a delivery's comment with the linguist's hand-in comment as a draft, and sends what is left in the box", async () => {
    const props = renderDialog({
      vendor: { manager: true, clientName: 'Client Org', handedIn: true, handInNote: 'Internal: ask Vera first' },
    })
    const box = screen.getByLabelText(/Comment for Client Org/)
    expect(box).toHaveValue('Internal: ask Vera first')
    expect(screen.getByTestId('complete-comment-hint')).toHaveTextContent("your linguist's comment")
    await userEvent.clear(box)
    await userEvent.click(screen.getByTestId('complete-confirm'))
    expect(props.onConfirm).toHaveBeenCalledWith('', false, false)
  })

  it('starts a delivery with an empty comment when the linguist wrote none', () => {
    renderDialog({ vendor: { manager: true, clientName: 'Client Org', handedIn: true } })
    expect(screen.getByLabelText(/Comment for Client Org/)).toHaveValue('')
    expect(screen.queryByTestId('complete-comment-hint')).toBeNull()
  })

  it("tells a vendor's linguist that the comment stays in their organization", async () => {
    const props = renderDialog({ vendor: { manager: false, clientName: 'Client Org' } })
    expect(commentBox()).toBeNull()
    expect(screen.getByTestId('complete-comment-hint')).toHaveTextContent('not Client Org')
    await userEvent.type(screen.getByLabelText(/Comment for your organization/), 'Ask Vera first')
    await userEvent.click(screen.getByTestId('complete-confirm'))
    expect(props.onConfirm).toHaveBeenCalledWith('Ask Vera first', true, false)
  })

  it("names the reader as a vendor's manager switches between delivering and handing in", async () => {
    renderDialog({ vendor: { manager: true, clientName: 'Client Org' } })
    expect(screen.getByLabelText(/Comment for Client Org/)).toBeInTheDocument()
    await userEvent.click(screen.getByTestId('complete-delivery-hand_in'))
    expect(screen.getByLabelText(/Comment for your organization/)).toBeInTheDocument()
  })

  it("offers to share the job's internal comment threads on a vendor's delivery, and sends the choice", async () => {
    internalThreads.mockResolvedValue([{ job_id: 9, open_threads: 1 }])
    const onConfirm = vi.fn()
    renderAtRoute(
      <CompleteStepDialog
        open onOpenChange={vi.fn()} stepName="Translation" isFinalStep={false} approvedCount={3}
        unapproved={{ drafts: 0, untranslated: 0, locked: 0 }} canApproveAll approveBlocked={null} pending={false}
        vendor={{ manager: true, clientName: 'Client Org', handedIn: true }} jobId={9}
        onConfirm={onConfirm} onApproveAll={vi.fn()}
      />,
      { url: '/', path: '/' },
    )
    const share = await screen.findByLabelText(/Share 1 internal comment thread with Client Org/)
    expect(internalThreads).toHaveBeenCalledWith([9])
    expect(share).not.toBeChecked()
    await userEvent.click(share)
    await userEvent.click(screen.getByTestId('complete-confirm'))
    expect(onConfirm).toHaveBeenCalledWith('', false, true)
  })
})
