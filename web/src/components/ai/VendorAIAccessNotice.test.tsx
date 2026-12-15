// Pins what a vendor org is told on AI settings when its client switched AI
// channels off: one line per thing that does not work, and nothing at all
// while everything is on or in a client org.
import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import type { VendorAIAccess } from '@/api'
import { VendorAIAccessNotice } from './VendorAIAccessNotice'

const ALL_ON: VendorAIAccess = { mcp: true, assistant: true, edits: true }

function renderNotice(access: VendorAIAccess | undefined, tenant_kind = 'vendor') {
  return render(<VendorAIAccessNotice me={{ tenant_kind, vendor_ai_access: access }} />)
}

describe('VendorAIAccessNotice', () => {
  it('says nothing while every switch is on', () => {
    const { container } = renderNotice(ALL_ON)
    expect(container).toBeEmptyDOMElement()
  })

  it('says nothing in a client org, whatever switches it carries', () => {
    const { container } = renderNotice({ mcp: false, assistant: false, edits: false }, 'client')
    expect(container).toBeEmptyDOMElement()
  })

  it('with MCP off, says AI tools and access keys do not work', () => {
    renderNotice({ ...ALL_ON, mcp: false })
    const notice = screen.getByTestId('vendor-ai-access-notice')
    expect(notice).toHaveTextContent('Your client has limited AI in your organization')
    expect(notice).toHaveTextContent('AI tools over MCP are off, so connecting an AI tool and access keys do not work.')
    expect(notice).not.toHaveTextContent('assistant is off')
  })

  it('with the assistant off, says the assistant keys are not used', () => {
    renderNotice({ ...ALL_ON, assistant: false })
    expect(screen.getByTestId('vendor-ai-access-notice')).toHaveTextContent('The AI assistant is off, so assistant keys are not used.')
  })

  it('with editing off, says AI can only read the client’s jobs', () => {
    renderNotice({ ...ALL_ON, edits: false })
    expect(screen.getByTestId('vendor-ai-access-notice')).toHaveTextContent(
      'AI tools and the assistant can only read the client’s jobs: they cannot edit segments, comment, run QA or complete steps.',
    )
  })

  it('with both channels off, says nothing on the page works and leaves editing out', () => {
    renderNotice({ mcp: false, assistant: false, edits: false })
    const notice = screen.getByTestId('vendor-ai-access-notice')
    expect(notice).toHaveTextContent('AI tools over MCP are off')
    expect(notice).toHaveTextContent('The AI assistant is off')
    expect(notice).not.toHaveTextContent('can only read')
  })
})
