import { describe, it, expect } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { ProviderIcon } from './ProviderIcon'

describe('ProviderIcon for an integration', () => {
  it('shows the puzzle piece for an extension until its icon loads, then the icon', () => {
    const { container } = render(<ProviderIcon provider="ext:acme-qe" />)
    const badge = screen.getByTestId('integration-icon-acme-qe')
    const img = badge.querySelector('img')!
    expect(img).toHaveAttribute('src', '/api/ai/extensions/acme-qe/icon')
    expect(img).toHaveClass('hidden')
    expect(container.querySelector('svg')).not.toBeNull()

    fireEvent.load(img)
    expect(img).not.toHaveClass('hidden')
    expect(container.querySelector('svg')).toBeNull()
  })

  it("asks for the zip's copy when the Store's icon fails, and keeps the puzzle piece when that fails too", () => {
    const { container } = render(<ProviderIcon provider="ext:acme-qe" />)
    const badge = screen.getByTestId('integration-icon-acme-qe')
    fireEvent.error(badge.querySelector('img')!)
    expect(badge.querySelector('img')).toHaveAttribute('src', '/api/ai/extensions/acme-qe/icon?from=zip')
    fireEvent.error(badge.querySelector('img')!)
    expect(badge.querySelector('img')).toHaveAttribute('src', '/api/ai/extensions/acme-qe/icon?from=zip')
    expect(badge.querySelector('img')).toHaveClass('hidden')
    expect(container.querySelector('svg')).not.toBeNull()
    fireEvent.load(badge.querySelector('img')!)
    expect(badge).toHaveAttribute('data-loaded', 'true')
  })

  // A pre-installed provider's logo is its integration's icon too: the app draws none.
  it.each(['deepl', 'google', 'openai', 'claude', 'gemini', 'azure', 'langdock'])('shows the icon of the %s integration', id => {
    render(<ProviderIcon provider={id} />)
    const badge = screen.getByTestId(`integration-icon-${id}`)
    expect(badge.querySelector('img')).toHaveAttribute('src', `/api/ai/extensions/${id}/icon`)
    expect(badge.querySelector('svg')).toBeNull()
    expect(badge).toHaveTextContent(id[0].toUpperCase())
  })
})

describe('ProviderIcon for an AI tool', () => {
  // Copilot is drawn in its own colours on a light badge.
  it('draws the Copilot mark in its colours', () => {
    const { container } = render(<ProviderIcon provider="copilot" />)
    expect(container.firstElementChild).toHaveTextContent('')
    expect(container.querySelectorAll('svg path')).toHaveLength(4)
    expect(container.querySelector('radialGradient stop')).toHaveAttribute('stop-color', '#109df2')
  })

  // Two Copilot badges on one page each keep their own gradients.
  it('gives each Copilot badge its own gradient ids', () => {
    const { container } = render(<><ProviderIcon provider="copilot" /><ProviderIcon provider="copilot" /></>)
    const ids = [...container.querySelectorAll('radialGradient, linearGradient')].map(g => g.id)
    expect(new Set(ids).size).toBe(ids.length)
    for (const path of container.querySelectorAll('path')) {
      const ref = path.getAttribute('fill')!.slice(5, -1)
      expect(container.querySelector(`[id="${ref}"]`)).not.toBeNull()
    }
  })

  it('draws the MCP mark, not a monogram', () => {
    const { container } = render(<ProviderIcon provider="mcp" />)
    expect(container.querySelector('svg path')).not.toBeNull()
    expect(container.firstElementChild).toHaveTextContent('')
  })
})

// "More" on MCP settings is any other AI tool, not a brand: three dots.
describe('ProviderIcon for More', () => {
  it('draws three dots on grey, not a monogram', () => {
    const { container } = render(<ProviderIcon provider="more" />)
    expect(container.querySelector('svg.lucide-ellipsis')).not.toBeNull()
    expect(container.firstElementChild).toHaveTextContent('')
  })
})
