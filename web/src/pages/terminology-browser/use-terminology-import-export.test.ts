import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderHook, act } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createElement, type ChangeEvent } from 'react'

vi.mock('sonner', () => ({
  toast: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn(), loading: vi.fn(), dismiss: vi.fn() },
}))
vi.mock('../../api', () => ({
  importTermCSV: vi.fn(),
  importTermTBX: vi.fn(),
  importTermSheet: vi.fn(),
  previewTermImport: vi.fn(),
  exportTermCSV: vi.fn(),
  exportTermTBX: vi.fn(),
}))

import {
  importTermCSV, importTermSheet, importTermTBX, previewTermImport,
  type TermImportResult, type TermSheetMapping, type TermSheetPreview,
} from '../../api'
import { toast } from 'sonner'
import { queryKeys } from '../../lib/query-keys'
import { useTerminologyImportExport } from './use-terminology-import-export'

const BASE = 7

const preview: TermSheetPreview = {
  format: 'xlsx',
  recognized: false,
  sheets: [{
    name: 'Glossary',
    columns: [{ letter: 'A', title: 'English' }, { letter: 'B', title: 'Spanish' }],
    rows: [['English', 'Spanish'], ['car', 'coche']],
    more_columns: false,
    suggested: { sheet: 'Glossary', header_row: true, columns: [] },
  }],
}

const mapping: TermSheetMapping = {
  sheet: 'Glossary',
  header_row: true,
  columns: [{ column: 'A', field: 'source_term', language: 'en' }, { column: 'B', field: 'target_term', language: 'es' }],
}

const settles = (result: TermImportResult) => ({ promise: Promise.resolve(result), abort: vi.fn() })
const fails = (message: string) => ({ promise: Promise.reject(new Error(message)), abort: vi.fn() })

function setup() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const invalidate = vi.spyOn(qc, 'invalidateQueries')
  const { result } = renderHook(() => useTerminologyImportExport(BASE, 'Glossary'), {
    wrapper: ({ children }: { children: React.ReactNode }) => createElement(QueryClientProvider, { client: qc }, children),
  })
  const pick = (name: string) => act(async () => {
    const file = new File(['x'], name)
    await result.current.handleImport({ target: { files: [file], value: name } } as unknown as ChangeEvent<HTMLInputElement>)
  })
  const importWith = () => act(async () => { await result.current.mappingDialog.onImport(mapping) })
  return { result, invalidate, pick, importWith }
}

describe('useTerminologyImportExport, the mapping step', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.mocked(previewTermImport).mockResolvedValue(preview)
  })

  it('opens the mapping step for a workbook and imports nothing yet', async () => {
    const { result, pick } = setup()
    await pick('glossary.xlsx')
    expect(previewTermImport).toHaveBeenCalledWith(BASE, expect.objectContaining({ name: 'glossary.xlsx' }))
    expect(result.current.mappingDialog).toMatchObject({ open: true, fileName: 'glossary.xlsx', preview })
    expect(importTermSheet).not.toHaveBeenCalled()
    expect(importTermCSV).not.toHaveBeenCalled()
  })

  it('imports a CSV with the plain header at once, with no mapping step', async () => {
    vi.mocked(previewTermImport).mockResolvedValue({ ...preview, format: 'csv', recognized: true })
    vi.mocked(importTermCSV).mockReturnValue(settles({ imported: 2, skipped: 0 }))
    const { result, pick } = setup()
    await pick('terms.csv')
    expect(importTermCSV).toHaveBeenCalledTimes(1)
    expect(result.current.mappingDialog.open).toBe(false)
    expect(toast.success).toHaveBeenCalledWith('Imported 2 terms')
  })

  it('sends a TBX straight to its importer, without a preview', async () => {
    vi.mocked(importTermTBX).mockReturnValue(settles({ imported: 1, skipped: 0 }))
    const { pick } = setup()
    await pick('terms.tbx')
    expect(previewTermImport).not.toHaveBeenCalled()
    expect(importTermTBX).toHaveBeenCalledTimes(1)
  })

  it('closes the mapping step and refreshes the lists after an import', async () => {
    vi.mocked(importTermSheet).mockReturnValue(settles({ imported: 3, skipped: 1 }))
    const { result, invalidate, pick, importWith } = setup()
    await pick('glossary.xlsx')
    await importWith()
    expect(importTermSheet).toHaveBeenCalledWith(BASE, expect.objectContaining({ name: 'glossary.xlsx' }), mapping, expect.any(Function))
    expect(toast.success).toHaveBeenCalledWith('Imported 3 terms (1 skipped)')
    expect(result.current.mappingDialog.open).toBe(false)
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.concepts.allByBase(BASE) })
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.termBaseLanguages(BASE) })
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.terminology.all })
  })

  it('keeps the mapping step open when the server refuses the import', async () => {
    // Built when the hook calls it, so the rejection always has a handler.
    vi.mocked(importTermSheet).mockImplementation(() => fails('The file has no rows to import.'))
    const { result, invalidate, pick, importWith } = setup()
    await pick('glossary.xlsx')
    await importWith()
    expect(toast.error).toHaveBeenCalledWith('Import failed: The file has no rows to import.')
    expect(result.current.mappingDialog).toMatchObject({ open: true, preview, importing: false })
    expect(invalidate).not.toHaveBeenCalled()
  })

  it('keeps the mapping step open when no row became a term', async () => {
    vi.mocked(importTermSheet).mockReturnValue(settles({ imported: 0, skipped: 4 }))
    const { result, pick, importWith } = setup()
    await pick('glossary.xlsx')
    await importWith()
    expect(toast.error).toHaveBeenCalledWith('No terms imported (4 skipped)')
    expect(result.current.mappingDialog.open).toBe(true)
  })

  // The rows are in the base, so the list must show them and the dialog must
  // not offer the same file again.
  it('closes the mapping step and refreshes the lists when an import stopped part way', async () => {
    const warning = 'The file could not be read after row 250. The rows before it were imported.'
    vi.mocked(importTermSheet).mockReturnValue(settles({ imported: 250, skipped: 0, warning }))
    const { result, invalidate, pick, importWith } = setup()
    await pick('glossary.xlsx')
    await importWith()
    expect(toast.warning).toHaveBeenCalledWith(`Imported 250 terms. ${warning}`)
    expect(toast.success).not.toHaveBeenCalled()
    expect(result.current.mappingDialog.open).toBe(false)
    expect(invalidate).toHaveBeenCalledWith({ queryKey: queryKeys.concepts.allByBase(BASE) })
  })

  it('says why a file could not be read, and opens nothing', async () => {
    vi.mocked(previewTermImport).mockRejectedValue(new Error('This file is not a valid Excel workbook (.xlsx).'))
    const { result, pick } = setup()
    await pick('broken.xlsx')
    expect(toast.error).toHaveBeenCalledWith('Import failed: This file is not a valid Excel workbook (.xlsx).')
    expect(result.current.mappingDialog.open).toBe(false)
  })
})
