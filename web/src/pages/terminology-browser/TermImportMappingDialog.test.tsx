import { describe, expect, it, vi } from 'vitest'
import { useState } from 'react'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)
vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return {
    ...actual,
    listLanguages: vi.fn().mockResolvedValue([
      { code: 'en-us', name: 'English (US)' }, { code: 'es-mx', name: 'Spanish (Mexico)' }, { code: 'pt-br', name: 'Portuguese (Brazil)' },
    ]),
  }
})
import type { TermSheetPreview } from '@/api/terminology'
import { TermImportMappingDialog } from './TermImportMappingDialog'

const preview: TermSheetPreview = {
  format: 'xlsx',
  recognized: false,
  sheets: [
    {
      name: 'Glossary',
      columns: [{ letter: 'A', title: 'English' }, { letter: 'B', title: 'Definition' }, { letter: 'C', title: 'Brazil' }],
      rows: [['English', 'Definition', 'Brazil'], ['doorbell', 'A button at the door', 'campainha'], ['camera', '', 'câmera']],
      more_columns: false,
      suggested: {
        sheet: 'Glossary', header_row: true, columns: [
          { column: 'A', field: 'source_term', language: 'en-us' },
          { column: 'B', field: 'definition' },
        ],
      },
    },
    {
      name: 'Old terms',
      columns: [{ letter: 'A', title: 'bell' }, { letter: 'B', title: 'timbre' }],
      rows: [['bell', 'timbre']],
      more_columns: false,
      suggested: { sheet: 'Old terms', header_row: false, columns: [] },
    },
  ],
}

function renderDialog(importing = false) {
  const onImport = vi.fn()
  const onCancel = vi.fn()
  function Harness() {
    const [qc] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }))
    return (
      <QueryClientProvider client={qc}>
        <TermImportMappingDialog open fileName="glossary.xlsx" preview={preview} sourceLanguage="en-us"
          importing={importing} onImport={onImport} onCancel={onCancel} />
      </QueryClientProvider>
    )
  }
  render(<Harness />)
  return { onImport, onCancel }
}

describe('TermImportMappingDialog', () => {
  it('starts from the suggestion and shows each column with its heading and first value', () => {
    renderDialog()
    expect(screen.getByTestId('term-import-field-A')).toHaveValue('source_term')
    expect(screen.getByTestId('term-import-field-B')).toHaveValue('definition')
    expect(screen.getByTestId('term-import-field-C')).toHaveValue('ignore')
    const row = within(screen.getByTestId('term-import-column-C'))
    expect(row.getByText('Brazil')).toBeInTheDocument()
    expect(row.getByText('campainha')).toBeInTheDocument()
    // The choices read as labels, never as the stored values.
    expect(within(screen.getByTestId('term-import-field-A')).getByRole('option', { name: 'Source term' })).toBeInTheDocument()
    // The header row is not a data row of the preview.
    expect(screen.getByRole('table')).toHaveTextContent('A · English')
    expect(screen.getAllByRole('row')).toHaveLength(3)
  })

  it('blocks Import with the reason until a target term has its language', async () => {
    const user = userEvent.setup()
    const { onImport } = renderDialog()
    expect(screen.getByTestId('term-import-problem')).toHaveTextContent('Choose at least one column that holds a target term.')
    await user.click(screen.getByTestId('term-import-submit'))
    expect(onImport).not.toHaveBeenCalled()

    await user.selectOptions(screen.getByTestId('term-import-field-C'), 'target_term')
    expect(screen.getByTestId('term-import-problem')).toHaveTextContent('Choose the language of column C.')

    await user.selectOptions(await screen.findByTestId('term-import-language-C'), 'pt-br')
    expect(screen.queryByTestId('term-import-problem')).toBeNull()
    await user.type(screen.getByTestId('term-import-separator'), ';')
    // The button is a new element once it has no disabled reason.
    await user.click(screen.getByTestId('term-import-submit'))
    expect(onImport).toHaveBeenCalledWith({
      sheet: 'Glossary',
      header_row: true,
      term_separator: ';',
      columns: [
        { column: 'A', field: 'source_term', language: 'en-us' },
        { column: 'B', field: 'definition' },
        { column: 'C', field: 'target_term', language: 'pt-br' },
      ],
    })
  })

  it('shows the first row as data once it is not a header', async () => {
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByTestId('term-import-header-row'))
    expect(screen.getAllByRole('row')).toHaveLength(4)
    expect(within(screen.getByTestId('term-import-column-A')).getByText('Column A')).toBeInTheDocument()
    expect(screen.getByRole('table')).not.toHaveTextContent('A · English')
  })

  it('starts another sheet from its own suggestion', async () => {
    const user = userEvent.setup()
    const { onImport } = renderDialog()
    await user.selectOptions(screen.getByTestId('term-import-sheet'), 'Old terms')
    expect(screen.queryByTestId('term-import-column-C')).toBeNull()
    expect(screen.getByTestId('term-import-header-row')).not.toBeChecked()
    expect(screen.getByTestId('term-import-field-A')).toHaveValue('ignore')

    await user.selectOptions(screen.getByTestId('term-import-field-A'), 'source_term')
    await user.selectOptions(screen.getByTestId('term-import-field-B'), 'target_term')
    await user.selectOptions(await screen.findByTestId('term-import-language-B'), 'es-mx')
    await user.click(screen.getByTestId('term-import-submit'))
    expect(onImport).toHaveBeenCalledWith({
      sheet: 'Old terms',
      header_row: false,
      columns: [
        { column: 'A', field: 'source_term', language: 'en-us' },
        { column: 'B', field: 'target_term', language: 'es-mx' },
      ],
    })
  })

  it('cannot be cancelled or changed while the import runs', () => {
    renderDialog(true)
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled()
    expect(screen.getByTestId('term-import-field-A')).toBeDisabled()
    expect(screen.getByTestId('term-import-header-row')).toBeDisabled()
  })
})
