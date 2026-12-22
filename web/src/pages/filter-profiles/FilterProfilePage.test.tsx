import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import FilterProfilePage from './FilterProfilePage'
import { ApiError, createFilterProfile, getFilterProfile, getMe, listFilterProfiles, updateFilterProfile } from '../../api'
import { makeFilterProfile } from '../../test/fixtures/filter-profile'
import { renderAtRoute } from '../../test/router'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  listFilterProfiles: vi.fn(),
  getMe: vi.fn(),
  createFilterProfile: vi.fn(),
  getFilterProfile: vi.fn(),
  updateFilterProfile: vi.fn(),
}))
vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

const NEW = '/file-configurations/filter-profiles/new'

beforeEach(() => {
  vi.mocked(getMe).mockResolvedValue({ id: 7, role: 'owner' } as Awaited<ReturnType<typeof getMe>>)
})

describe('New file configuration: Copy from', () => {
  it('says the list could not load and retries, and the form still creates from scratch', async () => {
    vi.mocked(listFilterProfiles).mockRejectedValueOnce(new Error('server is down'))
    vi.mocked(listFilterProfiles).mockResolvedValue([])
    renderAtRoute(<FilterProfilePage />, { url: NEW, path: NEW })

    expect(await screen.findByText(/Couldn't load the file configurations: server is down/)).toBeInTheDocument()
    expect(screen.queryByTestId('filter-profile-copy-from')).not.toBeInTheDocument()
    expect(screen.getByTestId('filter-profile-name')).toBeInTheDocument()
    expect(screen.getByTestId('filter-profile-format')).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() => expect(screen.getByTestId('filter-profile-copy-from')).toBeInTheDocument())
    expect(listFilterProfiles).toHaveBeenCalledTimes(2)
  })
})

describe('New file configuration: extra file endings', () => {
  it('drops the endings when the format becomes MadCap Flare, whose configurations take none', async () => {
    vi.mocked(listFilterProfiles).mockResolvedValue([])
    vi.mocked(createFilterProfile).mockResolvedValue({ id: 9 } as Awaited<ReturnType<typeof createFilterProfile>>)
    renderAtRoute(<FilterProfilePage />, { url: NEW, path: NEW })

    fireEvent.change(await screen.findByTestId('filter-profile-name'), { target: { value: 'Help topics' } })
    fireEvent.change(screen.getByTestId('filter-profile-format'), { target: { value: 'json_i18n' } })
    fireEvent.change(await screen.findByTestId('filter-profile-extensions'), { target: { value: '.arb' } })
    fireEvent.change(screen.getByTestId('filter-profile-format'), { target: { value: 'flare' } })
    expect(screen.queryByTestId('filter-profile-extensions')).not.toBeInTheDocument()

    fireEvent.click(screen.getByTestId('filter-profile-save'))
    await waitFor(() => expect(createFilterProfile).toHaveBeenCalledOnce())
    expect(vi.mocked(createFilterProfile).mock.calls[0][0]).toMatchObject({ format: 'flare', extensions: [] })
  })
})

describe('Editing a file configuration: save errors', () => {
  const EDIT = '/file-configurations/filter-profiles/16'
  const PATH = '/file-configurations/filter-profiles/:profileId'
  const open = async () => {
    vi.mocked(listFilterProfiles).mockResolvedValue([])
    vi.mocked(getFilterProfile).mockResolvedValue(makeFilterProfile(16, 'txt', 'App strings', undefined, { updated_at: '2026-12-21T10:00:00Z' }))
    renderAtRoute(<FilterProfilePage />, { url: EDIT, path: PATH })
    return screen.findByTestId('filter-profile-extensions')
  }

  it('shows an ending the server refuses under Extra file endings, not in the save-conflict banner', async () => {
    const msg = 'The file configuration "Java properties" already reads .properties files. Remove the ending there first.'
    vi.mocked(updateFilterProfile).mockRejectedValue(new ApiError(409, msg, { error: { code: 'Conflict', message: msg, field: 'extensions' } }))
    fireEvent.change(await open(), { target: { value: '.properties' } })
    fireEvent.click(screen.getByTestId('filter-profile-save'))

    expect(await screen.findByText(msg)).toBeInTheDocument()
    expect(screen.queryByTestId('filter-profile-conflict')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Reload' })).not.toBeInTheDocument()
  })

  it("lists the configuration's extra endings after the format's own", async () => {
    vi.mocked(listFilterProfiles).mockResolvedValue([])
    vi.mocked(getFilterProfile).mockResolvedValue(makeFilterProfile(16, 'txt', 'Java properties', undefined, { extensions: ['.properties'] }))
    renderAtRoute(<FilterProfilePage />, { url: EDIT, path: PATH })
    expect(await screen.findByText('Files: .txt, .properties')).toBeInTheDocument()
  })

  it('drops the save-conflict banner once the form changes', async () => {
    vi.mocked(updateFilterProfile).mockRejectedValue(new ApiError(409, 'Someone else changed this file configuration.'))
    const endings = await open()
    fireEvent.change(endings, { target: { value: '.qa' } })
    fireEvent.click(screen.getByTestId('filter-profile-save'))
    expect(await screen.findByTestId('filter-profile-conflict')).toBeInTheDocument()

    fireEvent.change(endings, { target: { value: '.qb' } })
    await waitFor(() => expect(screen.queryByTestId('filter-profile-conflict')).not.toBeInTheDocument())
  })
})
