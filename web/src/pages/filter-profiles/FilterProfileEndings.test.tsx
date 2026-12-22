// The Extra file endings field of the file configuration page, with the real
// picker: what happens when an ending is typed and refused.

import { beforeEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import FilterProfilePage from './FilterProfilePage'
import { ApiError, getFilterProfile, getMe, listFilterProfiles, updateFilterProfile } from '../../api'
import { makeFilterProfile } from '../../test/fixtures/filter-profile'
import { renderAtRoute } from '../../test/router'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  listFilterProfiles: vi.fn(),
  getMe: vi.fn(),
  getFilterProfile: vi.fn(),
  updateFilterProfile: vi.fn(),
}))

const EDIT = '/file-configurations/filter-profiles/16'
const PATH = '/file-configurations/filter-profiles/:profileId'

beforeEach(() => {
  vi.mocked(getMe).mockResolvedValue({ id: 7, role: 'owner' } as Awaited<ReturnType<typeof getMe>>)
  vi.mocked(listFilterProfiles).mockResolvedValue([])
  vi.mocked(getFilterProfile).mockResolvedValue(makeFilterProfile(16, 'txt', 'App strings', undefined, { updated_at: '2026-12-21T10:00:00Z' }))
})

async function typeEnding(user: ReturnType<typeof userEvent.setup>, text: string) {
  await user.click(await screen.findByTestId('filter-profile-extensions'))
  await user.keyboard(text)
  await user.keyboard('{Enter}')
  await user.keyboard('{Escape}')
}

describe('Extra file endings, typed', () => {
  it('refuses an ending OpenLoc reads under the field, adds nothing, and drops the message once an ending is added', async () => {
    const user = userEvent.setup()
    renderAtRoute(<FilterProfilePage />, { url: EDIT, path: PATH })
    await typeEnding(user, 'json')
    expect(await screen.findByText('OpenLoc already reads .json files. Add only endings it does not read.')).toBeInTheDocument()
    expect(screen.getByText('Files: .txt')).toBeInTheDocument()

    await typeEnding(user, 'props')
    expect(await screen.findByText('Files: .txt, .props')).toBeInTheDocument()
    expect(screen.queryByText(/OpenLoc already reads/)).not.toBeInTheDocument()
  })

  it('drops the server refusal under the field once the endings change', async () => {
    const user = userEvent.setup()
    const msg = 'The file configuration "Java properties" already reads .properties files. Remove the ending there first.'
    vi.mocked(updateFilterProfile).mockRejectedValue(new ApiError(409, msg, { error: { code: 'Conflict', message: msg, field: 'extensions' } }))
    renderAtRoute(<FilterProfilePage />, { url: EDIT, path: PATH })
    await typeEnding(user, 'properties')
    await user.click(screen.getByTestId('filter-profile-save'))
    expect(await screen.findByText(msg)).toBeInTheDocument()

    await typeEnding(user, 'props')
    await waitFor(() => expect(screen.queryByText(msg)).not.toBeInTheDocument())
  })
})
