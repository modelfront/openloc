import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, cleanup } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { FileText, Upload } from 'lucide-react'

import { OptionsMenu, type MenuOption } from './options-menu'
import { menuItem } from '@/test/menu'

const options: MenuOption<'a' | 'b'>[] = [
  { id: 'a', label: 'Option A', hint: 'First', icon: FileText, testId: 'opt-a' },
  { id: 'b', label: 'Option B', icon: FileText, separated: true, testId: 'opt-b' },
]

afterEach(cleanup)

describe('OptionsMenu', () => {
  it('shows its label between its icon and a down arrow, and opens its options', async () => {
    const onSelect = vi.fn()
    render(<OptionsMenu icon={Upload} label="Import" options={options} onSelect={onSelect} testId="menu" />)
    const button = screen.getByTestId('menu')
    expect(button).toHaveTextContent(/^Import$/)
    expect(button.querySelector('[data-icon="inline-start"] svg')).not.toBeNull()
    expect(button.querySelector('[data-icon="inline-end"] svg.lucide-chevron-down')).not.toBeNull()

    await userEvent.click(button)
    await userEvent.click(await menuItem('opt-b'))
    expect(onSelect).toHaveBeenCalledWith('b')
  })

  it('draws a line above a separated option only', async () => {
    render(<OptionsMenu icon={Upload} label="Import" options={options} onSelect={() => {}} testId="menu" />)
    await userEvent.click(screen.getByTestId('menu'))
    const b = await menuItem('opt-b')
    expect(b.previousElementSibling).toHaveAttribute('role', 'separator')
    expect((await menuItem('opt-a')).previousElementSibling).toBeNull()
  })

  it('has no arrow as an icon-only button, and takes the label as its name', () => {
    render(<OptionsMenu icon={Upload} label="Import" options={options} onSelect={() => {}} iconOnly testId="menu" />)
    const button = screen.getByTestId('menu')
    expect(button).toHaveAccessibleName('Import')
    expect(button.querySelector('svg.lucide-chevron-down')).toBeNull()
    expect(button).not.toHaveTextContent('Import')
  })

  it('marks its button for the page guide', () => {
    render(<OptionsMenu icon={Upload} label="Import" options={options} onSelect={() => {}} guide="tm.import" testId="menu" />)
    expect(screen.getByTestId('menu')).toHaveAttribute('data-guide', 'tm.import')
  })
})
