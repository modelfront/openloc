import { describe, it, expect, vi } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { waitForSave } from '@/test/debounced-save'
import { AssignmentSection } from './AssignmentSection'
import { offersTermBase, termBasePairs } from './term-base-pairs'

vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

const EN_IT = { source_language: 'en', target_languages: ['it-it', 'fr'] }

describe('termBasePairs', () => {
  it('a base used the other way round gets rows in the project direction', () => {
    expect(termBasePairs(EN_IT, 'it', ['en-us', 'de'])).toEqual([{ sourceLang: 'it', targetLang: 'en-us' }])
  })

  it('a base serves a pair between two of its target languages', () => {
    expect(termBasePairs(EN_IT, 'it', ['fr', 'en'])).toEqual([
      { sourceLang: 'it', targetLang: 'fr' },
      { sourceLang: 'it', targetLang: 'en' },
    ])
  })

  it('a base without the project source serves nothing', () => {
    expect(termBasePairs(EN_IT, 'de', ['en', 'it'])).toEqual([])
    expect(offersTermBase(EN_IT, 'de', ['en', 'it'])).toBe(false)
  })

  it('a base without any project target is not offered', () => {
    expect(offersTermBase(EN_IT, 'it', ['de'])).toBe(false)
  })

  it('a base in its own direction keeps its source code', () => {
    expect(termBasePairs({ source_language: 'en-us', target_languages: ['it'] }, 'en', ['it-it'])).toEqual([
      { sourceLang: 'en-us', targetLang: 'it-it' },
    ])
  })

  it('a reversed base with no terms in the project source is not offered', () => {
    expect(offersTermBase({ source_language: 'en', target_languages: [] }, 'it', ['en'])).toBe(false)
  })
})

describe('AssignmentSection term base picker', () => {
  it('offers an en base on an it→en project and saves the it→en row', async () => {
    const user = userEvent.setup()
    const onSave = vi.fn().mockResolvedValue(undefined)
    render(
      <MemoryRouter>
        <AssignmentSection
          title="Term bases" items={[]} resourceLabel="term base" onSave={onSave}
          resources={[{ id: 1, name: 'English glossary' }, { id: 2, name: 'German glossary' }]}
          resourceLangs={{ 1: EN_IT, 2: { source_language: 'de', target_languages: ['en'] } }}
          autoSourceLanguage="it" restrictTargetsTo={['en']} hasMode hasPriority
        />
      </MemoryRouter>,
    )
    const picker = screen.getByTestId('resource-select')
    expect(within(picker).queryByRole('option', { name: 'German glossary' })).toBeNull()
    await user.selectOptions(picker, '1')
    await waitForSave(() => expect(onSave).toHaveBeenCalled())
    expect(onSave.mock.calls.at(-1)![0]).toEqual([
      expect.objectContaining({ resourceId: 1, sourceLang: 'it', targetLang: 'en', mode: 'read_write', priority: 0 }),
    ])
  })
})
