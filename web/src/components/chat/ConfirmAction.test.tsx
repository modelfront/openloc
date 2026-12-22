// The confirm card for the assistant's issue report: it opens the real report
// form filled in, and the form, not the card, sends the report. A question or
// feedback shows its whole text, and the card's own Send sends it.
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'

vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return {
    ...actual,
    createIssue: vi.fn(), getAppConfig: vi.fn(), listChatModels: vi.fn(),
    confirmChatAction: vi.fn(), recordChatIssueReported: vi.fn(),
  }
})

import { confirmChatAction, createIssue, getAppConfig, listChatModels, recordChatIssueReported, type ChatConfirmRequest, type ChatModelInfo, type ReportedIssue } from '@/api'
import { ApiError } from '@/api/request'
import { queryKeys } from '@/lib/query-keys'
import { clearActionTrail, recordTrail } from '@/lib/action-trail'
import { toast } from 'sonner'
import { ConfirmAction, type ConfirmState } from './ConfirmAction'

const REPORT: ChatConfirmRequest = {
  tool: 'openloc_report_issue',
  args: {
    kind: 'bug', severity: 'critical', priority: 'high', areas: ['qa', 'billing'], title: 'Export does nothing',
    description: 'I click Export and nothing happens.', page: '/projects/1',
  },
  summary: 'Send “Export does nothing” to the support team.',
  token: 'tok', expires_at: '',
}

let qc: QueryClient
function renderCard(request = REPORT, onStateChange = vi.fn<(s: ConfirmState) => void>(), waitReason?: string) {
  qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/projects/12']}>
        <ConfirmAction item={{ request, state: 'pending' }} waitReason={waitReason} getConversationId={() => 7} onStateChange={onStateChange} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return onStateChange
}

beforeEach(() => {
  vi.mocked(createIssue).mockReset().mockResolvedValue({ id: 42, title: 'Export does nothing' } as ReportedIssue)
  vi.mocked(recordChatIssueReported).mockReset().mockResolvedValue({ ok: true, message: '' })
  vi.mocked(confirmChatAction).mockReset()
  vi.mocked(listChatModels).mockResolvedValue([])
  vi.mocked(getAppConfig).mockResolvedValue({
    version: 'abc123', app_url: '', docs_url: '', docs_host: false, developer_url: '', developer_host: false,
    playground: false, issues: true, tracker_url: "", issues_team: false, llm_log: false, store_developer_url: "",
  })
})

describe('ConfirmAction for an issue report', () => {
  it('opens the report form filled in; the form sends it, marked as the assistant’s', async () => {
    // A usable key: outside the assistant's report the form would offer it.
    vi.mocked(listChatModels).mockResolvedValue([{ id: 'm', provider: 'claude', selectable: true, default: true } as ChatModelInfo])
    const onStateChange = renderCard()
    await userEvent.click(screen.getByRole('button', { name: 'Review and send' }))

    expect(screen.getByTestId('report-issue-title')).toHaveValue('Export does nothing')
    expect(screen.getByTestId('report-issue-description')).toHaveValue('I click Export and nothing happens.')
    expect(screen.getByRole('radio', { name: /Critical/ })).toBeChecked()
    expect(screen.getByTestId('report-issue-context')).toHaveTextContent('AI assistant')
    await waitFor(() => expect(qc.getQueryState(queryKeys.chat.models)?.status).toBe('success'))
    expect(screen.queryByTestId('report-issue-assistant')).toBeNull()

    await userEvent.click(screen.getByTestId('report-issue-submit'))
    await waitFor(() => expect(createIssue).toHaveBeenCalledTimes(1))
    const sent = vi.mocked(createIssue).mock.calls[0][0]
    // An area the form does not know is dropped.
    expect(sent).toMatchObject({
      kind: 'bug', severity: 'critical', priority: 'high', areas: ['qa'], title: 'Export does nothing',
      context: { path: '/projects/12', via: 'AI assistant' },
    })
    await waitFor(() => expect(onStateChange).toHaveBeenCalledWith('done'))
    expect(recordChatIssueReported).toHaveBeenCalledWith(7, 42)
    expect(confirmChatAction).not.toHaveBeenCalled()
  })

  it.each([
    ['a server error', new ApiError(502, 'Bad gateway')],
    ['a network error', new TypeError('Failed to fetch')],
  ])('retries the conversation note of a sent report after %s', async (_name, failure) => {
    vi.mocked(recordChatIssueReported).mockReset()
      .mockRejectedValueOnce(failure)
      .mockResolvedValueOnce({ ok: true, message: '' })
    renderCard()
    await userEvent.click(screen.getByRole('button', { name: 'Review and send' }))
    await userEvent.click(screen.getByTestId('report-issue-submit'))
    await waitFor(() => expect(recordChatIssueReported).toHaveBeenCalledTimes(2), { timeout: 2000 })
    expect(recordChatIssueReported).toHaveBeenLastCalledWith(7, 42)
  })

  it('does not retry the note when the server refuses it', async () => {
    vi.mocked(recordChatIssueReported).mockReset().mockRejectedValue(new ApiError(404, 'Not found'))
    renderCard()
    await userEvent.click(screen.getByRole('button', { name: 'Review and send' }))
    await userEvent.click(screen.getByTestId('report-issue-submit'))
    await waitFor(() => expect(recordChatIssueReported).toHaveBeenCalledTimes(1))
    await new Promise(resolve => setTimeout(resolve, 500))
    expect(recordChatIssueReported).toHaveBeenCalledTimes(1)
  })

  it('stays pending when the form is closed without sending', async () => {
    const onStateChange = renderCard()
    await userEvent.click(screen.getByRole('button', { name: 'Review and send' }))
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(createIssue).not.toHaveBeenCalled()
    expect(onStateChange).not.toHaveBeenCalled()
    expect(screen.getByRole('button', { name: 'Review and send' })).toBeInTheDocument()
  })

  it('keeps Review for any other tool', () => {
    renderCard({ ...REPORT, tool: 'openloc_delete_custom_palette' })
    expect(screen.getByRole('button', { name: 'Review' })).toBeInTheDocument()
  })
})

const FEEDBACK_TEXT = 'The editor takes ten seconds to open job 34.\n\nI would like it faster.'
const FEEDBACK: ChatConfirmRequest = {
  tool: 'openloc_report_issue',
  args: { kind: 'feedback', areas: ['editor'], title: 'The editor is slow on long files', description: FEEDBACK_TEXT },
  summary: 'Send “The editor is slow on long files” to the support team: Feedback, Editor.',
  token: 'tok', expires_at: '',
}

describe('ConfirmAction for a question or feedback', () => {
  beforeEach(() => clearActionTrail())

  it('shows the whole text and what goes with it, with Send, Edit and Cancel', () => {
    renderCard(FEEDBACK)
    expect(screen.getByTestId('chat-report-text').textContent).toBe(FEEDBACK_TEXT)
    expect(screen.getByText(/The page you are on and your recent actions go with it\./)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'What’s sent (opens in a new tab)' })).toHaveAttribute('href', '/docs/guides/report-an-issue#what-goes-with-your-report')
    for (const name of ['Send', 'Edit', 'Cancel']) {
      expect(screen.getByRole('button', { name })).toBeInTheDocument()
    }
    expect(screen.queryByRole('button', { name: 'Review and send' })).toBeNull()
  })

  it('Send sends it at once as the form would: page, trail, the assistant’s mark, no files, no priority', async () => {
    recordTrail({ kind: 'click', target: 'Open job 34' })
    const success = vi.spyOn(toast, 'success')
    const onStateChange = renderCard({ ...FEEDBACK, args: { ...FEEDBACK.args, priority: 'high', severity: 'major' } })
    await userEvent.click(screen.getByRole('button', { name: 'Send' }))

    await waitFor(() => expect(createIssue).toHaveBeenCalledTimes(1))
    const sent = vi.mocked(createIssue).mock.calls[0][0]
    expect(sent).toMatchObject({
      kind: 'feedback', areas: ['editor'], title: 'The editor is slow on long files', description: FEEDBACK_TEXT,
      context: { path: '/projects/12', project_id: 12, via: 'AI assistant', app_version: 'abc123' },
    })
    expect(sent.trail).toMatchObject([{ kind: 'click', target: 'Open job 34' }])
    expect(sent.files).toBeUndefined()
    expect(sent.priority).toBeUndefined()
    expect(sent.severity).toBeUndefined()
    expect(sent.verification).toBeUndefined()
    await waitFor(() => expect(onStateChange.mock.calls.map(c => c[0])).toEqual(['running', 'done']))
    expect(recordChatIssueReported).toHaveBeenCalledWith(7, 42)
    expect(confirmChatAction).not.toHaveBeenCalled()
    expect(success).toHaveBeenCalledWith('Thanks, the support team reads every feedback.', expect.anything())
    expect(screen.queryByTestId('report-issue-description')).toBeNull()
    success.mockRestore()
  })

  it('a question thanks with the promise of an answer', async () => {
    const success = vi.spyOn(toast, 'success')
    renderCard({ ...FEEDBACK, args: { ...FEEDBACK.args, kind: 'question' } })
    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    await waitFor(() => expect(success).toHaveBeenCalledWith(
      'Thanks, the support team will answer your question. You get a notification when they do.', expect.anything()))
    expect(vi.mocked(createIssue).mock.calls[0][0].kind).toBe('question')
    success.mockRestore()
  })

  it('a refused Send says why and leaves the card to send again', async () => {
    vi.mocked(createIssue).mockReset().mockRejectedValue(new ApiError(429, 'Too many reports. Try again later.'))
    const error = vi.spyOn(toast, 'error')
    const onStateChange = renderCard(FEEDBACK)
    await userEvent.click(screen.getByRole('button', { name: 'Send' }))
    await waitFor(() => expect(onStateChange.mock.calls.map(c => c[0])).toEqual(['running', 'pending']))
    expect(error).toHaveBeenCalledWith('Could not send it: Too many reports. Try again later.')
    expect(recordChatIssueReported).not.toHaveBeenCalled()
    error.mockRestore()
  })

  it('Edit opens the report form filled in, and the form sends it', async () => {
    const onStateChange = renderCard(FEEDBACK)
    await userEvent.click(screen.getByRole('button', { name: 'Edit' }))
    expect(screen.getByTestId('report-issue-description')).toHaveValue(FEEDBACK_TEXT)
    expect(screen.getByRole('radio', { name: /Feedback/ })).toBeChecked()
    expect(screen.queryByTestId('report-issue-title')).toBeNull()
    expect(createIssue).not.toHaveBeenCalled()

    await userEvent.type(screen.getByTestId('report-issue-description'), ' Thank you.')
    await userEvent.click(screen.getByTestId('report-issue-submit'))
    await waitFor(() => expect(createIssue).toHaveBeenCalledTimes(1))
    expect(vi.mocked(createIssue).mock.calls[0][0]).toMatchObject({
      kind: 'feedback', areas: ['editor'], description: `${FEEDBACK_TEXT} Thank you.`, context: { via: 'AI assistant' },
    })
    await waitFor(() => expect(onStateChange).toHaveBeenCalledWith('done'))
    expect(recordChatIssueReported).toHaveBeenCalledWith(7, 42)
  })

  it('Send and Edit wait while the answer that brought the card still streams; Cancel does not', async () => {
    const onStateChange = renderCard(FEEDBACK, undefined, 'Wait for the answer to finish.')
    const send = screen.getByRole('button', { name: 'Send' })
    const edit = screen.getByRole('button', { name: 'Edit' })
    expect(send).toHaveAttribute('aria-disabled', 'true')
    expect(edit).toHaveAttribute('aria-disabled', 'true')
    await userEvent.click(send)
    await userEvent.click(edit)
    expect(createIssue).not.toHaveBeenCalled()
    expect(screen.queryByTestId('report-issue-description')).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(onStateChange.mock.calls).toEqual([['cancelled']])
  })

  it('Cancel sends nothing', async () => {
    const onStateChange = renderCard(FEEDBACK)
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(onStateChange).toHaveBeenCalledWith('cancelled')
    expect(createIssue).not.toHaveBeenCalled()
  })

  it('says Sending and Sent while and after it goes', () => {
    const card = (state: ConfirmState) => {
      const { unmount } = render(
        <QueryClientProvider client={new QueryClient()}>
          <MemoryRouter>
            <ConfirmAction item={{ request: FEEDBACK, state }} getConversationId={() => 7} onStateChange={vi.fn()} />
          </MemoryRouter>
        </QueryClientProvider>,
      )
      const text = screen.getByTestId('chat-confirm').textContent ?? ''
      const buttons = screen.queryAllByRole('button').length
      unmount()
      return { text, buttons }
    }
    expect(card('running')).toMatchObject({ text: expect.stringContaining('Sending'), buttons: 0 })
    expect(card('done')).toMatchObject({ text: expect.stringContaining('Sent'), buttons: 0 })
  })
})
