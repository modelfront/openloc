import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import FilterProfilePage from './FilterProfilePage'
import { getMe, listFilterProfiles } from '../../api'
import { renderAtRoute } from '../../test/router'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  listFilterProfiles: vi.fn(),
  getMe: vi.fn(),
}))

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
