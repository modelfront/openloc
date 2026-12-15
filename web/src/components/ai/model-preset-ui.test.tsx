import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import { ModelSettingsPanel } from './model-preset-ui'
import type { AIModelParam } from '../../api'

// An unset limit shows the value it falls back to, so the author sees the
// batch size in use without opening a tooltip. The bare number keeps a large
// default (12000) readable in the narrow box.
describe('ModelSettingsPanel', () => {
  it('shows a parameter\'s known default as the placeholder', () => {
    const params: AIModelParam[] = [
      { key: 'batch_segments', label: 'Segments per request', type: 'integer', default: 10, description: '' },
      { key: 'batch_chars', label: 'Characters per request', type: 'integer', default: 12000, description: '' },
      { key: 'max_tokens', label: 'Max output tokens', type: 'integer', description: '' },
    ]
    render(<ModelSettingsPanel params={params} value={{}} onChange={() => {}} />)
    expect(screen.getByPlaceholderText('10')).toBeInTheDocument()
    expect(screen.getByPlaceholderText('12000')).toBeInTheDocument()
    expect(screen.getByPlaceholderText('Default')).toBeInTheDocument()
  })
})
