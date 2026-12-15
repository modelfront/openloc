// The TM assignment section under test: its TM fixtures and a render on an
// English project with Spanish and French targets. A test file using it mocks
// `sonner`, `@/components/ui/combobox` (comboboxSelectMock) and
// `@/components/ui/tooltip` (tooltipPassthroughMock) itself.
import { vi } from 'vitest'
import { render } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { TMAssignmentSection, type TMAssignmentItem, type TMResource } from '@/components/project/TMAssignmentSection'

/** TM 1 and 2 have the project's source; TM 3 is in the reverse pair of en→fr. */
export const tmCollections: TMResource[] = [
  { id: 1, name: 'EN→ES/FR TM', source_language: 'en', target_languages: ['es', 'fr'] },
  { id: 2, name: 'EN→DE only TM', source_language: 'en', target_languages: ['de'] },
  { id: 3, name: 'FR source TM', source_language: 'fr', target_languages: ['en'] },
]

export function renderSection(overrides: Partial<Parameters<typeof TMAssignmentSection>[0]> = {}) {
  const defaults = {
    items: [] as TMAssignmentItem[],
    tmCollections,
    projectSourceLanguage: 'en',
    projectTargetLanguages: ['es', 'fr'],
    onSave: vi.fn().mockResolvedValue(undefined),
    ...overrides,
  }
  return { ...render(<MemoryRouter><TMAssignmentSection {...defaults} /></MemoryRouter>), onSave: defaults.onSave as ReturnType<typeof vi.fn> }
}
