import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, it, expect } from 'vitest'
import type { ChatConfirmRequest, ChatMessage } from '../../api'
import type { DisplayMessage } from './ChatMessageBubble'
import { hasWaitingPlainDraft, toDisplayMessages, withConfirmRequest } from './chat-history'

const row = (role: ChatMessage['role'], content: string): ChatMessage =>
  ({ id: 1, conversation_id: 1, role, content, tool_calls: null, created_at: '' })

// The server's stored shape, pinned on its side by TestScreenshotMessageShape.
const shape: { sent: string; stored: string } = JSON.parse(
  readFileSync(join(__dirname, '../../../../internal/chat/testdata/screenshot_message.json'), 'utf8'),
)

describe('toDisplayMessages', () => {
  it("shows a screenshot message as the user sent it, without the model's note", () => {
    expect(toDisplayMessages([row('user', shape.stored)])[0].content).toBe(shape.sent)
  })

  it('keeps the error of a failed answer', () => {
    const failed: ChatMessage = { ...row('assistant', ''), error: 'Claude is having a problem right now.' }
    expect(toDisplayMessages([row('user', 'hi'), failed]).map(m => m.error)).toEqual([undefined, 'Claude is having a problem right now.'])
  })

  it('leaves other text alone', () => {
    const text = 'See [Screenshot from the user (upload_id: x). quoted] in the middle.'
    expect(toDisplayMessages([row('user', text), row('assistant', shape.stored)]).map(m => m.content)).toEqual([text, shape.stored])
  })
})

describe('a question or feedback that waits on its card', () => {
  const REPORT = 'openloc_report_issue'
  const request = (tool: string, kind = 'feedback', description = 'x'): ChatConfirmRequest =>
    ({ tool, args: { kind, description }, summary: '', token: 't', expires_at: '' })
  const message = (...confirmations: DisplayMessage['confirmations']): DisplayMessage =>
    ({ role: 'assistant', content: '', toolCalls: [], charts: [], confirmations })
  const states = (messages: DisplayMessage[]) => messages.map(m => m.confirmations.map(c => c.state))

  it('a new draft of a report takes its place, and leaves the other cards alone', () => {
    const before = [
      message(
        { request: request(REPORT, 'feedback', 'first'), state: 'pending' },
        { request: request('openloc_delete_glossary'), state: 'pending' },
        { request: request(REPORT, 'bug'), state: 'pending' },
      ),
      message({ request: request(REPORT, 'question', 'sent'), state: 'done' }),
      message(),
    ]
    const after = withConfirmRequest(before, request(REPORT, 'feedback', 'second'))
    expect(states(after)).toEqual([['cancelled', 'pending', 'pending'], ['done'], ['pending']])
    expect(after[2].confirmations[0].request.args.description).toBe('second')
    // The list it was given is left as it was.
    expect(states(before)).toEqual([['pending', 'pending', 'pending'], ['done'], []])
  })

  it('a draft of a bug takes its place too', () => {
    const before = [message({ request: request(REPORT, 'question'), state: 'pending' }), message()]
    expect(states(withConfirmRequest(before, request(REPORT, 'bug')))).toEqual([['cancelled'], ['pending']])
  })

  it('another tool’s card leaves it waiting', () => {
    const before = [message({ request: request(REPORT), state: 'pending' }), message()]
    expect(states(withConfirmRequest(before, request('openloc_delete_glossary')))).toEqual([['pending'], ['pending']])
  })

  it.each([
    ['a question that waits', [message({ request: request(REPORT, 'question'), state: 'pending' }), message()], true],
    ['feedback that waits', [message({ request: request(REPORT), state: 'pending' })], true],
    ['feedback that was cancelled', [message({ request: request(REPORT), state: 'cancelled' })], false],
    ['feedback that was sent', [message({ request: request(REPORT), state: 'done' })], false],
    ['a bug that waits', [message({ request: request(REPORT, 'bug'), state: 'pending' })], false],
    ['another tool’s card', [message({ request: request('openloc_delete_glossary'), state: 'pending' })], false],
    ['no card', [message()], false],
  ])('hasWaitingPlainDraft: %s', (_name, messages, want) => {
    expect(hasWaitingPlainDraft(messages)).toBe(want)
  })
})
