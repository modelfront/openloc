import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, it, expect } from 'vitest'
import { chatStarter, FEEDBACK_PROMPT, LINGUIST_STARTER, SETUP_STARTER, VENDOR_STARTER, WORK_STARTER } from './chat-starters'

describe('chatStarter', () => {
  it('a manager with no projects gets the setup question', () => {
    expect(chatStarter('project_manager', false)).toBe(SETUP_STARTER)
  })

  it('a manager with projects gets the work question', () => {
    expect(chatStarter('owner', true)).toBe(WORK_STARTER)
  })

  it('a linguist gets the task question, whatever the projects', () => {
    expect(chatStarter('linguist', undefined)).toBe(LINGUIST_STARTER)
    expect(chatStarter('linguist', false)).toBe(LINGUIST_STARTER)
  })

  it('offers nothing while the project check is loading', () => {
    expect(chatStarter('admin', undefined)).toBeUndefined()
  })

  // A vendor org has no projects of its own: its managers get its queue, its
  // linguists their tasks, with no project check to wait for.
  it('in a vendor org, a manager gets the queue question and a linguist the task question', () => {
    expect(chatStarter('admin', undefined, true)).toBe(VENDOR_STARTER)
    expect(chatStarter('project_manager', undefined, true)).toBe(VENDOR_STARTER)
    expect(chatStarter('linguist', undefined, true)).toBe(LINGUIST_STARTER)
  })
})

// The words the server knows as the start of feedback, pinned on its side by
// TestFeedbackPromptStartsALightReport.
describe('FEEDBACK_PROMPT', () => {
  it('is the words the assistant takes as feedback to draft', () => {
    const shared: { prompt: string } = JSON.parse(
      readFileSync(join(__dirname, '../../../../internal/chat/testdata/feedback_prompt.json'), 'utf8'),
    )
    expect(FEEDBACK_PROMPT).toBe(shared.prompt)
  })
})
