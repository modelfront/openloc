// The JSON "Keys to leave out" picker, with the real combobox: the common
// patterns are offered as options with what they are for.

import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { valuesOf } from '@/lib/filter-options'
import { FilterOptionsEditor } from './FilterOptionsEditor'

describe('Keys to leave out', () => {
  it('offers the Flutter .arb metadata pattern, named, and adds it when picked', async () => {
    const user = userEvent.setup()
    const onChange = vi.fn()
    render(<FilterOptionsEditor format="json_i18n" value={valuesOf(undefined)} onChange={onChange} readOnly={false} />)
    await user.click(screen.getByTestId('filter-json-exclude-keys'))
    const preset = await screen.findByRole('option', { name: /\^@/ })
    expect(preset).toHaveTextContent('Flutter .arb metadata')
    await user.click(preset)
    expect(onChange).toHaveBeenCalledWith({ jsonExcludeKeys: ['^@'] })
  })
})
