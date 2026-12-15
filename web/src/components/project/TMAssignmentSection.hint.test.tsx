import { describe, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderSection } from '@/test/tm-assignment-section'
import { expectNoTooltip, expectTooltip } from '@/test/tooltip'

// The hover hints of the project's TM list, with the app's real tooltip.

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

/** The grid cell around a row's Read or Write checkbox: the checkbox itself is disabled. */
const modeCell = (kind: 'read' | 'write', tmId: number) => screen.getByTestId(`tm-assignment-${kind}-${tmId}`).parentElement!

describe('TMAssignmentSection hints', () => {
  it('says why the Read and Write boxes of a reversed TM are locked', async () => {
    renderSection({ items: [{ id: 1, tmId: 3, mode: 'read', priority: 0 }] })
    await expectTooltip(modeCell('read', 3), 'A TM in the reverse language pair is read only.')
    await expectTooltip(modeCell('write', 3), 'A TM in the reverse language pair is read only.')
  })

  it('explains the warning on a TM that shares no target language with the project', async () => {
    renderSection({ items: [{ id: 1, tmId: 2, mode: 'read_write', priority: 0 }] })
    await expectTooltip(screen.getByTestId('tm-assignment-no-overlap'), "this TM won't be used until its targets align")
  })

  it('shows no hint on the boxes of a forward TM', async () => {
    renderSection({ items: [{ id: 1, tmId: 1, mode: 'read_write', priority: 0 }] })
    await expectNoTooltip(modeCell('read', 1))
    await expectNoTooltip(modeCell('write', 1))
  })
})
