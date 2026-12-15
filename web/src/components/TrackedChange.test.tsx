// A change the word diff does not cover shows whole, each side with its hint.
import { describe, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import { expectTooltip } from '@/test/tooltip'
import { MAX_DIFF_LENGTH } from '@/lib/text-diff'
import { TrackedChange } from './TrackedChange'

describe('TrackedChange', () => {
  it('marks a change that only removes', async () => {
    render(<TrackedChange removed="Old text" added="" />)
    await expectTooltip(screen.getByText('Old text'), 'Removed')
  })

  it('shows both sides whole when one is too long for the word diff', async () => {
    const long = 'a'.repeat(MAX_DIFF_LENGTH + 1)
    render(<TrackedChange removed={long} added="New text" />)
    await expectTooltip(screen.getByText(long), 'Removed')
    await expectTooltip(screen.getByText('New text'), 'Added')
  })
})
