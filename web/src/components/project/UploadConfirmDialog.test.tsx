import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { render, screen, fireEvent, cleanup, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ApiError, type FilterProfile, type FilterProfileChoice, type MarkupInspection, type XLSXInspection, type XMLLimitInspection } from '@/api'

const api = vi.hoisted(() => ({ inspectXLSX: vi.fn(), inspectMarkup: vi.fn(), inspectXMLLimit: vi.fn(), listFilterProfiles: vi.fn() }))
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<object>()),
  inspectXLSX: api.inspectXLSX,
  inspectMarkup: api.inspectMarkup,
  inspectXMLLimit: api.inspectXMLLimit,
  listFilterProfiles: api.listFilterProfiles,
}))

import { UploadConfirmDialog } from './UploadConfirmDialog'
import { makeFilterProfile } from '@/test/fixtures/filter-profile'

// A Flare file names the MadCap namespace; only such a file is sent to be inspected.
const TOPIC = '<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd" />'

afterEach(() => cleanup())
beforeEach(() => {
  vi.resetAllMocks()
  api.listFilterProfiles.mockResolvedValue(profiles)
  api.inspectMarkup.mockImplementation((_: number, file: File) => Promise.resolve(markup[file.name] ?? { format: 'html', tracked_changes: false }))
})

// What the server says about each .htm and Flare file of these tests.
const markup: Record<string, MarkupInspection> = {
  'Install.htm': { format: 'flare', tracked_changes: false },
  'Pump.htm': { format: 'flare', tracked_changes: true },
  'Warning.flsnp': { format: 'flare', tracked_changes: true },
}

const profile = makeFilterProfile
const profiles: FilterProfile[] = [
  profile(1, 'txt', 'Default', 'builtin:txt-default@1'),
  profile(2, 'txt', 'Plain text strings', 'builtin:txt-plain@1'),
  profile(3, 'xlsx', 'Default', 'builtin:xlsx-default@1'),
  profile(4, 'xlsx', 'Plain text strings', 'builtin:xlsx-plain@1'),
  profile(5, 'markdown', 'Default', 'builtin:markdown-default@1'),
  profile(6, 'html', 'Default', 'builtin:html-default@1'),
  profile(7, 'flare', 'Default', 'builtin:flare-default@1'),
  profile(50, 'txt', 'Subtitles'),
  profile(60, 'xlsx', 'Catalog columns'),
  profile(70, 'flare', 'Topics only'),
]

function setup(onConfirm = vi.fn(), files = [new File(['x'], 'doc.txt')], filterChoices: FilterProfileChoice[] = []) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <UploadConfirmDialog projectId={7} files={files} filterChoices={filterChoices} onOpenChange={() => {}} onConfirm={onConfirm} />
    </QueryClientProvider>,
  )
  return onConfirm
}

const workbook: XLSXInspection = {
  bilingual: false,
  sheets: [
    { name: 'Products', columns: [{ letter: 'A', title: 'entry id' }, { letter: 'B', title: 'English' }, { letter: 'C', title: 'Note' }] },
    { name: 'Notes', columns: [{ letter: 'A', title: 'Thanks' }] },
  ],
  suggested_layout: { sheets: [{ name: 'Products', header_row: true, columns: ['B'] }, { name: 'Notes', header_row: false, columns: ['A'] }] },
}

describe('UploadConfirmDialog', () => {
  // The page renders the dialog closed all the time; a reset keyed on a fresh
  // empty file list would re-render forever.
  it('renders closed without looping', () => {
    const qc = new QueryClient()
    const closed = () => (
      <QueryClientProvider client={qc}>
        <UploadConfirmDialog projectId={7} files={null} filterChoices={[]} onOpenChange={() => {}} onConfirm={vi.fn()} />
      </QueryClientProvider>
    )
    const { rerender } = render(closed())
    // The page re-renders for its own reasons while the dialog stays closed.
    rerender(closed())
    expect(screen.queryByTestId('upload-confirm')).toBeNull()
  })

  it('names the files it is about to upload, each on its configuration row', async () => {
    setup(vi.fn(), [new File(['x'], 'one.txt'), new File(['y'], 'two.txt')])
    expect(screen.getByText('Upload 2 files')).toBeTruthy()
    expect(await screen.findByTestId('upload-filter-one.txt')).toBeInTheDocument()
    expect(screen.getByTestId('upload-filter-two.txt')).toBeInTheDocument()
  })

  it('asks nothing about deadlines — the project workflow owns those', () => {
    setup()
    expect(screen.queryByTestId('workflow-deadlines')).toBeNull()
    expect(screen.queryByTestId('workflow-deadline-input-0')).toBeNull()
    expect(screen.queryByText(/deadline/i)).toBeNull()
  })

  it('defaults auto-analyze on and passes it to onConfirm', () => {
    const onConfirm = setup()
    const checkbox = screen.getByTestId('upload-analyze-checkbox') as HTMLInputElement
    expect(checkbox.checked).toBe(true)
    fireEvent.click(screen.getByTestId('upload-confirm'))
    expect(onConfirm).toHaveBeenCalledTimes(1)
    expect(onConfirm.mock.calls[0][0].analyze).toBe(true)
  })

  it('passes analyze=false when the checkbox is unchecked', () => {
    const onConfirm = setup()
    fireEvent.click(screen.getByTestId('upload-analyze-checkbox'))
    fireEvent.click(screen.getByTestId('upload-confirm'))
    expect(onConfirm.mock.calls[0][0].analyze).toBe(false)
  })

  describe('an Excel workbook without language codes', () => {
    it('asks what to translate in the same dialog, and passes the answer on', async () => {
      const user = userEvent.setup()
      api.inspectXLSX.mockResolvedValueOnce(workbook)
      const xlsx = new File(['x'], 'catalog.xlsx')
      const onConfirm = setup(vi.fn(), [xlsx, new File(['y'], 'notes.txt')])

      // Sheets start collapsed, showing the suggestion.
      const toggle = await screen.findByTestId('upload-xlsx-catalog.xlsx-sheet-Products-toggle')
      expect(api.inspectXLSX).toHaveBeenCalledWith(7, xlsx, undefined)
      expect(toggle).toHaveTextContent('Column B')
      expect(toggle).toHaveAttribute('aria-expanded', 'false')
      // How the columns work sits in a tooltip by the file name, not on the dialog.
      expect(screen.getByLabelText('About Excel columns')).toBeInTheDocument()
      expect(screen.queryByText(/Choose the columns to translate on each sheet/)).toBeNull()

      await user.click(toggle)
      await user.click(screen.getByTestId('upload-xlsx-catalog.xlsx-sheet-Products-columns'))
      await user.click(screen.getByTestId('upload-xlsx-catalog.xlsx-sheet-Products-columns-option-C'))
      await user.keyboard('{Escape}')
      await user.click(screen.getByTestId('upload-xlsx-catalog.xlsx-sheet-Notes-include'))
      await user.click(screen.getByTestId('upload-confirm'))

      const layouts = onConfirm.mock.calls[0][0].layouts as Map<File, unknown>
      expect(layouts.get(xlsx)).toEqual({ sheets: [{ name: 'Products', header_row: true, columns: ['B', 'C'] }] })
      expect(layouts.size).toBe(1)
    })

    it('keeps a multilingual profile\'s target columns, and holds the upload until one source column is left', async () => {
      const user = userEvent.setup()
      const target_columns = [{ language: 'fr', column: 'C' }]
      api.inspectXLSX.mockResolvedValueOnce({
        ...workbook, suggested_layout: { sheets: [{ name: 'Products', header_row: true, columns: ['B'], target_columns }] },
      })
      const xlsx = new File(['x'], 'catalog.xlsx')
      const onConfirm = setup(vi.fn(), [xlsx])

      const toggle = await screen.findByTestId('upload-xlsx-catalog.xlsx-sheet-Products-toggle')
      expect(toggle).toHaveTextContent('Column B · translations in FR C')
      await user.click(toggle)
      expect(screen.getByTestId('upload-xlsx-catalog.xlsx-sheet-Products-targets')).toHaveTextContent('FR in C')
      await user.click(screen.getByTestId('upload-xlsx-catalog.xlsx-sheet-Products-columns'))
      await user.click(screen.getByTestId('upload-xlsx-catalog.xlsx-sheet-Products-columns-option-A'))
      await user.keyboard('{Escape}')
      expect(screen.getByTestId('upload-xlsx-problem'))
        .toHaveTextContent('catalog.xlsx: Sheet Products: Choose exactly one source column for the translations to go next to.')
      await user.click(screen.getByTestId('upload-confirm'))
      expect(onConfirm).not.toHaveBeenCalled()

      await user.click(screen.getByTestId('upload-xlsx-catalog.xlsx-sheet-Products-columns'))
      await user.click(screen.getByTestId('upload-xlsx-catalog.xlsx-sheet-Products-columns-option-A'))
      await user.keyboard('{Escape}')
      await user.click(screen.getByTestId('upload-confirm'))
      const layouts = onConfirm.mock.calls[0][0].layouts as Map<File, unknown>
      expect(layouts.get(xlsx)).toEqual({ sheets: [{ name: 'Products', header_row: true, columns: ['B'], target_columns }] })
    })

    it('holds the upload while the workbook is read, and while no sheet is chosen', async () => {
      const user = userEvent.setup()
      let resolve!: (v: XLSXInspection) => void
      api.inspectXLSX.mockReturnValueOnce(new Promise(r => { resolve = r }))
      const onConfirm = setup(vi.fn(), [new File(['x'], 'catalog.xlsx')])

      expect(await screen.findByText('Reading the workbook…')).toBeTruthy()
      await user.click(screen.getByTestId('upload-confirm'))
      expect(onConfirm).not.toHaveBeenCalled()

      resolve(workbook)
      await user.click(await screen.findByTestId('upload-xlsx-catalog.xlsx-sheet-Products-include'))
      await user.click(screen.getByTestId('upload-xlsx-catalog.xlsx-sheet-Notes-include'))
      expect(screen.getByTestId('upload-xlsx-problem')).toHaveTextContent('Choose at least one sheet to translate in catalog.xlsx.')
      await user.click(screen.getByTestId('upload-confirm'))
      expect(onConfirm).not.toHaveBeenCalled()
    })

    it('asks nothing for a bilingual workbook, and says so to the queue', async () => {
      api.inspectXLSX.mockResolvedValueOnce({ ...workbook, bilingual: true, suggested_layout: undefined })
      const xlsx = new File(['x'], 'bilingual.xlsx')
      const onConfirm = setup(vi.fn(), [xlsx])

      await waitFor(() => expect(api.inspectXLSX).toHaveBeenCalled())
      await waitFor(() => expect(screen.queryByTestId('upload-xlsx-columns')).toBeNull())
      fireEvent.click(screen.getByTestId('upload-confirm'))
      expect((onConfirm.mock.calls[0][0].layouts as Map<File, unknown>).get(xlsx)).toBeNull()
    })

    it('reads the workbooks one at a time', async () => {
      let first!: (v: XLSXInspection) => void
      api.inspectXLSX
        .mockReturnValueOnce(new Promise(r => { first = r }))
        .mockResolvedValueOnce(workbook)
      setup(vi.fn(), [new File(['x'], 'one.xlsx'), new File(['y'], 'two.xlsx')])

      await waitFor(() => expect(api.inspectXLSX).toHaveBeenCalledTimes(1))
      expect((api.inspectXLSX.mock.calls[0][1] as File).name).toBe('one.xlsx')
      first(workbook)
      await waitFor(() => expect(api.inspectXLSX).toHaveBeenCalledTimes(2))
      expect((api.inspectXLSX.mock.calls[1][1] as File).name).toBe('two.xlsx')
    })

    it('holds the upload when a workbook could not be read, until a retry succeeds', async () => {
      const user = userEvent.setup()
      api.inspectXLSX.mockRejectedValueOnce(new ApiError(503, 'Service unavailable')).mockResolvedValueOnce(workbook)
      const xlsx = new File(['x'], 'catalog.xlsx')
      const onConfirm = setup(vi.fn(), [xlsx])

      // Said once, in the file's own block, with its Retry.
      expect(await screen.findByText("Couldn't load the workbook: Service unavailable")).toBeInTheDocument()
      expect(screen.getAllByRole('button', { name: 'Retry' })).toHaveLength(1)
      expect(screen.queryByTestId('upload-xlsx-problem')).toBeNull()
      await user.click(screen.getByTestId('upload-confirm'))
      expect(onConfirm).not.toHaveBeenCalled()

      await user.click(screen.getByRole('button', { name: 'Retry' }))
      await screen.findByTestId('upload-xlsx-catalog.xlsx-sheet-Products-toggle')
      expect(screen.queryByText(/Couldn't load the workbook/)).toBeNull()
      await user.click(screen.getByTestId('upload-confirm'))
      expect((onConfirm.mock.calls[0][0].layouts as Map<File, unknown>).get(xlsx)).toEqual(workbook.suggested_layout)
    })

    it('lets a workbook the server refuses through, for its upload to report', async () => {
      api.inspectXLSX.mockRejectedValueOnce(new ApiError(400, 'could not read the xlsx file'))
      const xlsx = new File(['x'], 'broken.xlsx')
      const onConfirm = setup(vi.fn(), [xlsx])

      await waitFor(() => expect(api.inspectXLSX).toHaveBeenCalled())
      await waitFor(() => expect(screen.queryByTestId('upload-xlsx-columns')).toBeNull())
      expect(screen.queryByTestId('upload-xlsx-problem')).toBeNull()
      fireEvent.click(screen.getByTestId('upload-confirm'))
      expect((onConfirm.mock.calls[0][0].layouts as Map<File, unknown>).get(xlsx)).toBeNull()
    })
  })

  describe('filter profiles', () => {
    it('asks one per file that has a filter format, starting from the project\'s choice', async () => {
      setup(vi.fn(), [new File(['x'], 'doc.txt'), new File(['y'], 'readme.md'), new File(['z'], 'deck.pptx')], [{ format: 'txt', id: 50, name: 'Subtitles' }])

      const picker = await screen.findByTestId('upload-filter-doc.txt')
      await waitFor(() => expect(picker).toHaveTextContent('Subtitles'))
      await waitFor(() => expect(screen.getByTestId('upload-filter-readme.md')).toHaveTextContent('Default'))
      // PowerPoint has no filter profiles: nothing to ask.
      expect(screen.queryByTestId('upload-filter-deck.pptx')).toBeNull()
    })

    it('offers Flare configurations for a Flare topic and HTML ones for a web page, and sends a Flare pick', async () => {
      const user = userEvent.setup()
      const topic = new File([TOPIC], 'Install.htm')
      const page = new File(['<html><body><p>Hours</p></body></html>'], 'Hours.htm')
      const onConfirm = setup(vi.fn(), [topic, page], [{ format: 'flare', id: 70, name: 'Topics only' }])

      await waitFor(() => expect(screen.getByTestId('upload-filter-Install.htm')).toHaveTextContent('Topics only'))
      expect(screen.getByTestId('upload-filter-Install.htm')).toHaveAccessibleName('MadCap Flare file configuration of Install.htm')
      expect(screen.getByTestId('upload-filter-Hours.htm')).toHaveAccessibleName('HTML file configuration of Hours.htm')
      await user.click(screen.getByTestId('upload-filter-Install.htm'))
      await user.click(screen.getByTestId('upload-filter-Install.htm-option-7'))
      await user.click(screen.getByTestId('upload-confirm'))

      expect([...(onConfirm.mock.calls[0][0].filterProfiles as Map<File, number>)]).toEqual([[topic, 7]])
      // The web page never names MadCap, so only the topic goes to the server.
      expect(api.inspectMarkup).toHaveBeenCalledOnce()
      expect(api.inspectMarkup).toHaveBeenCalledWith(expect.any(Number), topic)
    })

    it('starts from the Default when the project names none for the format', async () => {
      setup()
      await waitFor(() => expect(screen.getByTestId('upload-filter-doc.txt')).toHaveTextContent('Default'))
    })

    it('sends nothing when the pick is left alone, and the pick when it changed', async () => {
      const user = userEvent.setup()
      const doc = new File(['x'], 'doc.txt')
      const notes = new File(['y'], 'notes.txt')
      const onConfirm = setup(vi.fn(), [doc, notes], [{ format: 'txt', id: 50, name: 'Subtitles' }])

      await waitFor(() => expect(screen.getByTestId('upload-filter-notes.txt')).toHaveTextContent('Subtitles'))
      await user.click(screen.getByTestId('upload-filter-notes.txt'))
      await user.click(screen.getByTestId('upload-filter-notes.txt-option-2'))
      await user.click(screen.getByTestId('upload-confirm'))

      const picked = onConfirm.mock.calls[0][0].filterProfiles as Map<File, number>
      expect([...picked]).toEqual([[notes, 2]])
    })

    it('sends nothing when a file is picked back to the project\'s profile', async () => {
      const user = userEvent.setup()
      const onConfirm = setup()

      await waitFor(() => expect(screen.getByTestId('upload-filter-doc.txt')).toHaveTextContent('Default'))
      await user.click(screen.getByTestId('upload-filter-doc.txt'))
      await user.click(screen.getByTestId('upload-filter-doc.txt-option-50'))
      await user.click(screen.getByTestId('upload-filter-doc.txt'))
      await user.click(screen.getByTestId('upload-filter-doc.txt-option-1'))
      await user.click(screen.getByTestId('upload-confirm'))

      expect((onConfirm.mock.calls[0][0].filterProfiles as Map<File, number>).size).toBe(0)
    })

    it('reads a workbook again with a new pick, and starts its columns from that reading', async () => {
      const user = userEvent.setup()
      const fromProfile: XLSXInspection = {
        ...workbook,
        suggested_layout: { sheets: [{ name: 'Products', header_row: true, columns: ['C'] }] },
      }
      api.inspectXLSX.mockResolvedValueOnce(workbook).mockResolvedValueOnce(fromProfile)
      const xlsx = new File(['x'], 'catalog.xlsx')
      const onConfirm = setup(vi.fn(), [xlsx])

      const toggle = await screen.findByTestId('upload-xlsx-catalog.xlsx-sheet-Products-toggle')
      expect(toggle).toHaveTextContent('Column B')
      expect(api.inspectXLSX).toHaveBeenLastCalledWith(7, xlsx, undefined)

      await waitFor(() => expect(screen.getByTestId('upload-filter-catalog.xlsx')).toHaveTextContent('Default'))
      await user.click(screen.getByTestId('upload-filter-catalog.xlsx'))
      await user.click(screen.getByTestId('upload-filter-catalog.xlsx-option-60'))

      await waitFor(() => expect(api.inspectXLSX).toHaveBeenCalledTimes(2))
      expect(api.inspectXLSX).toHaveBeenLastCalledWith(7, xlsx, 60)
      await waitFor(() => expect(screen.getByTestId('upload-xlsx-catalog.xlsx-sheet-Products-toggle')).toHaveTextContent('Column C'))

      await user.click(screen.getByTestId('upload-confirm'))
      expect((onConfirm.mock.calls[0][0].layouts as Map<File, unknown>).get(xlsx)).toEqual(fromProfile.suggested_layout)
      expect((onConfirm.mock.calls[0][0].filterProfiles as Map<File, number>).get(xlsx)).toBe(60)
    })
  })

  describe('an XML file', () => {
    const maxlen = { kind: 'attribute', name: 'maxlen' }
    const limited: XMLLimitInspection = {
      candidates: [{ ...maxlen, count: 2, samples: ['30', '45'], likely: true }, { kind: 'tag', name: 'limit', count: 1, samples: ['9'], likely: true }],
      suggested: maxlen,
    }

    it('asks where a likely character limit is, in the same dialog, and passes the answer on', async () => {
      const user = userEvent.setup()
      api.inspectXMLLimit.mockResolvedValueOnce(limited)
      const xml = new File(['<strings/>'], 'strings.xml')
      const onConfirm = setup(vi.fn(), [xml, new File(['y'], 'notes.txt')])

      const field = await screen.findByTestId('upload-xml-limit-strings.xml')
      expect(api.inspectXMLLimit).toHaveBeenCalledWith(7, xml, undefined)
      expect(screen.getByTestId('upload-xml-limits')).toHaveTextContent('strings.xml')
      // The suggestion is chosen already.
      expect(field).toHaveTextContent('maxlen')

      await user.click(field)
      await user.click(screen.getByTestId('upload-xml-limit-strings.xml-option-tag:limit'))
      await user.click(screen.getByTestId('upload-confirm'))
      const limits = onConfirm.mock.calls[0][0].limits as Map<File, unknown>
      expect(limits.get(xml)).toEqual({ kind: 'tag', name: 'limit' })
      expect(limits.size).toBe(1)
    })

    // No extra step: the dialog looks as it does for any other file.
    it.each<[string, XMLLimitInspection]>([
      ['no likely limit', { candidates: [{ kind: 'attribute', name: 'id', count: 3, samples: ['1'], likely: false }] }],
      ['a limit its filter profile names', { ...limited, configured: maxlen }],
    ])('asks nothing for a file with %s', async (_what, read) => {
      api.inspectXMLLimit.mockResolvedValueOnce(read)
      const xml = new File(['<strings/>'], 'strings.xml')
      const onConfirm = setup(vi.fn(), [xml])

      await waitFor(() => expect(screen.getByTestId('upload-confirm')).not.toHaveAttribute('aria-disabled', 'true'))
      expect(screen.queryByTestId('upload-xml-limits')).toBeNull()
      fireEvent.click(screen.getByTestId('upload-confirm'))
      expect((onConfirm.mock.calls[0][0].limits as Map<File, unknown>).get(xml)).toBeNull()
    })

    it('holds the upload while the file is read, without showing a block for it', async () => {
      let resolve!: (v: XMLLimitInspection) => void
      api.inspectXMLLimit.mockReturnValueOnce(new Promise(r => { resolve = r }))
      const onConfirm = setup(vi.fn(), [new File(['<strings/>'], 'strings.xml')])

      expect(screen.queryByTestId('upload-xml-limits')).toBeNull()
      fireEvent.click(screen.getByTestId('upload-confirm'))
      expect(onConfirm).not.toHaveBeenCalled()

      resolve({ candidates: [] })
      await waitFor(() => expect(screen.getByTestId('upload-confirm')).not.toHaveAttribute('aria-disabled', 'true'))
      fireEvent.click(screen.getByTestId('upload-confirm'))
      expect(onConfirm).toHaveBeenCalledTimes(1)
    })

    // The question is optional: a read that fails, whatever the reason, asks
    // nothing and holds nothing. The upload reports a file that is broken.
    it.each<[string, Error]>([
      ['the server refuses to read', new ApiError(400, 'could not read the xml file')],
      ['the server fails to read', new ApiError(503, 'Service unavailable')],
      ['the network drops', new TypeError('Failed to fetch')],
    ])('lets a file through that %s', async (_what, failure) => {
      api.inspectXMLLimit.mockRejectedValue(failure)
      const xml = new File(['<strings/>'], 'strings.xml')
      const onConfirm = setup(vi.fn(), [xml])

      await waitFor(() => expect(screen.getByTestId('upload-confirm')).not.toHaveAttribute('aria-disabled', 'true'))
      expect(screen.queryByTestId('upload-xml-limits')).toBeNull()
      expect(screen.queryByRole('button', { name: /retry/i })).toBeNull()
      expect(api.inspectXMLLimit).toHaveBeenCalledOnce()
      fireEvent.click(screen.getByTestId('upload-confirm'))
      expect((onConfirm.mock.calls[0][0].limits as Map<File, unknown>).get(xml)).toBeNull()
    })
  })

  describe('tracked changes', () => {
    it('holds the upload while the server reads the .htm and Flare files', () => {
      api.inspectMarkup.mockReturnValue(new Promise(() => {}))
      setup(vi.fn(), [new File([TOPIC], 'Pump.htm')])
      expect(screen.getByTestId('upload-confirm')).toHaveAttribute('aria-disabled', 'true')
    })

    it('asks for each Flare file with tracked changes, and holds the upload until each is answered', async () => {
      const user = userEvent.setup()
      const pump = new File([TOPIC], 'Pump.htm')
      const warning = new File([TOPIC], 'Warning.flsnp')
      const clean = new File([TOPIC], 'Install.htm')
      const onConfirm = setup(vi.fn(), [pump, warning, clean])

      await screen.findByTestId('upload-tracked-changes')
      expect(screen.getByTestId('upload-tracked-changes-Pump.htm')).toBeTruthy()
      expect(screen.getByTestId('upload-tracked-changes-Warning.flsnp')).toBeTruthy()
      expect(screen.queryByTestId('upload-tracked-changes-Install.htm')).toBeNull()
      expect(screen.getByTestId('upload-confirm')).toHaveAttribute('aria-disabled', 'true')

      await user.click(screen.getByTestId('upload-tracked-changes-Pump.htm-accept'))
      expect(screen.getByTestId('upload-confirm')).toHaveAttribute('aria-disabled', 'true')
      await user.click(screen.getByTestId('upload-tracked-changes-Warning.flsnp-skip'))
      await user.click(screen.getByTestId('upload-confirm'))

      expect([...(onConfirm.mock.calls[0][0].trackedChanges as Map<File, string>)]).toEqual([[pump, 'accept'], [warning, 'skip']])
    })

    it('answers every file at once', async () => {
      const user = userEvent.setup()
      const pump = new File([TOPIC], 'Pump.htm')
      const warning = new File([TOPIC], 'Warning.flsnp')
      const onConfirm = setup(vi.fn(), [pump, warning])

      await user.click(await screen.findByTestId('upload-tracked-changes-all-accept'))
      expect(screen.getByTestId('upload-confirm')).not.toHaveAttribute('aria-disabled')
      await user.click(screen.getByTestId('upload-confirm'))
      expect([...(onConfirm.mock.calls[0][0].trackedChanges as Map<File, string>)]).toEqual([[pump, 'accept'], [warning, 'accept']])
    })

    it('asks both questions in one dialog and passes both answers on', async () => {
      const user = userEvent.setup()
      const maxlen = { kind: 'attribute', name: 'maxlen' }
      api.inspectXMLLimit.mockResolvedValueOnce({ candidates: [{ ...maxlen, count: 2, samples: ['30'], likely: true }], suggested: maxlen })
      const pump = new File([TOPIC], 'Pump.htm')
      const xml = new File(['<strings/>'], 'strings.xml')
      const onConfirm = setup(vi.fn(), [pump, xml])

      await screen.findByTestId('upload-xml-limit-strings.xml')
      await screen.findByTestId('upload-tracked-changes-Pump.htm')
      // The limit is answered by its suggestion; the tracked changes are not.
      expect(screen.getByTestId('upload-confirm')).toHaveAttribute('aria-disabled', 'true')

      await user.click(screen.getByTestId('upload-tracked-changes-Pump.htm-accept'))
      await user.click(screen.getByTestId('upload-confirm'))
      const options = onConfirm.mock.calls[0][0]
      expect([...(options.trackedChanges as Map<File, string>)]).toEqual([[pump, 'accept']])
      expect((options.limits as Map<File, unknown>).get(xml)).toEqual(maxlen)
    })

    it('lets one file differ after the answer for all', async () => {
      const user = userEvent.setup()
      const pump = new File([TOPIC], 'Pump.htm')
      const warning = new File([TOPIC], 'Warning.flsnp')
      const onConfirm = setup(vi.fn(), [pump, warning])

      await user.click(await screen.findByTestId('upload-tracked-changes-all-accept'))
      await user.click(screen.getByTestId('upload-tracked-changes-Warning.flsnp-skip'))
      await user.click(screen.getByTestId('upload-confirm'))
      expect([...(onConfirm.mock.calls[0][0].trackedChanges as Map<File, string>)]).toEqual([[pump, 'accept'], [warning, 'skip']])
    })

    it('uploads a file the server refuses to read without asking: its upload reports the problem', async () => {
      api.inspectMarkup.mockRejectedValueOnce(new ApiError(400, 'could not read the file'))
      const onConfirm = setup(vi.fn(), [new File([TOPIC], 'Pump.htm')])

      await waitFor(() => expect(screen.getByTestId('upload-confirm')).not.toHaveAttribute('aria-disabled'))
      expect(api.inspectMarkup).toHaveBeenCalledOnce()
      expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull()
      fireEvent.click(screen.getByTestId('upload-confirm'))
      expect((onConfirm.mock.calls[0][0].trackedChanges as Map<File, string>).size).toBe(0)
    })

    it('holds the upload when a file could not be read, until a retry reads it', async () => {
      const user = userEvent.setup()
      api.inspectMarkup.mockRejectedValueOnce(new Error('network down')).mockRejectedValueOnce(new Error('network down')).mockRejectedValueOnce(new Error('network down'))
      const onConfirm = setup(vi.fn(), [new File([TOPIC], 'Pump.htm')])

      const retry = await screen.findByRole('button', { name: 'Retry' }, { timeout: 3000 })
      expect(screen.getByText(/network down/)).toBeTruthy()
      expect(screen.getByTestId('upload-confirm')).toHaveAttribute('aria-disabled', 'true')
      await user.click(retry)

      await user.click(await screen.findByTestId('upload-tracked-changes-Pump.htm-accept'))
      await user.click(screen.getByTestId('upload-confirm'))
      expect([...(onConfirm.mock.calls[0][0].trackedChanges as Map<File, string>).values()]).toEqual(['accept'])
    })

    it('asks nothing when no file has tracked changes', async () => {
      const onConfirm = setup(vi.fn(), [new File([TOPIC], 'Install.htm')])
      await waitFor(() => expect(screen.getByTestId('upload-confirm')).not.toHaveAttribute('aria-disabled'))
      expect(screen.queryByTestId('upload-tracked-changes')).toBeNull()
      fireEvent.click(screen.getByTestId('upload-confirm'))
      expect((onConfirm.mock.calls[0][0].trackedChanges as Map<File, string>).size).toBe(0)
    })
  })
})

describe('UploadConfirmDialog: how each file is read', () => {
  it('names the format beside each file that asks for a configuration, and lists no file twice', async () => {
    // Not a .txt name: the org's endings make it plain text.
    api.listFilterProfiles.mockResolvedValue([...profiles, profile(80, 'txt', 'Java properties', undefined, { extensions: ['.properties'] })])
    setup(vi.fn(), [new File(['x'], 'messages_de.properties')], [])
    await screen.findByTestId('upload-filter-messages_de.properties')
    expect(screen.getByTestId('upload-filter-format-messages_de.properties')).toHaveTextContent('Plain text')
    expect(screen.getAllByText('messages_de.properties')).toHaveLength(1)
  })

  it('keeps the file names line when a file has no configuration row', async () => {
    setup(vi.fn(), [new File(['x'], 'doc.txt'), new File(['x'], 'manual.pdf')], [])
    await screen.findByTestId('upload-filter-doc.txt')
    expect(screen.getByTestId('upload-file-names')).toHaveTextContent('doc.txt, manual.pdf')
  })
})
