import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { XLSXInspection } from '@/api'
import { XLSXLayoutDialog } from './XLSXLayoutDialog'

const inspection: XLSXInspection = {
  bilingual: false,
  sheets: [
    { name: 'Products', columns: [{ letter: 'A', title: 'ID' }, { letter: 'B', title: 'English' }, { letter: 'C', title: 'Note' }] },
    { name: 'Notes', columns: [{ letter: 'A', title: 'Thanks' }] },
  ],
  suggested_layout: {
    sheets: [
      { name: 'Products', header_row: true, columns: ['B'] },
      { name: 'Notes', header_row: false, columns: ['A'] },
    ],
  },
}

function renderDialog() {
  const onSubmit = vi.fn()
  render(
    <XLSXLayoutDialog
      open
      onCancel={vi.fn()}
      fileName="catalog.xlsx"
      inspection={inspection}
      initial={inspection.suggested_layout!}
      submitLabel="Upload"
      onSubmit={onSubmit}
    />,
  )
  return { onSubmit }
}

describe('XLSXLayoutDialog', () => {
  it('starts with every sheet collapsed, its choice as a summary', () => {
    renderDialog()
    expect(screen.getByTestId('xlsx-sheet-Products-toggle')).toHaveTextContent('Column B')
    expect(screen.getByTestId('xlsx-sheet-Products-toggle')).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByTestId('xlsx-sheet-Products-columns')).toBeNull()
    // How the columns work is a tooltip by the title, closed until asked for.
    expect(screen.getByLabelText('About Excel columns')).toBeInTheDocument()
    expect(screen.queryByText(/Choose the columns to translate on each sheet/)).toBeNull()
    // No preview table.
    expect(screen.queryByRole('table')).toBeNull()
  })

  it('labels each column with its row 1 text', async () => {
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByTestId('xlsx-sheet-Products-toggle'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-columns'))
    expect(screen.getByTestId('xlsx-sheet-Products-columns-option-A')).toHaveTextContent('A (ID)')
    expect(screen.getByTestId('xlsx-sheet-Products-columns-option-C')).toHaveTextContent('C (Note)')
  })

  it('submits several columns of one sheet and the whole of another', async () => {
    const user = userEvent.setup()
    const { onSubmit } = renderDialog()

    await user.click(screen.getByTestId('xlsx-sheet-Products-toggle'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-columns'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-columns-option-C'))
    await user.keyboard('{Escape}')
    expect(screen.getByTestId('xlsx-sheet-Products-toggle')).toHaveTextContent('Columns B, C')

    // No column left: the whole sheet.
    await user.click(screen.getByTestId('xlsx-sheet-Notes-toggle'))
    await user.click(screen.getByTestId('xlsx-sheet-Notes-columns'))
    await user.click(screen.getByTestId('xlsx-sheet-Notes-columns-option-A'))
    await user.keyboard('{Escape}')
    expect(screen.getByTestId('xlsx-sheet-Notes-toggle')).toHaveTextContent('Whole sheet')

    await user.click(screen.getByTestId('xlsx-layout-submit'))
    expect(onSubmit).toHaveBeenCalledWith({
      sheets: [
        { name: 'Products', header_row: true, columns: ['B', 'C'] },
        { name: 'Notes', header_row: false },
      ],
    })
  })

  it('selects every column at once, and clears them back to the whole sheet', async () => {
    const user = userEvent.setup()
    const { onSubmit } = renderDialog()

    await user.click(screen.getByTestId('xlsx-sheet-Products-toggle'))
    const link = screen.getByTestId('xlsx-sheet-Products-select-all')
    expect(link).toHaveTextContent('Select all')
    await user.click(link)
    expect(screen.getByTestId('xlsx-sheet-Products-toggle')).toHaveTextContent('All columns')
    expect(link).toHaveTextContent('Clear')

    await user.click(screen.getByTestId('xlsx-layout-submit'))
    expect(onSubmit.mock.calls[0][0].sheets[0]).toEqual({ name: 'Products', header_row: true, columns: ['A', 'B', 'C'] })

    await user.click(link)
    expect(screen.getByTestId('xlsx-sheet-Products-toggle')).toHaveTextContent('Whole sheet')
    expect(link).toHaveTextContent('Select all')
  })

  // The context column is never translated: the columns field does not offer
  // it, and Select all leaves it out, so the two choices cannot clash.
  it('keeps the context column out of the columns to translate', async () => {
    const user = userEvent.setup()
    const { onSubmit } = renderDialog()

    await user.click(screen.getByTestId('xlsx-sheet-Products-toggle'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-context-column'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-context-column-option-C'))
    expect(screen.getByTestId('xlsx-sheet-Products-toggle')).toHaveTextContent('Column B · context in C')

    await user.click(screen.getByTestId('xlsx-sheet-Products-columns'))
    expect(screen.getByTestId('xlsx-sheet-Products-columns-option-A')).toBeInTheDocument()
    expect(screen.queryByTestId('xlsx-sheet-Products-columns-option-C')).toBeNull()
    await user.keyboard('{Escape}')
    await user.click(screen.getByTestId('xlsx-sheet-Products-select-all'))
    expect(screen.getByTestId('xlsx-sheet-Products-toggle')).toHaveTextContent('All columns · context in C')
    expect(screen.getByTestId('xlsx-sheet-Products-context-column')).toHaveTextContent('C (Note)')

    await user.click(screen.getByTestId('xlsx-layout-submit'))
    expect(onSubmit.mock.calls[0][0].sheets[0]).toEqual({ name: 'Products', header_row: true, columns: ['A', 'B'], context_column: 'C' })
  })

  // A stored context column the workbook's inspection does not list (an
  // empty column, say) still shows as the field's value.
  it('shows a stored context column the sheet does not list', async () => {
    const user = userEvent.setup()
    render(
      <XLSXLayoutDialog
        open
        onCancel={vi.fn()}
        fileName="catalog.xlsx"
        inspection={inspection}
        initial={{ sheets: [{ name: 'Products', header_row: true, columns: ['B'], context_column: 'F' }] }}
        submitLabel="Upload"
        onSubmit={vi.fn()}
      />,
    )
    await user.click(screen.getByTestId('xlsx-sheet-Products-toggle'))
    expect(screen.getByTestId('xlsx-sheet-Products-context-column')).toHaveTextContent('F')
  })

  // The character limit column is never translated: the columns field and
  // the context column do not offer it, and Select all leaves it out.
  it('keeps the character limit column out of the columns to translate', async () => {
    const user = userEvent.setup()
    const { onSubmit } = renderDialog()

    await user.click(screen.getByTestId('xlsx-sheet-Products-toggle'))
    expect(screen.getByLabelText('Character limit column on sheet Products')).toBe(screen.getByTestId('xlsx-sheet-Products-limit-column'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-limit-column'))
    // A column to translate is not on offer.
    expect(screen.queryByTestId('xlsx-sheet-Products-limit-column-option-B')).toBeNull()
    await user.click(screen.getByTestId('xlsx-sheet-Products-limit-column-option-C'))
    expect(screen.getByTestId('xlsx-sheet-Products-toggle')).toHaveTextContent('Column B · limit in C')

    await user.click(screen.getByTestId('xlsx-sheet-Products-columns'))
    expect(screen.getByTestId('xlsx-sheet-Products-columns-option-A')).toBeInTheDocument()
    expect(screen.queryByTestId('xlsx-sheet-Products-columns-option-C')).toBeNull()
    await user.keyboard('{Escape}')
    await user.click(screen.getByTestId('xlsx-sheet-Products-context-column'))
    expect(screen.getByTestId('xlsx-sheet-Products-context-column-option-A')).toBeInTheDocument()
    expect(screen.queryByTestId('xlsx-sheet-Products-context-column-option-C')).toBeNull()
    await user.keyboard('{Escape}')
    await user.click(screen.getByTestId('xlsx-sheet-Products-select-all'))
    expect(screen.getByTestId('xlsx-sheet-Products-toggle')).toHaveTextContent('All columns · limit in C')
    expect(screen.getByTestId('xlsx-sheet-Products-limit-column')).toHaveTextContent('C (Note)')

    await user.click(screen.getByTestId('xlsx-layout-submit'))
    expect(onSubmit.mock.calls[0][0].sheets[0]).toEqual({ name: 'Products', header_row: true, columns: ['A', 'B'], limit_column: 'C' })
  })

  it('submits a context column and a character limit column together', async () => {
    const user = userEvent.setup()
    const { onSubmit } = renderDialog()

    await user.click(screen.getByTestId('xlsx-sheet-Products-toggle'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-context-column'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-context-column-option-A'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-limit-column'))
    // The context column is not on offer.
    expect(screen.queryByTestId('xlsx-sheet-Products-limit-column-option-A')).toBeNull()
    await user.click(screen.getByTestId('xlsx-sheet-Products-limit-column-option-C'))
    expect(screen.getByTestId('xlsx-sheet-Products-toggle')).toHaveTextContent('Column B · context in A · limit in C')

    await user.click(screen.getByTestId('xlsx-layout-submit'))
    expect(onSubmit.mock.calls[0][0].sheets[0])
      .toEqual({ name: 'Products', header_row: true, columns: ['B'], context_column: 'A', limit_column: 'C' })
  })

  // The sheet lists only the columns that hold text; a limit column holds
  // numbers, so its letter can be typed.
  it('takes a typed letter as the character limit column', async () => {
    const user = userEvent.setup()
    const { onSubmit } = renderDialog()

    await user.click(screen.getByTestId('xlsx-sheet-Products-toggle'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-limit-column'))
    await user.keyboard('f')
    await user.click(screen.getByTestId('xlsx-sheet-Products-limit-column-action-create-option'))
    expect(screen.getByTestId('xlsx-sheet-Products-toggle')).toHaveTextContent('limit in F')

    await user.click(screen.getByTestId('xlsx-layout-submit'))
    expect(onSubmit.mock.calls[0][0].sheets[0].limit_column).toBe('F')
  })

  // A typed letter that clashes with another column stays in its field, next
  // to the error that names it.
  it('shows a typed limit column that is also translated, with the error', async () => {
    const user = userEvent.setup()
    const { onSubmit } = renderDialog()

    await user.click(screen.getByTestId('xlsx-sheet-Products-toggle'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-limit-column'))
    await user.keyboard('b')
    await user.click(screen.getByTestId('xlsx-sheet-Products-limit-column-action-create-option'))
    expect(screen.getByTestId('xlsx-sheet-Products-limit-column')).toHaveTextContent('B')
    expect(screen.getByTestId('xlsx-layout-problem')).toHaveTextContent('Column B is both translated and the character limit')
    await user.click(screen.getByTestId('xlsx-layout-submit'))
    expect(onSubmit).not.toHaveBeenCalled()
  })

  it('shows one column typed as both context and character limit in both fields', async () => {
    const user = userEvent.setup()
    renderDialog()

    await user.click(screen.getByTestId('xlsx-sheet-Products-toggle'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-context-column'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-context-column-option-A'))
    await user.click(screen.getByTestId('xlsx-sheet-Products-limit-column'))
    await user.keyboard('a')
    await user.click(screen.getByTestId('xlsx-sheet-Products-limit-column-action-create-option'))
    expect(screen.getByTestId('xlsx-sheet-Products-context-column')).toHaveTextContent('A')
    expect(screen.getByTestId('xlsx-sheet-Products-limit-column')).toHaveTextContent('A')
    expect(screen.getByTestId('xlsx-layout-problem')).toHaveTextContent('Column A is both context and the character limit')
  })

  // A stored character limit column the workbook's inspection does not list
  // (a column of numbers, say) still shows as the field's value.
  it('shows a stored character limit column the sheet does not list', async () => {
    const user = userEvent.setup()
    render(
      <XLSXLayoutDialog
        open
        onCancel={vi.fn()}
        fileName="catalog.xlsx"
        inspection={inspection}
        initial={{ sheets: [{ name: 'Products', header_row: true, columns: ['B'], limit_column: 'F' }] }}
        submitLabel="Upload"
        onSubmit={vi.fn()}
      />,
    )
    await user.click(screen.getByTestId('xlsx-sheet-Products-toggle'))
    expect(screen.getByTestId('xlsx-sheet-Products-limit-column')).toHaveTextContent('F')
  })

  it('offers no Select all for a sheet with one column', async () => {
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByTestId('xlsx-sheet-Notes-toggle'))
    expect(screen.getByTestId('xlsx-sheet-Notes-columns')).toBeInTheDocument()
    expect(screen.queryByTestId('xlsx-sheet-Notes-select-all')).toBeNull()
  })

  it('leaves a sheet out, and holds the submit while no sheet is left', async () => {
    const user = userEvent.setup()
    const { onSubmit } = renderDialog()

    await user.click(screen.getByTestId('xlsx-sheet-Notes-include'))
    expect(screen.getByTestId('xlsx-sheet-Notes-toggle')).toHaveTextContent('Not translated')
    await user.click(screen.getByTestId('xlsx-sheet-Products-include'))
    expect(screen.getByTestId('xlsx-layout-problem')).toHaveTextContent('Choose at least one sheet to translate.')
    await user.click(screen.getByTestId('xlsx-layout-submit'))
    expect(onSubmit).not.toHaveBeenCalled()

    await user.click(screen.getByTestId('xlsx-sheet-Products-include'))
    await user.click(screen.getByTestId('xlsx-layout-submit'))
    expect(onSubmit).toHaveBeenCalledWith({ sheets: [{ name: 'Products', header_row: true, columns: ['B'] }] })
  })
})
