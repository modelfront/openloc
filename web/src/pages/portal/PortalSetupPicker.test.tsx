import { describe, it, expect } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { PortalSetup } from '@/api'
import { PortalSetupPicker } from './PortalSetupPicker'

const setup: PortalSetup = {
  id: 1, name: 'General', is_default: true, kind: 'ai', automated: true, text: true,
  source_language: 'en', target_languages: ['de', 'fr', 'es'],
  engines: [{ provider: 'deepl', name: 'DeepL' }],
}

describe('PortalSetupPicker', () => {
  it('shows the engine logos and the language count, closed and in the list', async () => {
    render(<PortalSetupPicker setups={[setup]} value="1" onChange={() => {}} />)
    const trigger = screen.getByTestId('portal-setup')
    expect(trigger).toHaveTextContent('General')
    expect(trigger).toHaveTextContent('3 languages')
    expect(within(trigger).getByRole('img', { name: 'DeepL' })).toBeInTheDocument()
    await userEvent.click(trigger)
    const facts = screen.getByTestId('portal-setup-facts-1')
    expect(facts).toHaveTextContent('3 languages')
    expect(within(facts).getByRole('img', { name: 'DeepL' })).toBeInTheDocument()
  })
  it('marks who translates: the engine logos stand for the AI, the icons for a person or for AI with none known', async () => {
    const setups: PortalSetup[] = [
      setup,
      { ...setup, id: 2, name: 'Legal', kind: 'human', automated: false, text: false, engines: [] },
      { ...setup, id: 3, name: 'Marketing', kind: 'human', automated: true, text: false },
      { ...setup, id: 4, name: 'Unknown AI', engines: [] },
      { ...setup, id: 5, name: 'Unknown mix', kind: 'human', automated: true, text: false, engines: [] },
    ]
    render(<PortalSetupPicker setups={setups} value="3" onChange={() => {}} />)
    const trigger = screen.getByTestId('portal-setup')
    // Logos for the AI part, the Human icon for the person.
    expect(within(trigger).getByLabelText('Human')).toBeInTheDocument()
    expect(within(trigger).queryByLabelText('AI and human')).toBeNull()
    await userEvent.click(trigger)
    const option = (name: RegExp) => screen.getByRole('option', { name })
    expect(within(option(/General/)).queryByLabelText('AI')).toBeNull()
    expect(within(option(/General/)).getByRole('img', { name: 'DeepL' })).toBeInTheDocument()
    expect(within(option(/Legal/)).getByLabelText('Human')).toBeInTheDocument()
    expect(within(option(/Unknown AI/)).getByLabelText('AI')).toBeInTheDocument()
    expect(within(option(/Unknown mix/)).getByLabelText('AI and human')).toBeInTheDocument()
  })

  it('shows no engine logos on a setup only people work on', async () => {
    render(<PortalSetupPicker setups={[{ ...setup, id: 6, name: 'People', kind: 'human', automated: false, text: false }]} value="6" onChange={() => {}} />)
    expect(within(screen.getByTestId('portal-setup')).queryByRole('img')).toBeNull()
  })
})
