// The wizard's Files card pages through the draft's files: the server sends
// 100 at a time, and scrolling to the end loads the next page. A dropped file
// whose format has more than one configuration asks for its configuration,
// starting from the draft's stored choice (what the server uses for a file
// left alone), and a MadCap Flare file with tracked changes asks what to do
// with them.

import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, cleanup, waitFor, act, fireEvent } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { FilterProfileChoice } from '../../api'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

const mockListFiles = vi.fn()
const mockListFilterProfiles = vi.fn()
const mockUploadFile = vi.fn()
const mockInspectMarkup = vi.fn()
const mockInspectXMLLimit = vi.fn()
const mockGetProjectSettings = vi.fn()
const mockToastError = vi.fn()
vi.mock('sonner', () => ({ toast: { error: (...a: unknown[]) => mockToastError(...a), success: vi.fn() } }))
vi.mock('../../api', async (importOriginal) => ({
  ...await importOriginal<typeof import('../../api')>(),
  listFiles: (...a: unknown[]) => mockListFiles(...a),
  listFilterProfiles: (...a: unknown[]) => mockListFilterProfiles(...a),
  uploadFile: (...a: unknown[]) => mockUploadFile(...a),
  inspectMarkup: (...a: unknown[]) => mockInspectMarkup(...a),
  inspectXMLLimit: (...a: unknown[]) => mockInspectXMLLimit(...a),
  getProjectSettings: (...a: unknown[]) => mockGetProjectSettings(...a),
}))

// jsdom has no layout, so the virtualizer would mount no rows: render every
// row, and expose the load-more callback the real table calls near the end.
const loadMore = vi.hoisted(() => ({ current: undefined as undefined | (() => void) }))
vi.mock('@/components/ui/virtual-data-table', () => ({
  VirtualDataTable: ({ data, columns, onLoadMore }: {
    data: unknown[]
    columns: Array<{ cell?: (ctx: { row: { original: unknown } }) => React.ReactNode }>
    onLoadMore?: () => void
  }) => {
    loadMore.current = onLoadMore
    return (
      <table><tbody>
        {data.map((row, i) => <tr key={i}>{columns.map((c, j) => <td key={j}>{c.cell?.({ row: { original: row } })}</td>)}</tr>)}
      </tbody></table>
    )
  },
}))

import { ProjectCreateFilesCard } from './ProjectCreateFilesCard'
import { makeFilterProfile } from '@/test/fixtures/filter-profile'

// A Flare file names the MadCap namespace; only such a file is sent to be inspected.
const TOPIC = '<html xmlns:MadCap="http://www.madcapsoftware.com/Schemas/MadCap.xsd" />'

const file = (id: number) => ({ id, project_id: 5, name: `file-${id}.txt`, original_name: null, format: 'txt', segment_count: 3 })
const page = (from: number, count: number, more: boolean) => ({
  data: Array.from({ length: count }, (_, i) => file(from + i)),
  cursor: more ? from + count - 1 : 0,
  has_more: more,
  total: 150,
})

afterEach(() => {
  cleanup()
  mockListFiles.mockReset()
  mockListFilterProfiles.mockReset()
  mockUploadFile.mockReset()
  mockInspectMarkup.mockReset()
  mockInspectXMLLimit.mockReset()
  mockGetProjectSettings.mockReset()
})

/** `stored` is the draft's choice per format, from its template or the org. */
function renderCard(stored: FilterProfileChoice[] = [], ensureDraft: () => Promise<number> = async () => 5) {
  mockGetProjectSettings.mockResolvedValue({ project: { filter_profiles: stored } })
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <ProjectCreateFilesCard draftId={5} ensureDraft={ensureDraft} analyze={false} onAnalyzeChange={() => {}} />
    </QueryClientProvider>,
  )
}

describe('ProjectCreateFilesCard — many files', () => {
  it('shows the total and loads the files past the first page', async () => {
    mockListFiles.mockImplementation((_id: number, opts?: { cursor?: number }) =>
      Promise.resolve(opts?.cursor ? page(101, 50, false) : page(1, 100, true)))
    renderCard()

    expect(screen.getByTestId('create-analyze-checkbox')).toBeDisabled()
    expect(screen.queryByText('Files (optional)')).toBeNull()
    await screen.findByTestId('create-file-100')
    expect(screen.getByTestId('create-analyze-checkbox')).toBeEnabled()
    expect(screen.getByText('Files (150)')).toBeInTheDocument()
    expect(screen.queryByTestId('create-file-101')).toBeNull()

    act(() => loadMore.current?.())
    await screen.findByTestId('create-file-150')
    expect(mockListFiles).toHaveBeenLastCalledWith(5, expect.objectContaining({ cursor: 100 }))
    await waitFor(() => expect(screen.getAllByTestId(/^create-file-\d+$/)).toHaveLength(150))
  })
})

const profile = makeFilterProfile
const builtins = [
  profile(1, 'json_i18n', 'Default', 'builtin:json_i18n-default@1'),
  profile(2, 'json_i18n', 'Plain text strings', 'builtin:json_i18n-plain@1'),
]

/** Waits until the card holds the org's filter profiles. */
async function profilesLoaded() {
  await waitFor(() => expect(mockListFilterProfiles).toHaveBeenCalled())
  await act(async () => { await mockListFilterProfiles.mock.results[0].value })
}

/** Drops `files` on the card, through its file input. */
function drop(files: File[]) {
  const input = screen.getByTestId('create-file-dropzone').querySelector('input[type="file"]')!
  fireEvent.change(input, { target: { files } })
}

describe('ProjectCreateFilesCard — filter profiles', () => {
  it('uploads straight away when the format has one configuration', async () => {
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue([...builtins, profile(6, 'markdown', 'Default', 'builtin:markdown-default@1')])
    mockUploadFile.mockResolvedValue({ data: {} })
    renderCard()
    await profilesLoaded()

    drop([new File(['# Hi'], 'notes.md')])
    await waitFor(() => expect(mockUploadFile).toHaveBeenCalledOnce())
    expect(screen.queryByTestId('upload-filter-dialog')).toBeNull()
    expect(mockUploadFile.mock.calls[0][3].filterProfileId).toBeUndefined()
  })

  // As on the project page: built-in alternatives, such as Plain text
  // strings, are a choice too.
  it('asks when the format has only built-ins, more than one', async () => {
    const user = userEvent.setup()
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue(builtins)
    mockUploadFile.mockResolvedValue({ data: {} })
    renderCard()
    await profilesLoaded()

    drop([new File(['{}'], 'strings.json')])
    const picker = await screen.findByTestId('upload-filter-strings.json')
    await waitFor(() => expect(picker).toHaveTextContent('Default'))
    await user.click(picker)
    await user.click(screen.getByTestId('upload-filter-strings.json-option-2'))
    await user.click(screen.getByTestId('upload-filter-confirm'))
    await waitFor(() => expect(mockUploadFile).toHaveBeenCalledOnce())
    expect(mockUploadFile.mock.calls[0][3]).toMatchObject({ filterProfileId: 2 })
  })

  it("asks when the org has its own profile, starting from the draft's stored choice, and sends a changed one", async () => {
    const user = userEvent.setup()
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue([...builtins, profile(70, 'json_i18n', 'App strings')])
    mockUploadFile.mockResolvedValue({ data: {} })
    renderCard([{ format: 'json_i18n', id: 2, name: 'Plain text strings' }])
    await profilesLoaded()

    drop([new File(['{}'], 'strings.json')])
    const picker = await screen.findByTestId('upload-filter-strings.json')
    await waitFor(() => expect(picker).toHaveTextContent('Plain text strings'))
    expect(mockUploadFile).not.toHaveBeenCalled()

    await user.click(picker)
    await user.click(screen.getByTestId('upload-filter-strings.json-option-70'))
    await user.click(screen.getByTestId('upload-filter-confirm'))
    await waitFor(() => expect(mockUploadFile).toHaveBeenCalledOnce())
    expect(mockUploadFile.mock.calls[0][0]).toBe(5)
    expect(mockUploadFile.mock.calls[0][3]).toMatchObject({ filterProfileId: 70 })
  })

  // An .htm file may be a MadCap Flare topic: the org's own Flare
  // configuration is a pick for it even with no HTML configuration of its own.
  it('asks for a Flare topic when the org has its own Flare configuration', async () => {
    const user = userEvent.setup()
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue([
      profile(4, 'html', 'Default', 'builtin:html-default@1'),
      profile(5, 'flare', 'Default', 'builtin:flare-default@1'),
      profile(90, 'flare', 'Topics only'),
    ])
    mockUploadFile.mockResolvedValue({ data: {} })
    renderCard()
    await profilesLoaded()

    mockInspectMarkup.mockResolvedValue({ format: 'flare', tracked_changes: false })
    drop([new File([TOPIC], 'Install.htm')])
    const picker = await screen.findByTestId('upload-filter-Install.htm')
    await waitFor(() => expect(picker).toHaveAccessibleName('MadCap Flare file configuration of Install.htm'))
    await user.click(picker)
    await user.click(screen.getByTestId('upload-filter-Install.htm-option-90'))
    await user.click(screen.getByTestId('upload-filter-confirm'))
    await waitFor(() => expect(mockUploadFile).toHaveBeenCalledOnce())
    expect(mockUploadFile.mock.calls[0][3]).toMatchObject({ filterProfileId: 90 })
  })

  // The server says what an .htm file is: a web page is not asked about the
  // org's Flare configurations.
  it("uploads a web page straight away when only Flare has configurations of the org's own", async () => {
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue([profile(4, 'html', 'Default', 'builtin:html-default@1'), profile(90, 'flare', 'Topics only')])
    mockInspectMarkup.mockResolvedValue({ format: 'html', tracked_changes: false })
    mockUploadFile.mockResolvedValue({ data: {} })
    renderCard()
    await profilesLoaded()

    drop([new File(['<html />'], 'Hours.htm')])
    await waitFor(() => expect(mockUploadFile).toHaveBeenCalledOnce())
    expect(screen.queryByTestId('upload-filter-dialog')).toBeNull()
    // A page that never names MadCap is not sent to be inspected.
    expect(mockInspectMarkup).not.toHaveBeenCalled()
  })

  it("asks what to do with a Flare file's tracked changes, and sends the answer", async () => {
    const user = userEvent.setup()
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue(builtins)
    mockInspectMarkup.mockResolvedValue({ format: 'flare', tracked_changes: true })
    mockUploadFile.mockResolvedValue({ data: {} })
    renderCard()
    await profilesLoaded()

    const pump = new File([TOPIC], 'Pump.htm')
    const warning = new File([TOPIC], 'Warning.flsnp')
    drop([pump, warning])
    await screen.findByTestId('upload-tracked-changes')
    expect(mockUploadFile).not.toHaveBeenCalled()
    expect(screen.getByTestId('upload-filter-confirm')).toHaveAttribute('aria-disabled', 'true')
    await user.click(screen.getByTestId('upload-tracked-changes-Pump.htm-accept'))
    expect(screen.getByTestId('upload-filter-confirm')).toHaveAttribute('aria-disabled', 'true')
    await user.click(screen.getByTestId('upload-tracked-changes-Warning.flsnp-skip'))
    await user.click(screen.getByTestId('upload-filter-confirm'))

    await waitFor(() => expect(mockUploadFile).toHaveBeenCalledOnce())
    expect(mockUploadFile.mock.calls[0][1]).toBe(pump)
    expect(mockUploadFile.mock.calls[0][3]).toMatchObject({ acceptTrackedChanges: true })
  })

  // A file the server could not read opens the dialog, which waits for a
  // retry: the file never uploads without being checked.
  it('asks for a Flare file the server could not read, and uploads it after a retry', async () => {
    const user = userEvent.setup()
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue(builtins)
    let down = true
    mockInspectMarkup.mockImplementation(() => (down ? Promise.reject(new Error('network down')) : Promise.resolve({ format: 'flare', tracked_changes: false })))
    mockUploadFile.mockResolvedValue({ data: {} })
    renderCard()
    await profilesLoaded()

    drop([new File([TOPIC], 'Install.htm')])
    const retry = await screen.findByRole('button', { name: 'Retry' }, { timeout: 5000 })
    expect(mockUploadFile).not.toHaveBeenCalled()
    expect(screen.getByTestId('upload-filter-confirm')).toHaveAttribute('aria-disabled', 'true')
    down = false
    await user.click(retry)
    await waitFor(() => expect(screen.getByTestId('upload-filter-confirm')).not.toHaveAttribute('aria-disabled'))
    await user.click(screen.getByTestId('upload-filter-confirm'))
    await waitFor(() => expect(mockUploadFile).toHaveBeenCalledOnce())
  })

  // A file dropped before the org's profiles have loaded still asks: the
  // card waits for them instead of reading an empty list as "none".
  it('asks for a file dropped while the profiles are still loading', async () => {
    mockListFiles.mockResolvedValue(page(1, 0, false))
    let resolveProfiles: (v: unknown) => void = () => {}
    mockListFilterProfiles.mockReturnValue(new Promise(resolve => { resolveProfiles = resolve }))
    mockUploadFile.mockResolvedValue({ data: {} })
    renderCard()

    drop([new File(['{}'], 'strings.json')])
    await act(async () => { resolveProfiles([...builtins, profile(70, 'json_i18n', 'App strings')]) })
    expect(await screen.findByTestId('upload-filter-dialog')).toBeInTheDocument()
    expect(mockUploadFile).not.toHaveBeenCalled()
  })

  // Only a pick the user changed is sent: a .xml may be Android string
  // resources, which have no filter profiles, and the preselected XML
  // Default means nothing for one.
  it('sends no pick for a file whose profile was left as preselected', async () => {
    const user = userEvent.setup()
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue([...builtins, profile(3, 'xml', 'Default', 'builtin:xml-default@1'), profile(80, 'xml', 'Docs XML')])
    mockUploadFile.mockResolvedValue({ data: {} })
    mockInspectXMLLimit.mockResolvedValue({ candidates: [] })
    renderCard()
    await profilesLoaded()

    drop([new File(['<resources/>'], 'strings.xml')])
    await screen.findByTestId('upload-filter-dialog')
    await user.click(screen.getByTestId('upload-filter-confirm'))
    await waitFor(() => expect(mockUploadFile).toHaveBeenCalledOnce())
    expect(mockUploadFile.mock.calls[0][3].filterProfileId).toBeUndefined()
  })

  it('says so when the draft cannot be saved, and uploads nothing', async () => {
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue(builtins)
    renderCard(undefined, () => Promise.reject(new Error('offline')))
    await profilesLoaded()

    drop([new File(['{}'], 'strings.json')])
    await waitFor(() => expect(mockToastError).toHaveBeenCalledWith(expect.stringContaining('offline')))
    expect(mockUploadFile).not.toHaveBeenCalled()
  })

  // The dialog would show the Default while the server reads the file with the
  // draft's own choice: it says what failed instead of guessing.
  it("says so when the draft's settings cannot be read, and asks and uploads nothing", async () => {
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue(builtins)
    renderCard()
    mockGetProjectSettings.mockRejectedValue(new Error('settings offline'))
    await profilesLoaded()

    drop([new File(['{}'], 'strings.json')])
    await waitFor(() => expect(mockToastError).toHaveBeenCalledWith(expect.stringContaining('settings offline')))
    expect(screen.queryByTestId('upload-filter-dialog')).toBeNull()
    expect(mockUploadFile).not.toHaveBeenCalled()
  })

  it('uploads nothing when the question is cancelled', async () => {
    const user = userEvent.setup()
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue([...builtins, profile(70, 'json_i18n', 'App strings')])
    renderCard()
    await profilesLoaded()

    drop([new File(['{}'], 'strings.json')])
    await screen.findByTestId('upload-filter-dialog')
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByTestId('upload-filter-dialog')).toBeNull())
    expect(mockUploadFile).not.toHaveBeenCalled()
  })
})

describe('ProjectCreateFilesCard — XML character limit', () => {
  const maxlen = { kind: 'attribute', name: 'maxlen' }

  it('asks where the limit is for an .xml with a likely limit, and uploads with the answer', async () => {
    const user = userEvent.setup()
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue(builtins)
    mockUploadFile.mockResolvedValue({ data: {} })
    mockInspectXMLLimit.mockResolvedValue({
      candidates: [{ ...maxlen, count: 2, samples: ['30', '45'], likely: true }, { kind: 'attribute', name: 'id', count: 2, samples: ['1'], likely: false }],
      suggested: maxlen,
    })
    renderCard()
    await profilesLoaded()

    drop([new File(['<strings/>'], 'strings.xml')])
    const dialog = await screen.findByTestId('xml-limit-dialog')
    expect(dialog).toHaveTextContent('Character limit')
    expect(dialog).toHaveTextContent('strings.xml may store a character limit for its texts.')
    // The suggestion is chosen already.
    expect(screen.getByTestId('xml-limit')).toHaveTextContent('maxlen')
    expect(mockUploadFile).not.toHaveBeenCalled()

    await user.click(screen.getByTestId('xml-limit-submit'))
    await waitFor(() => expect(mockUploadFile).toHaveBeenCalledOnce())
    expect(mockUploadFile.mock.calls[0][3]).toMatchObject({ xmlLimit: maxlen })
    await waitFor(() => expect(screen.queryByTestId('xml-limit-dialog')).toBeNull())
  })

  it('uploads with no limit when the uploader picks None', async () => {
    const user = userEvent.setup()
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue(builtins)
    mockUploadFile.mockResolvedValue({ data: {} })
    mockInspectXMLLimit.mockResolvedValue({ candidates: [{ ...maxlen, count: 2, samples: ['30'], likely: true }], suggested: maxlen })
    renderCard()
    await profilesLoaded()

    drop([new File(['<strings/>'], 'strings.xml')])
    await screen.findByTestId('xml-limit-dialog')
    await user.click(screen.getByTestId('xml-limit'))
    await user.click(screen.getByTestId('xml-limit-option-'))
    await user.click(screen.getByTestId('xml-limit-submit'))
    await waitFor(() => expect(mockUploadFile).toHaveBeenCalledOnce())
    expect(mockUploadFile.mock.calls[0][3].xmlLimit).toEqual({ kind: '', name: '' })
  })

  it('uploads nothing when the question is cancelled', async () => {
    const user = userEvent.setup()
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue(builtins)
    mockInspectXMLLimit.mockResolvedValue({ candidates: [{ ...maxlen, count: 2, samples: ['30'], likely: true }], suggested: maxlen })
    renderCard()
    await profilesLoaded()

    drop([new File(['<strings/>'], 'strings.xml')])
    await screen.findByTestId('xml-limit-dialog')
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByTestId('xml-limit-dialog')).toBeNull())
    expect(mockUploadFile).not.toHaveBeenCalled()
  })

  // No extra step: an .xml whose only numbers sit under a name such as id
  // uploads straight away.
  it('uploads an .xml with no likely limit without asking', async () => {
    mockListFiles.mockResolvedValue(page(1, 0, false))
    mockListFilterProfiles.mockResolvedValue(builtins)
    mockUploadFile.mockResolvedValue({ data: {} })
    mockInspectXMLLimit.mockResolvedValue({ candidates: [{ kind: 'attribute', name: 'id', count: 2, samples: ['1', '2'], likely: false }] })
    renderCard()
    await profilesLoaded()

    drop([new File(['<strings/>'], 'strings.xml')])
    await waitFor(() => expect(mockUploadFile).toHaveBeenCalledOnce())
    expect(screen.queryByTestId('xml-limit-dialog')).toBeNull()
    expect(mockUploadFile.mock.calls[0][3].xmlLimit).toBeUndefined()
  })

  it('offers the character limit on a generic XML file\'s row only', async () => {
    mockListFiles.mockResolvedValue({
      data: [{ ...file(1), name: 'strings.xml', format: 'xml' }, { ...file(2), name: 'android.xml', format: 'android_xml' }, file(3)],
      cursor: 0, has_more: false, total: 3,
    })
    mockListFilterProfiles.mockResolvedValue(builtins)
    renderCard()

    expect(await screen.findByTestId('create-file-xml-limit-1')).toHaveAccessibleName('Character limit of strings.xml')
    expect(screen.queryByTestId('create-file-xml-limit-2')).toBeNull()
    expect(screen.queryByTestId('create-file-xml-limit-3')).toBeNull()
  })
})
