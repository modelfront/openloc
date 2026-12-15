import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import { TooltipProvider } from '@/components/ui/tooltip'
import { formatDate, formatDateTime } from '@/lib/datetime-format'
import { expectTooltip } from '@/test/tooltip'
import { TMEntryStampCell } from './TMEntryStampCell'

const at = '2026-10-12T14:32:00Z'

const renderCell = (by?: string, when: string | undefined = at) =>
  render(<TooltipProvider><TMEntryStampCell at={when} by={by} testId="cell" /></TooltipProvider>)

describe('TMEntryStampCell', () => {
  it('shows the name over the date, and the full label and time on hover', async () => {
    renderCell('Anna Miller <anna@example.com>')
    const cell = screen.getByTestId('cell')
    expect(cell).toHaveTextContent(`Anna Miller${formatDate(at)}`)
    expect(cell).not.toHaveTextContent('anna@example.com')
    await expectTooltip(cell, `${formatDateTime(at)} · Anna Miller <anna@example.com>`)
  })

  it('keeps a file label with no email as it is', () => {
    renderCell('translator01')
    expect(screen.getByTestId('cell')).toHaveTextContent(`translator01${formatDate(at)}`)
  })

  it('shows the date alone when no person is recorded', () => {
    renderCell('')
    expect(screen.getByTestId('cell')).toHaveTextContent(new RegExp(`^${formatDate(at)}$`))
  })

  it('shows a dash with no date', () => {
    renderCell('x', '')
    expect(screen.queryByTestId('cell')).toBeNull()
    expect(screen.getByText('—')).toBeInTheDocument()
  })
})
