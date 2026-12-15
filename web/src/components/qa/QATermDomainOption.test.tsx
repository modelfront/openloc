import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { QATermDomainOption } from './QATermDomainOption'
import { parseTerminologyConfig } from '@/lib/qa-terminology-config'

describe('QATermDomainOption', () => {
  it('is off when the rule has no config', () => {
    render(<QATermDomainOption config={undefined} onChange={() => {}} />)
    expect(screen.getByTestId('qa-term-domain-option')).not.toBeChecked()
    expect(screen.getByText('Match term domain')).toBeInTheDocument()
  })

  it('reads the stored config in every shape the API sends', () => {
    const json = '{"match_domain":true}'
    for (const config of [{ match_domain: true }, json, btoa(json)]) {
      const { unmount } = render(<QATermDomainOption config={config} onChange={() => {}} />)
      expect(screen.getByTestId('qa-term-domain-option')).toBeChecked()
      unmount()
    }
  })

  it('hands back the whole new config on a click', () => {
    const onChange = vi.fn()
    const { rerender } = render(<QATermDomainOption config={{}} onChange={onChange} />)
    fireEvent.click(screen.getByTestId('qa-term-domain-option'))
    expect(onChange).toHaveBeenLastCalledWith({ match_domain: true })
    rerender(<QATermDomainOption config={{ match_domain: true }} onChange={onChange} />)
    fireEvent.click(screen.getByTestId('qa-term-domain-option'))
    expect(onChange).toHaveBeenLastCalledWith({ match_domain: false })
  })

  it('does not change while disabled', () => {
    render(<QATermDomainOption config={{}} onChange={() => {}} disabled />)
    expect(screen.getByTestId('qa-term-domain-option')).toBeDisabled()
  })
})

describe('parseTerminologyConfig', () => {
  it('only an explicit true turns the option on', () => {
    expect(parseTerminologyConfig(null)).toEqual({ match_domain: false })
    expect(parseTerminologyConfig({ match_domain: 'yes' })).toEqual({ match_domain: false })
    expect(parseTerminologyConfig('garbage')).toEqual({ match_domain: false })
    expect(parseTerminologyConfig({ match_domain: true })).toEqual({ match_domain: true })
  })
})
