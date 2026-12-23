import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup, waitFor, fireEvent, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { PortalConfig, PortalFileResult, PortalLanguageResult, PortalRequest, PortalSetup } from '@/api'

const toast = vi.hoisted(() => Object.assign(vi.fn(), { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() }))
vi.mock('sonner', async (importOriginal) => ({ ...(await importOriginal<object>()), toast }))
vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

const api = vi.hoisted(() => ({
  getPortalConfig: vi.fn(),
  listPortalSetups: vi.fn(),
  getPortalRequest: vi.fn(),
  listPortalRequests: vi.fn(),
  createPortalRequest: vi.fn(),
  addPortalFiles: vi.fn(),
  sendPortalDraft: vi.fn(),
  getPortalDraft: vi.fn(),
  deletePortalRequest: vi.fn(),
  renamePortalRequest: vi.fn(),
  downloadPortalResult: vi.fn(),
  translatePortalText: vi.fn(),
  getMe: vi.fn(),
  listLanguages: vi.fn(),
}))
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

import { setPortalHost } from '@/lib/portal-host'
import PortalPage from './PortalPage'
import { NO_TEXT_SETUP_MESSAGE } from './PortalForm'

const config: PortalConfig = {
  ready: true,
  max_text_chars: 100, max_file_bytes: 1024 * 1024, max_targets: 2, max_files: 3, max_send_bytes: 3 * 1024 * 1024, last_setup_id: 9, file_endings: [],
}
const setups: PortalSetup[] = [
  { id: 1, name: 'General', is_default: true, kind: 'ai', automated: true, text: true, engines: [{ provider: 'deepl', name: 'DeepL' }], source_language: 'en', target_languages: ['de', 'fr'] },
  { id: 2, name: 'Legal', is_default: false, kind: 'ai', automated: true, text: true, engines: [], source_language: '', target_languages: [] },
]
// A workflow a person works: files only.
const reviewed: PortalSetup = { id: 3, name: 'Reviewed', is_default: false, kind: 'human', automated: false, text: false, engines: [], source_language: '', target_languages: [] }
const me = (role: string) => ({ id: 3, tenant_id: 1, email: 'rita@example.com', name: 'Rita', role, needs_org_selection: false })
const file = (id: number, name: string, languages: PortalLanguageResult[] = [{ language: 'de', status: 'done', job_id: 11 }]): PortalFileResult => ({
  id, name, word_count: 2, tm_words: 0, tm_percent: 0, languages,
})
const request = (over: Partial<PortalRequest> = {}): PortalRequest => ({
  id: 5, name: 'hello.txt', renamed: false, created_at: '2026-11-09T10:00:00Z', setup_id: 1,
  source_language: 'en', target_languages: ['de'], status: 'done', progress: 100, word_count: 2, tm_words: 0, tm_percent: 0,
  files: [file(51, 'hello.txt')], ...over,
})

function renderPage(path = '/portal') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}><PortalPage /></MemoryRouter>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  Object.values(api).forEach(f => f.mockReset())
  for (const f of [toast, toast.success, toast.error, toast.info, toast.warning]) f.mockReset()
  api.getPortalConfig.mockResolvedValue(config)
  api.listPortalSetups.mockResolvedValue(setups)
  api.listPortalRequests.mockResolvedValue([])
  api.getPortalDraft.mockResolvedValue(null)
  api.listLanguages.mockResolvedValue([{ code: 'en', name: 'English' }, { code: 'de', name: 'German' }, { code: 'fr', name: 'French' }])
  api.getMe.mockResolvedValue(me('customer'))
  localStorage.clear()
})
afterEach(cleanup)

describe('PortalPage', () => {
  it.each(['project_manager', 'customer'])('tells a %s the portal is not set up, with no form and no set-up link', async role => {
    api.getPortalConfig.mockResolvedValue({ ...config, ready: false })
    api.getMe.mockResolvedValue({ id: 3, tenant_id: 1, email: 'rita@example.com', name: 'Rita', role, needs_org_selection: false })
    renderPage()
    expect(await screen.findByText(/The translation portal is not set up yet\. Ask your admin\./)).toBeVisible()
    expect(screen.queryByTestId('portal-form')).toBeNull()
    expect(api.listPortalSetups).not.toHaveBeenCalled()
    expect(screen.getByRole('link', { name: /^What the portal does/ })).toHaveAttribute('href', '/docs/guides/translation-portal')
    expect(screen.getByRole('link', { name: /^What the portal does/ })).toHaveAttribute('target', '_blank')
    expect(screen.queryByRole('link', { name: 'Set up the portal' })).toBeNull()
  })

  it('waits for the account before saying who can set the portal up', async () => {
    api.getPortalConfig.mockResolvedValue({ ...config, ready: false })
    api.getMe.mockReturnValue(new Promise(() => {}))
    renderPage()
    await waitFor(() => expect(api.getPortalConfig).toHaveBeenCalled())
    await new Promise(r => setTimeout(r, 50))
    expect(screen.queryByText(/not set up yet/)).toBeNull()
  })

  it('says the account could not load instead of guessing the role', async () => {
    api.getPortalConfig.mockResolvedValue({ ...config, ready: false })
    api.getMe.mockRejectedValue(new Error('boom'))
    renderPage()
    expect(await screen.findByText(/your account/i)).toBeVisible()
    expect(screen.queryByText(/not set up yet/)).toBeNull()
  })

  it.each(['owner', 'admin'])('sends an %s to set the portal up', async role => {
    api.getPortalConfig.mockResolvedValue({ ...config, ready: false })
    api.getMe.mockResolvedValue({ id: 3, tenant_id: 1, email: 'rita@example.com', name: 'Rita', role, needs_org_selection: false })
    renderPage()
    expect(await screen.findByText(/Add a portal setup to start translating\./)).toBeVisible()
    expect(screen.getByRole('link', { name: 'Set up the portal' })).toHaveAttribute('href', '/portal/settings')
    // The tab row is there before the portal is set up, too.
    expect(screen.getByRole('link', { name: 'Settings' })).toHaveAttribute('href', '/portal/settings')
    expect(screen.getByRole('link', { name: /^What the portal does/ })).toHaveAttribute('href', '/docs/guides/translation-portal')
    expect(screen.getByRole('link', { name: /^What the portal does/ })).toHaveAttribute('target', '_blank')
  })

  it.each(['owner', 'admin'])('gives an %s the Translate and Settings tabs, Translate marked', async role => {
    api.getMe.mockResolvedValue(me(role))
    renderPage()
    await screen.findByTestId('portal-setup')
    const tabs = screen.getByRole('navigation', { name: 'Section' })
    expect([...tabs.querySelectorAll('a')].map(a => [a.textContent, a.getAttribute('href')])).toEqual([
      ['Translate', '/portal'],
      ['Settings', '/portal/settings'],
    ])
    expect(within(tabs).getByRole('link', { name: 'Translate' })).toHaveAttribute('aria-current', 'page')
  })

  it.each(['project_manager', 'customer'])('shows a %s no tab row: the settings are for owners and admins', async role => {
    api.getMe.mockResolvedValue(me(role))
    renderPage()
    await screen.findByTestId('portal-setup')
    expect(screen.queryByRole('navigation', { name: 'Section' })).toBeNull()
  })

  it('starts on the org default with its template languages, and translates the text on Enter', async () => {
    api.translatePortalText.mockResolvedValue({
      source_language: 'en', setup_id: 1, word_count: 2,
      translations: [{ language: 'de', status: 'done', text: 'Hallo Welt' }],
    })
    renderPage()

    const setup = await screen.findByTestId('portal-setup')
    await waitFor(() => expect(setup).toHaveValue('1'))
    // General's template brings its source and targets; the user may change them.
    await waitFor(() => expect(screen.getByTestId('portal-targets')).toHaveValue('de,fr'))
    expect(screen.getByTestId('portal-source')).toHaveValue('en')
    fireEvent.change(screen.getByTestId('portal-targets'), { target: { value: 'de' } })
    // Shift+Enter is a new line; Enter translates. No Translate button.
    await userEvent.type(screen.getByTestId('portal-text'), 'Hello{Shift>}{Enter}{/Shift}world')
    expect(api.translatePortalText).not.toHaveBeenCalled()
    expect(screen.getByTestId('portal-text-count')).toHaveTextContent('11 / 100 characters')
    expect(screen.queryByRole('button', { name: 'Translate' })).toBeNull()
    await userEvent.type(screen.getByTestId('portal-text'), '{Enter}')

    await waitFor(() => expect(api.translatePortalText).toHaveBeenCalledWith({ source: 'en', targets: ['de'], setup_id: 1, text: 'Hello\nworld' }))
    expect(api.createPortalRequest).not.toHaveBeenCalled()
    expect(await screen.findByTestId('portal-text-translation-de')).toHaveValue('Hallo Welt')
    expect(screen.getByTestId('portal-text-copy-de')).toHaveTextContent('Copy')
    // Nothing is kept in the browser.
    expect(Object.keys(localStorage).filter(k => k.includes('portal'))).toEqual([])
  })

  it("offers the setup's own languages, or every language, and drops what a new setup does not take", async () => {
    renderPage()
    const setup = await screen.findByTestId('portal-setup')
    await waitFor(() => expect(setup).toHaveValue('1'))
    const source = screen.getByTestId('portal-source')
    const optionValues = (el: HTMLElement) => Array.from(el.querySelectorAll('option')).map(o => o.value).filter(Boolean)
    await waitFor(() => expect(source).toHaveValue('en'))
    expect(optionValues(source)).toEqual(['en'])

    // Legal's template has no languages: every language is offered.
    await userEvent.selectOptions(setup, '2')
    await waitFor(() => expect(optionValues(source)).toEqual(['en', 'de', 'fr']))
    await userEvent.selectOptions(source, 'de')
    fireEvent.change(screen.getByTestId('portal-targets'), { target: { value: 'fr,en' } })

    // Back on General: its own languages come back.
    await userEvent.selectOptions(setup, '1')
    await waitFor(() => expect(source).toHaveValue('en'))
    expect(screen.getByTestId('portal-targets')).toHaveValue('de,fr')
  })

  it("offers the organization's extra file endings in Add files", async () => {
    api.getPortalConfig.mockResolvedValue({ ...config, file_endings: ['.arb'] })
    renderPage()
    const accept = (await screen.findByTestId('portal-files-input')).getAttribute('accept')?.split(',')
    expect(accept).toEqual(expect.arrayContaining(['.json', '.arb']))
  })

  it('refuses a text over the limit before it reaches the server', async () => {
    renderPage()
    await waitFor(() => expect(screen.getByTestId('portal-targets')).toHaveValue('de,fr'))
    fireEvent.change(screen.getByTestId('portal-text'), { target: { value: 'x'.repeat(101) } })
    await userEvent.type(screen.getByTestId('portal-text'), '{Enter}')
    expect(await screen.findByText('The text is longer than 100 characters; add it as a file')).toBeVisible()
    expect(api.translatePortalText).not.toHaveBeenCalled()
  })

  it('opens a finished file request with a Download per language', async () => {
    api.getPortalRequest.mockResolvedValue(request())
    renderPage('/portal?request=5')

    // Icon buttons on each language, named for the file it downloads as.
    const download = await screen.findByRole('button', { name: 'Download de hello.txt' })
    expect(download).toHaveAttribute('data-testid', 'portal-result-download-51-de')
    const edit = screen.getByTestId('portal-result-edit-51-de')
    expect(edit).toHaveAccessibleName('Open de hello.txt in editor')
    expect(edit).toHaveAttribute('href', '/projects/5/jobs/11/edit')
    // Download first, then Open in editor.
    expect(download.compareDocumentPosition(edit) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    // A finished language shows neither a state nor the name of the file it
    // downloads as; the project says Completed once.
    const row = screen.getByTestId('portal-result-lang-51-de')
    expect(row).not.toHaveTextContent(/Download|Open in editor|Completed|hello\.txt/)
    expect(within(screen.getByTestId('portal-result')).getAllByText('Completed')).toHaveLength(1)
  })

  it('keeps Download and Open in editor on a language reopened in the editor, and disables them while it runs', async () => {
    const editing = request({ status: 'editing', files: [file(51, 'hello.txt', [{ language: 'de', status: 'editing', job_id: 11 }, { language: 'fr', status: 'running', job_id: 12 }])] })
    api.getPortalRequest.mockResolvedValue(editing)
    renderPage('/portal?request=5')

    expect(await screen.findByTestId('portal-result-download-51-de')).not.toHaveAttribute('aria-disabled')
    expect(screen.getByTestId('portal-result-edit-51-de')).toHaveAttribute('href', '/projects/5/jobs/11/edit')
    expect(screen.getByTestId('portal-result-lang-51-de')).toHaveTextContent('Editing')
    expect(screen.getByTestId('portal-result-lang-51-fr')).toHaveTextContent('In progress')
    expect(screen.getByTestId('portal-result-download-51-fr')).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByTestId('portal-result-edit-51-fr')).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByTestId('portal-result-edit-51-fr')).not.toHaveAttribute('href')
    await userEvent.click(screen.getByTestId('portal-result-download-51-fr'))
    expect(api.downloadPortalResult).not.toHaveBeenCalled()
  })

  it('sends files the moment they are dropped, as one request, and keeps the box as it was', async () => {
    const sent = request({ id: 11, name: 'a.txt + 1 more', status: 'running', target_languages: ['de', 'fr'], files: [
      file(111, 'a.txt', [{ language: 'de', status: 'running', job_id: 21 }]),
      file(112, 'b.txt', [{ language: 'de', status: 'done', job_id: 22 }]),
    ] })
    api.createPortalRequest.mockResolvedValue(sent)
    api.getPortalRequest.mockResolvedValue(sent)
    renderPage()
    await waitFor(() => expect(screen.getByTestId('portal-targets')).toHaveValue('de,fr'))
    await userEvent.type(screen.getByTestId('portal-text'), 'Kept words')

    const a = new File(['one'], 'a.txt', { type: 'text/plain' })
    const b = new File(['two'], 'b.txt', { type: 'text/plain' })
    fireEvent.drop(screen.getByTestId('portal-text'), { dataTransfer: { files: [a, b], types: ['Files'] } })

    await waitFor(() => expect(api.createPortalRequest).toHaveBeenCalledTimes(1))
    expect(api.createPortalRequest.mock.calls[0][0]).toMatchObject({ source: 'en', targets: ['de', 'fr'], setup_id: 1 })
    expect(api.createPortalRequest.mock.calls[0][0].files.map((f: File) => f.name)).toEqual(['a.txt', 'b.txt'])
    expect(api.translatePortalText).not.toHaveBeenCalled()
    expect(await screen.findAllByTestId('portal-result')).toHaveLength(1)
    // The new request is outlined; the box is back to the text, as it was.
    expect(screen.getByTestId('portal-result-frame')).toHaveAttribute('data-newest', 'true')
    expect(screen.getByTestId('portal-text')).toHaveValue('Kept words')
    expect(screen.getByTestId('portal-files')).toBeVisible()
    expect(screen.queryByText(/Each file is translated on its own/)).toBeNull()
    // The languages first, then each file, closed, with its own state.
    expect(screen.getByTestId('portal-project-languages')).toHaveTextContent(/EN.*DE.*FR/i)
    expect(screen.getAllByTestId('portal-result-file').map(f => f.textContent)).toEqual([expect.stringContaining('a.txt'), expect.stringContaining('b.txt')])
    expect(screen.getByTestId('portal-file-status-111')).toHaveTextContent('In progress')
    expect(screen.getByTestId('portal-file-status-112')).toHaveTextContent('Completed')
    expect(screen.queryByTestId('portal-result-lang-112-de')).toBeNull()
    // Opening a file shows its languages: b.txt downloads, a.txt waits.
    await userEvent.click(screen.getByTestId('portal-file-toggle-112'))
    await userEvent.click(screen.getByTestId('portal-file-toggle-111'))
    expect(screen.getByTestId('portal-result-download-112-de')).not.toHaveAttribute('aria-disabled')
    expect(screen.getByTestId('portal-result-download-111-de')).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByTestId('portal-result-download-all')).toHaveAttribute('aria-disabled', 'true')
  })

  it('adds the next files to the request open above while the workflow and languages match', async () => {
    const open = request({ id: 5, target_languages: ['de', 'fr'] })
    const grown = request({ id: 5, name: 'hello.txt + 1 more', status: 'running', target_languages: ['de', 'fr'],
      files: [file(51, 'hello.txt'), file(52, 'more.txt', [{ language: 'de', status: 'running', job_id: 13 }])] })
    api.getPortalRequest.mockResolvedValue(open)
    api.addPortalFiles.mockResolvedValue(grown)
    renderPage('/portal?request=5')
    await screen.findByTestId('portal-result')
    await waitFor(() => expect(screen.getByTestId('portal-targets')).toHaveValue('de,fr'))

    await userEvent.upload(screen.getByTestId('portal-files-input'), [new File(['x'], 'more.txt', { type: 'text/plain' })])
    await waitFor(() => expect(api.addPortalFiles).toHaveBeenCalledWith(5, [expect.objectContaining({ name: 'more.txt' })]))
    expect(api.createPortalRequest).not.toHaveBeenCalled()

    // Other languages: a new request.
    api.createPortalRequest.mockResolvedValue(request({ id: 6, name: 'other.txt' }))
    fireEvent.change(screen.getByTestId('portal-targets'), { target: { value: 'de' } })
    await userEvent.upload(screen.getByTestId('portal-files-input'), [new File(['y'], 'other.txt', { type: 'text/plain' })])
    await waitFor(() => expect(api.createPortalRequest).toHaveBeenCalledTimes(1))
    expect(api.addPortalFiles).toHaveBeenCalledTimes(1)
  })

  it('keeps files sent before the languages as a draft, and sends it once the targets are picked', async () => {
    const draft = request({ id: 30, name: 'a.txt', status: 'draft', setup_id: 2, source_language: 'en', target_languages: [],
      progress: 0, files: [{ id: 301, name: 'a.txt', word_count: 145, tm_words: 0, tm_percent: 0, languages: [] }] })
    api.createPortalRequest.mockResolvedValue(draft)
    api.sendPortalDraft.mockResolvedValue(request({ id: 30, name: 'a.txt', status: 'running', setup_id: 2 }))
    api.getPortalRequest.mockResolvedValue(request({ id: 30, name: 'a.txt', status: 'running', setup_id: 2 }))
    renderPage()
    // Legal's template has no languages; the user has not picked targets.
    const setup = await screen.findByTestId('portal-setup')
    await userEvent.selectOptions(setup, '2')
    await userEvent.selectOptions(screen.getByTestId('portal-source'), 'en')
    fireEvent.change(screen.getByTestId('portal-targets'), { target: { value: '' } })

    api.getPortalDraft.mockResolvedValue(draft)
    await userEvent.upload(screen.getByTestId('portal-files-input'), [new File(['x'], 'a.txt', { type: 'text/plain' })])
    await waitFor(() => expect(api.createPortalRequest).toHaveBeenCalledWith(expect.objectContaining({ source: 'en', targets: [], setup_id: 2 })))
    // The draft's file shows with its words, the workflow is held, and nothing runs yet.
    expect(await screen.findByTestId('portal-draft-file')).toHaveTextContent('145 words')
    expect(screen.getByTestId('portal-setup')).toBeDisabled()
    // A gentle hint, not a red error: the files wait for the languages.
    expect(await screen.findByTestId('portal-draft-hint')).toBeVisible()
    expect(screen.queryByText('Pick at least one target language')).toBeNull()
    expect(api.sendPortalDraft).not.toHaveBeenCalled()

    api.getPortalDraft.mockResolvedValue(null)
    fireEvent.change(screen.getByTestId('portal-targets'), { target: { value: 'de' } })
    await waitFor(() => expect(api.sendPortalDraft).toHaveBeenCalledWith(30, { source: 'en', targets: ['de'], setup_id: 2 }))
    expect(api.sendPortalDraft).toHaveBeenCalledTimes(1)
    expect(await screen.findByTestId('portal-result')).toBeVisible()
  })

  it('shows the draft left from before a reload, and removes it with one click', async () => {
    const draft = request({ id: 30, name: 'a.txt', status: 'draft', setup_id: 2, target_languages: [],
      files: [{ id: 301, name: 'a.txt', word_count: 3, tm_words: 0, tm_percent: 0, languages: [] }] })
    api.getPortalDraft.mockResolvedValue(draft)
    api.deletePortalRequest.mockResolvedValue(undefined)
    renderPage()
    expect(await screen.findByTestId('portal-draft-file')).toHaveTextContent('a.txt')
    await waitFor(() => expect(screen.getByTestId('portal-setup')).toHaveValue('2'))

    api.getPortalDraft.mockResolvedValue(null)
    await userEvent.click(screen.getByTestId('portal-clear-files'))
    await waitFor(() => expect(api.deletePortalRequest).toHaveBeenCalledWith(30))
    expect(await screen.findByTestId('portal-text')).toBeVisible()
    // Only the files went; the toast says so, not that a project was deleted.
    expect(toast.success).toHaveBeenCalledWith('Files removed')
  })

  it('after a reload, a draft waits for targets the user picks, never the template\'s', async () => {
    // General's template is en → de, fr; the draft was left with none picked.
    const draft = request({ id: 31, name: 'a.txt', status: 'draft', setup_id: 1, source_language: 'en', target_languages: [],
      files: [{ id: 311, name: 'a.txt', word_count: 3, tm_words: 0, tm_percent: 0, languages: [] }] })
    api.getPortalDraft.mockResolvedValue(draft)
    api.sendPortalDraft.mockResolvedValue(request({ id: 31, status: 'running' }))
    api.getPortalRequest.mockResolvedValue(request({ id: 31, status: 'running' }))
    renderPage()
    expect(await screen.findByTestId('portal-draft-file')).toHaveTextContent('a.txt')
    await waitFor(() => expect(screen.getByTestId('portal-source')).toHaveValue('en'))
    expect(screen.getByTestId('portal-targets')).toHaveValue('')
    // Past a render or two: nothing went out on its own.
    await new Promise(r => setTimeout(r, 50))
    expect(api.sendPortalDraft).not.toHaveBeenCalled()

    api.getPortalDraft.mockResolvedValue(null)
    fireEvent.change(screen.getByTestId('portal-targets'), { target: { value: 'fr' } })
    await waitFor(() => expect(api.sendPortalDraft).toHaveBeenCalledWith(31, { source: 'en', targets: ['fr'], setup_id: 1 }))
    expect(api.sendPortalDraft).toHaveBeenCalledTimes(1)
  })

  it('opens the request the server made and names the file it left out', async () => {
    const made = request({ id: 21, name: 'ok.txt', files: [file(211, 'ok.txt')], not_sent: [{ name: 'bad.txt', error: 'the file could not be stored' }] })
    api.createPortalRequest.mockResolvedValue(made)
    api.getPortalRequest.mockResolvedValue(made)
    renderPage()
    await waitFor(() => expect(screen.getByTestId('portal-targets')).toHaveValue('de,fr'))
    await userEvent.upload(screen.getByTestId('portal-files-input'), [
      new File(['x'], 'ok.txt', { type: 'text/plain' }),
      new File(['y'], 'bad.txt', { type: 'text/plain' }),
    ])

    expect(await screen.findByTestId('portal-error')).toHaveTextContent('Not sent: bad.txt: the file could not be stored')
    expect(await screen.findAllByTestId('portal-result')).toHaveLength(1)
  })

  it('warns only once the user sends more files than a request holds, and sends the ones that fit', async () => {
    api.createPortalRequest.mockResolvedValue(request({ id: 22 }))
    api.getPortalRequest.mockResolvedValue(request({ id: 22 }))
    renderPage()
    await waitFor(() => expect(screen.getByTestId('portal-targets')).toHaveValue('de,fr'))
    expect(screen.queryByText(/Up to 3 files/)).toBeNull()
    await userEvent.upload(screen.getByTestId('portal-files-input'),
      ['a', 'b', 'c', 'd'].map(n => new File([n], `${n}.txt`, { type: 'text/plain' })))

    expect(await screen.findByTestId('portal-warning')).toHaveTextContent('A project holds at most 3 files. 1 of these files were left out.')
    await waitFor(() => expect(api.createPortalRequest).toHaveBeenCalledTimes(1))
    expect(api.createPortalRequest.mock.calls[0][0].files).toHaveLength(3)
  })

  it('counts the words once per target language, and the translation memory share once done', async () => {
    api.getPortalRequest.mockResolvedValue(request({
      word_count: 145, tm_words: 116, tm_percent: 40, target_languages: ['de', 'fr'],
      files: [{ ...file(51, 'hello.txt', [{ language: 'de', status: 'done', job_id: 11 }, { language: 'fr', status: 'done', job_id: 12 }]), word_count: 145 }],
    }))
    renderPage('/portal?request=5')
    expect(await screen.findByTestId('portal-result-words')).toHaveTextContent('290 words')
    expect(screen.getByTestId('portal-result-tm')).toHaveTextContent('40% from translation memory')
  })

  it('reads the line as: files · words · files × languages · memory share', async () => {
    api.getPortalRequest.mockResolvedValue(request({
      tm_words: 1, tm_percent: 40, target_languages: ['de', 'fr'],
      files: [file(51, 'hello.txt', [{ language: 'de', status: 'done', job_id: 11 }, { language: 'fr', status: 'done', job_id: 12 }])],
    }))
    renderPage('/portal?request=5')
    expect(await screen.findByTestId('portal-result-meta')).toHaveTextContent(/^4 words·1 file × 2 languages·40% from translation memory$/)
    const name = screen.getByTestId('portal-result-name')
    expect(name).toHaveTextContent('hello.txt')
    expect(name.compareDocumentPosition(screen.getByTestId('portal-result-meta')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('names a project by its files until the user renames it', async () => {
    // The saved name differs from the list the line draws, so the test tells
    // the two apart.
    api.listPortalRequests.mockResolvedValue([
      request({ id: 7, name: 'a.txt + 1 more', files: [file(71, 'a.txt'), file(72, 'b.txt')] }),
      request({ id: 8, name: 'Contract', renamed: true, files: [file(81, 'a.txt'), file(82, 'b.txt')] }),
    ])
    renderPage()
    const files = await screen.findByTestId('portal-recent-name-7')
    expect(files).toHaveTextContent('a.txt, b.txt')
    expect(files).not.toHaveTextContent('more')
    expect(screen.getByTestId('portal-recent-name-8')).toHaveTextContent(/^Contract$/)
  })

  it('says why a language failed on its own line, with Download and Open in editor disabled', async () => {
    api.getPortalRequest.mockResolvedValue(request({ status: 'failed', files: [file(51, 'hello.txt', [
      { language: 'fr', status: 'failed', job_id: 12, error: 'The engine does not translate into French' },
    ])] }))
    renderPage('/portal?request=5')
    const row = await screen.findByTestId('portal-result-lang-51-fr')
    expect(within(row).getByTestId('portal-result-error-51-fr')).toHaveTextContent('The engine does not translate into French')
    expect(within(row).getByText('Failed')).toBeVisible()
    expect(screen.getByTestId('portal-result-download-51-fr')).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByTestId('portal-result-edit-51-fr')).toHaveAttribute('aria-disabled', 'true')
  })

  it('puts the workflow at the top, unlabelled, with no workflow field in the form', async () => {
    renderPage()
    const picker = await screen.findByTestId('portal-setup')
    expect(within(screen.getByTestId('portal-form')).queryByTestId('portal-setup')).toBeNull()
    expect(picker).toBeVisible()
    expect(screen.queryByText('Portal setup')).toBeNull()
  })

  it('keeps the height of Files or text on the AI chat and API tabs, so the page does not jump', async () => {
    const box = vi.spyOn(HTMLElement.prototype, 'getBoundingClientRect').mockImplementation(function (this: HTMLElement) {
      const files = this.getAttribute('data-testid') === 'portal-tab-panel-files'
      return { height: files ? 312 : 40, width: 600, top: 0, left: 0, right: 600, bottom: 0, x: 0, y: 0, toJSON: () => ({}) } as DOMRect
    })
    try {
      renderPage()
      await screen.findByTestId('portal-form')
      await userEvent.click(screen.getByTestId('portal-tab-ai'))
      expect(screen.getByTestId('portal-tab-panel-ai')).toHaveStyle({ minHeight: '312px' })
      await userEvent.click(screen.getByTestId('portal-tab-api'))
      expect(screen.getByTestId('portal-tab-panel-api')).toHaveStyle({ minHeight: '312px' })
    } finally {
      box.mockRestore()
    }
  })

  it('offers the AI apps and the API in their own tabs', async () => {
    renderPage()
    await userEvent.click(await screen.findByTestId('portal-tab-ai'))
    expect(screen.getByTestId('portal-ai-connect-chatgpt')).toHaveAttribute('href', '/mcp-settings?attention=connect-chatgpt')
    expect(screen.getByTestId('portal-ai-connect-claude')).toHaveAttribute('href', '/mcp-settings?attention=connect-claude')
    expect(screen.getByTestId('portal-ai-connect-copilot-studio')).toHaveAttribute('href', '/mcp-settings?attention=connect-copilot-studio')
    expect(screen.getByTestId('portal-ai-connect-any')).toHaveTextContent('More AI apps')
    // Each app is a tile that says what it opens.
    expect(screen.getByTestId('portal-ai-connect-claude')).toHaveTextContent('Steps to connect')
    expect(screen.getByTestId('portal-ai-connect-any')).toHaveTextContent('Any app with MCP')
    for (const key of ['chatgpt', 'claude', 'copilot-studio', 'any']) {
      expect(screen.getByTestId(`portal-ai-connect-${key}`)).toHaveAttribute('target', '_blank')
    }
    await userEvent.click(screen.getByTestId('portal-tab-api'))
    // One link, to the API page: it holds the keys and links the docs.
    const panel = screen.getByTestId('portal-api-panel')
    expect(within(panel).getAllByRole('link')).toHaveLength(1)
    expect(screen.getByTestId('portal-api-keys')).toHaveAttribute('href', '/api')
    expect(screen.getByTestId('portal-api-keys')).toHaveAttribute('target', '_blank')
    expect(screen.getByTestId('portal-api-keys')).toHaveTextContent('Create an access key and read the developer docs.')
  })

  it.each(['owner', 'admin', 'project_manager'])('sends a %s to the same API page', async role => {
    api.getMe.mockResolvedValue(me(role))
    renderPage()
    await userEvent.click(await screen.findByTestId('portal-tab-api'))
    expect(screen.getByTestId('portal-api-keys')).toHaveAttribute('href', '/api')
  })

  it('downloads one file in one language', async () => {
    api.getPortalRequest.mockResolvedValue(request())
    renderPage('/portal?request=5')
    await userEvent.click(await screen.findByTestId('portal-result-download-51-de'))
    expect(api.downloadPortalResult).toHaveBeenCalledWith(5, 51, 'de')
  })

  it('lists recent projects under the form, closed, not the one already open; opening one shows its languages', async () => {
    api.getPortalRequest.mockResolvedValue(request())
    api.listPortalRequests.mockResolvedValue([
      request(),
      request({ id: 7, name: 'old.txt', files: [file(71, 'old.txt', [{ language: 'de', status: 'done', job_id: 31 }])] }),
    ])
    renderPage('/portal?request=5')

    const recent = await screen.findByTestId('portal-recent')
    expect(recent).toHaveTextContent('Recent projects')
    expect(screen.getByTestId('portal-recent-7')).toHaveTextContent('old.txt')
    // The open request is not repeated.
    expect(screen.queryByTestId('portal-recent-5')).toBeNull()
    // Closed: the language lines wait behind the arrow.
    expect(screen.queryByTestId('portal-result-lang-71-de')).toBeNull()
    await userEvent.click(screen.getByTestId('portal-recent-toggle-7'))
    expect(screen.getByTestId('portal-result-lang-71-de')).toBeVisible()
    expect(screen.getByTestId('portal-result-edit-71-de')).toHaveAttribute('href', '/projects/7/jobs/31/edit')
    expect(screen.getByTestId('portal-recent-toggle-7')).toHaveAttribute('aria-expanded', 'true')
  })

  it('shows a recent project on one line: files, words, files × languages, and the age once done', async () => {
    const both = (id: number, name: string) => file(id, name, [{ language: 'de', status: 'done', job_id: 1 }, { language: 'fr', status: 'done', job_id: 2 }])
    api.listPortalRequests.mockResolvedValue([
      request({ id: 7, name: 'a.txt, b.txt', target_languages: ['de', 'fr'], files: [both(71, 'a.txt'), both(72, 'b.txt')] }),
      request({ id: 8, name: 'x.txt', status: 'running', files: [file(81, 'x.txt', [{ language: 'de', status: 'running', job_id: 3 }])] }),
    ])
    renderPage()
    const row = await screen.findByTestId('portal-recent-7')
    expect(row).toHaveTextContent('a.txt, b.txt')
    expect(screen.getByTestId('portal-recent-meta-7')).toHaveTextContent(/^8 words·2 files × 2 languages$/)
    // Done: the age, no Completed chip. Still running: its state.
    expect(within(row).queryByText('Completed')).toBeNull()
    expect(row).toHaveTextContent('Nov 9')
    expect(within(screen.getByTestId('portal-recent-8')).getByText('In progress')).toBeVisible()
  })

  it('opens a recent project from a click on its line, but not from its buttons', async () => {
    api.listPortalRequests.mockResolvedValue([request({ id: 7, name: 'old.txt', files: [file(71, 'old.txt')] })])
    renderPage()
    const meta = await screen.findByTestId('portal-recent-meta-7')
    await userEvent.click(screen.getByRole('button', { name: 'More actions for old.txt' }))
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByTestId('portal-result-lang-71-de')).toBeNull()
    await userEvent.click(meta)
    expect(screen.getByTestId('portal-result-lang-71-de')).toBeVisible()
  })

  it('offers Download on a finished recent project of one file in one language, and Download all on one of several', async () => {
    api.listPortalRequests.mockResolvedValue([
      request({ id: 7, name: 'one.txt', files: [file(71, 'one.txt')] }),
      request({ id: 8, name: 'a.txt, b.txt', target_languages: ['de', 'fr'], files: [file(81, 'a.txt'), file(82, 'b.txt')] }),
      request({ id: 9, name: 'x.txt', status: 'running', files: [file(91, 'x.txt', [{ language: 'de', status: 'running', job_id: 12 }])] }),
    ])
    renderPage()
    await userEvent.click(await screen.findByTestId('portal-recent-download-7'))
    expect(api.downloadPortalResult).toHaveBeenCalledWith(7, 71, 'de')
    expect(screen.queryByTestId('portal-recent-download-8')).toBeNull()
    // Icons on a recent project's line: its name says what it does.
    expect(screen.getByTestId('portal-recent-download-all-8')).toHaveAccessibleName('Download all of a.txt, b.txt')
    expect(screen.getByTestId('portal-recent-8')).not.toHaveTextContent('Download')
    // Shown, but disabled, while it still runs.
    expect(screen.getByTestId('portal-recent-download-9')).toHaveAttribute('aria-disabled', 'true')
  })

  it('opens the project in a new tab from the menu', async () => {
    api.listPortalRequests.mockResolvedValue([request({ id: 7, name: 'old.txt' })])
    renderPage()
    await userEvent.click(await screen.findByRole('button', { name: 'More actions for old.txt' }))
    const open = await screen.findByRole('menuitem', { name: /Open project/ })
    expect(open).toHaveAttribute('href', '/projects/7')
    // A new tab, so the Portal page stays open.
    expect(open).toHaveAttribute('target', '_blank')
  })

  it('links to all projects under Projects after the list, with no count text', async () => {
    api.listPortalRequests.mockResolvedValue([request({ id: 7, name: 'old.txt' })])
    renderPage()
    const last = await screen.findByTestId('portal-recent-7')
    expect(last.compareDocumentPosition(screen.getByTestId('portal-recent-all')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(screen.queryByText(/Your last/)).toBeNull()
    expect(api.listPortalRequests).toHaveBeenCalledWith(10)
    // Projects leaves portal requests out unless asked; the link asks for this user's.
    await waitFor(() => expect(screen.getByTestId('portal-recent-all'))
      .toHaveAttribute('href', '/projects?created_via=portal&created_by=3'))
    expect(screen.getByTestId('portal-recent-all')).toHaveAttribute('target', '_blank')
    expect(screen.getByTestId('portal-recent-all')).toHaveTextContent('All projects')
  })

  it('keeps a recent project closed when Rename is picked from its menu', async () => {
    api.listPortalRequests.mockResolvedValue([request({ id: 7, name: 'old.txt', files: [file(71, 'old.txt')] })])
    renderPage()
    await userEvent.click(await screen.findByRole('button', { name: 'More actions for old.txt' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Rename' }))
    await screen.findByRole('textbox', { name: 'Project name' })
    expect(screen.getByTestId('portal-recent-toggle-7')).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByTestId('portal-result-lang-71-de')).toBeNull()
  })

  it('renames a recent project from the menu', async () => {
    api.listPortalRequests.mockResolvedValue([request({ id: 7, name: 'old.txt' })])
    api.renamePortalRequest.mockResolvedValue(request({ id: 7, name: 'Contract' }))
    renderPage()
    await userEvent.click(await screen.findByRole('button', { name: 'More actions for old.txt' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Rename' }))
    const field = await screen.findByRole('textbox', { name: 'Project name' })
    await userEvent.clear(field)
    await userEvent.type(field, 'Contract{Enter}')
    await waitFor(() => expect(api.renamePortalRequest).toHaveBeenCalledWith(7, 'Contract'))
  })

  it('keeps a recent project, closed, when its delete dialog is dismissed on the backdrop', async () => {
    api.listPortalRequests.mockResolvedValue([request({ id: 7, name: 'old.txt', files: [file(71, 'old.txt')] })])
    renderPage()
    await userEvent.click(await screen.findByRole('button', { name: 'More actions for old.txt' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Delete' }))
    await screen.findByText('Delete project "old.txt"?')
    await userEvent.click(document.querySelector('[data-slot="alert-dialog-overlay"]')!)
    await waitFor(() => expect(screen.queryByText('Delete project "old.txt"?')).toBeNull())
    expect(api.deletePortalRequest).not.toHaveBeenCalled()
    expect(screen.getByTestId('portal-recent-toggle-7')).toHaveAttribute('aria-expanded', 'false')
  })

  it('deletes a recent request after the confirm step, and drops it from the list', async () => {
    const old = request({ id: 7, name: 'old.txt', files: [file(71, 'old.txt')] })
    api.listPortalRequests.mockResolvedValueOnce([old]).mockResolvedValue([])
    api.deletePortalRequest.mockResolvedValue(undefined)
    renderPage()

    await userEvent.click(await screen.findByRole('button', { name: 'More actions for old.txt' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Delete' }))
    expect(await screen.findByText('Delete project "old.txt"?')).toBeVisible()
    expect(api.deletePortalRequest).not.toHaveBeenCalled()
    await userEvent.click(screen.getByTestId('portal-recent-delete-7-confirm'))

    await waitFor(() => expect(api.deletePortalRequest).toHaveBeenCalledWith(7))
    await waitFor(() => expect(screen.queryByTestId('portal-recent')).toBeNull())
    expect(toast.success).toHaveBeenCalledWith('Project deleted')
  })

  it('deletes an open request after the confirm step, and closes its card', async () => {
    api.getPortalRequest.mockResolvedValue(request())
    api.deletePortalRequest.mockResolvedValue(undefined)
    renderPage('/portal?request=5')

    await userEvent.click(await screen.findByRole('button', { name: 'More actions for hello.txt' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Delete' }))
    expect(await screen.findByText('Delete project "hello.txt"?')).toBeVisible()
    await userEvent.click(screen.getByTestId('portal-result-delete-confirm'))

    await waitFor(() => expect(api.deletePortalRequest).toHaveBeenCalledWith(5))
    await waitFor(() => expect(screen.queryByTestId('portal-result')).toBeNull())
  })

  it('opens the project of the request just sent in a new tab, from its menu', async () => {
    api.getPortalRequest.mockResolvedValue(request())
    renderPage('/portal?request=5')
    await userEvent.click(await screen.findByRole('button', { name: 'More actions for hello.txt' }))
    const open = await screen.findByRole('menuitem', { name: /Open project/ })
    expect(open).toHaveAttribute('href', '/projects/5')
    expect(open).toHaveAttribute('target', '_blank')
  })

  it('renames an open request from its menu', async () => {
    api.getPortalRequest.mockResolvedValue(request())
    api.renamePortalRequest.mockResolvedValue(request({ name: 'Contract' }))
    renderPage('/portal?request=5')

    await userEvent.click(await screen.findByRole('button', { name: 'More actions for hello.txt' }))
    await userEvent.click(await screen.findByRole('menuitem', { name: 'Rename' }))
    const field = await screen.findByRole('textbox', { name: 'Project name' })
    await userEvent.clear(field)
    await userEvent.type(field, 'Contract{Enter}')
    await waitFor(() => expect(api.renamePortalRequest).toHaveBeenCalledWith(5, 'Contract'))
  })

  it('shows no Recent projects when the user has no other request', async () => {
    api.listPortalRequests.mockResolvedValue([])
    renderPage()
    await screen.findByTestId('portal-form')
    await waitFor(() => expect(api.listPortalRequests).toHaveBeenCalled())
    expect(screen.queryByTestId('portal-recent')).toBeNull()
  })

  it('opens the editor in a new tab and shows the latest state when the user comes back', async () => {
    api.getPortalRequest.mockResolvedValue(request())
    renderPage('/portal?request=5')

    const edit = await screen.findByTestId('portal-result-edit-51-de')
    expect(edit).toHaveAttribute('target', '_blank')
    expect(edit).toHaveAttribute('rel', 'noopener noreferrer')

    // An edit in the editor tab reopens the language; back on the portal tab it shows.
    api.getPortalRequest.mockResolvedValue(request({ status: 'editing', files: [file(51, 'hello.txt', [{ language: 'de', status: 'editing', job_id: 11 }])] }))
    fireEvent.click(edit)
    fireEvent.focus(window)
    await waitFor(() => expect(screen.getByTestId('portal-result-lang-51-de')).toHaveTextContent('Editing'))
    expect(screen.getByTestId('portal-result-download-51-de')).toBeVisible()
  })

  it('keeps the words on the Download all of the request just sent', async () => {
    api.getPortalRequest.mockResolvedValue(request({
      target_languages: ['de', 'fr'],
      files: [file(51, 'hello.txt', [{ language: 'de', status: 'done', job_id: 11 }, { language: 'fr', status: 'done', job_id: 12 }])],
    }))
    renderPage('/portal?request=5')
    expect(await screen.findByTestId('portal-result-download-all')).toHaveTextContent('Download all')
  })

  it('offers Download all on a finished request with several languages', async () => {
    api.getPortalRequest.mockResolvedValue(request({
      target_languages: ['de', 'fr'],
      files: [file(51, 'hello.txt', [{ language: 'de', status: 'done', job_id: 11 }, { language: 'fr', status: 'done', job_id: 12 }])],
    }))
    renderPage('/portal?request=5')
    expect(await screen.findByTestId('portal-result-download-all')).not.toHaveAttribute('aria-disabled')
  })

  it('keeps Download all disabled while a language of the request failed', async () => {
    api.getPortalRequest.mockResolvedValue(request({
      status: 'failed', target_languages: ['de', 'fr'],
      files: [file(51, 'hello.txt', [{ language: 'de', status: 'done', job_id: 11 }, { language: 'fr', status: 'failed', job_id: 12 }])],
    }))
    renderPage('/portal?request=5')
    expect(await screen.findByTestId('portal-result-download-all')).toHaveAttribute('aria-disabled', 'true')
  })

  it('never moves the progress bar back while the request runs', async () => {
    // The second answer lower, with a second file, as when a file joins the run.
    const running = (progress: number, names: string[]) => request({ status: 'running', progress,
      files: names.map((n, i) => file(51 + i, n, [{ language: 'de', status: 'running', job_id: 11 + i }])) })
    api.getPortalRequest.mockResolvedValueOnce(running(60, ['hello.txt'])).mockResolvedValue(running(30, ['hello.txt', 'added.txt']))
    renderPage('/portal?request=5')
    const bar = await screen.findByRole('progressbar', { name: 'Translation progress' })
    expect(bar).toHaveAttribute('aria-valuenow', '60')
    await waitFor(() => expect(screen.getByTestId('portal-result-meta')).toHaveTextContent('2 files'), { timeout: 4000 })
    expect(screen.getByRole('progressbar', { name: 'Translation progress' })).toHaveAttribute('aria-valuenow', '60')
  }, 10_000)

  it('follows each open running request on its own poll', async () => {
    const running = (id: number) => request({ id, name: `f${id}.txt`, status: 'running', progress: 0, files: [file(id * 10, `f${id}.txt`, [{ language: 'de', status: 'running', job_id: 11 }])] })
    api.getPortalRequest.mockImplementation(async (id: number) => running(id))
    renderPage('/portal?request=5,6')

    await waitFor(() => expect(api.getPortalRequest.mock.calls.filter(c => c[0] === 5).length).toBeGreaterThanOrEqual(2), { timeout: 4000 })
    expect(api.getPortalRequest.mock.calls.some(c => c[0] === 6)).toBe(true)
  }, 10_000)
  describe('on the Portal’s own host', () => {
    beforeEach(() => {
      setPortalHost(true)
      api.getPortalRequest.mockResolvedValue(request())
      api.listPortalRequests.mockResolvedValue([request({ id: 7, name: 'old.txt' })])
    })
    afterEach(() => setPortalHost(false))

    it.each(['owner', 'project_manager'])('gives an %s Translate alone: no tabs, no way to projects or the editor', async role => {
      api.getMe.mockResolvedValue(me(role))
      renderPage('/portal?request=5')
      expect(await screen.findByTestId('portal-result-download-51-de')).toBeInTheDocument()
      expect(await screen.findByTestId('portal-recent-7')).toBeInTheDocument()
      expect(screen.queryByRole('navigation', { name: 'Section' })).toBeNull()
      expect(screen.queryByTestId('portal-result-edit-51-de')).toBeNull()
      expect(screen.queryByTestId('portal-recent-all')).toBeNull()
      await userEvent.click(screen.getByRole('button', { name: 'More actions for old.txt' }))
      expect(await screen.findByRole('menuitem', { name: 'Rename' })).toBeInTheDocument()
      expect(screen.queryByRole('menuitem', { name: /Open project/ })).toBeNull()
    })

    it('leaves a customer the editor and their projects', async () => {
      renderPage('/portal?request=5')
      expect(await screen.findByTestId('portal-result-edit-51-de')).toHaveAttribute('href', '/projects/5/jobs/11/edit')
      expect(await screen.findByTestId('portal-recent-all')).toBeInTheDocument()
      await userEvent.click(screen.getByRole('button', { name: 'More actions for old.txt' }))
      expect(await screen.findByRole('menuitem', { name: /Open project/ })).toBeInTheDocument()
    })

    it('offers an owner no set-up link: the settings are in the app', async () => {
      api.getPortalConfig.mockResolvedValue({ ...config, ready: false })
      api.getMe.mockResolvedValue(me('owner'))
      renderPage()
      expect(await screen.findByText(/not set up yet\. Ask your admin\./)).toBeVisible()
      expect(document.querySelector('a[href="/portal/settings"]')).toBeNull()
    })
  })

  describe('workflows by what they take', () => {
    it('shows a drop area instead of a text box, and says so, while the picked setup does not take text', async () => {
      api.listPortalSetups.mockResolvedValue([...setups, reviewed])
      api.getPortalConfig.mockResolvedValue({ ...config, last_setup_id: 3 })
      renderPage()
      await waitFor(() => expect(screen.getByTestId('portal-setup')).toHaveValue('3'))
      expect(await screen.findByTestId('portal-no-text-setup')).toHaveTextContent(NO_TEXT_SETUP_MESSAGE)
      // The box takes files only: its label says so, and it counts no characters.
      expect(screen.getByText('Files', { selector: 'label' })).toBeInTheDocument()
      expect(screen.queryByText('Text or files', { selector: 'label' })).toBeNull()
      expect(screen.queryByTestId('portal-text-count')).toBeNull()
      fireEvent.change(screen.getByTestId('portal-targets'), { target: { value: 'de' } })
      fireEvent.change(screen.getByTestId('portal-source'), { target: { value: 'en' } })
      // No text box at all: a drop area for files takes its place.
      expect(screen.queryByTestId('portal-text')).toBeNull()
      expect(screen.queryByRole('textbox', { name: 'Text to translate' })).toBeNull()
      const drop = screen.getByRole('group', { name: 'Files to translate' })
      expect(drop).toHaveTextContent('Drop files here, or add them below')
      expect(drop).toHaveAttribute('tabindex', '0')
      expect(screen.getAllByText(NO_TEXT_SETUP_MESSAGE)).toHaveLength(1)
      // Pasting a file into the focused area sends it.
      const pasted = new File(['one'], 'pasted.txt', { type: 'text/plain' })
      api.createPortalRequest.mockResolvedValue(request({ id: 12, name: 'pasted.txt', status: 'running' }))
      drop.focus()
      fireEvent.paste(drop, { clipboardData: { files: [pasted] } })
      await waitFor(() => expect(api.createPortalRequest).toHaveBeenCalledTimes(1))
      expect(api.createPortalRequest.mock.calls[0][0]).toMatchObject({ setup_id: 3 })
      expect(api.createPortalRequest.mock.calls[0][0].files.map((f: File) => f.name)).toEqual(['pasted.txt'])
    })

    it('says nothing about text on a workflow that takes it', async () => {
      api.listPortalSetups.mockResolvedValue([...setups, reviewed])
      renderPage()
      await waitFor(() => expect(screen.getByTestId('portal-setup')).toHaveValue('1'))
      expect(screen.queryByTestId('portal-no-text-setup')).toBeNull()
      expect(screen.getByText('Text or files', { selector: 'label' })).toBeInTheDocument()
      expect(screen.getByTestId('portal-text-count')).toHaveTextContent('0 / 100 characters')
    })
  })
})
