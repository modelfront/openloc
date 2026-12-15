// "Show steps for" above a project's step list, or "Edit steps for" above its
// editor: every target language, or one of them. One language's view is what
// its jobs walk — the steps that run for it, numbered in its own order, each
// with its own deadline. The switch itself writes nothing.
import { useQuery } from '@tanstack/react-query'
import { listLanguages } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { Combobox } from '@/components/ui/combobox'
import { LanguageCode } from '@/components/ui/language-code'
import { langPickerProps, namedLanguages, toLangOptions } from '../lang-options'

const ALL = 'all'

/** From this many target languages the buttons become one searchable picker:
 *  seven or more buttons crowd the row and hide most of them off screen. */
const PICKER_FROM_LANGUAGES = 7

export function StepLanguageSwitch({ targetLanguages, value, onChange, label = 'Show steps for', 'data-testid': testId = 'workflow-language-view' }: {
  targetLanguages: string[]
  /** The language shown, or null for all of them. */
  value: string | null
  onChange: (language: string | null) => void
  label?: string
  'data-testid'?: string
}) {
  const manyLanguages = targetLanguages.length >= PICKER_FROM_LANGUAGES
  // Only the picker names languages; the buttons show the codes.
  const { data: languages } = useQuery({ queryKey: queryKeys.languages.all, queryFn: listLanguages, enabled: manyLanguages })
  const pick = (v: string) => onChange(v === ALL ? null : v)

  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
      <span className="text-sm text-gray-700 dark:text-gray-300">{label}</span>
      {manyLanguages ? (
        <Combobox
          {...langPickerProps}
          aria-label={label}
          value={value ?? ALL}
          onChange={pick}
          options={[
            { value: ALL, label: 'All steps' },
            ...toLangOptions(namedLanguages(targetLanguages, languages)),
          ]}
          className="w-64"
          data-testid={testId}
        />
      ) : (
        <ChoiceToggle
          size="sm"
          aria-label={label}
          value={value ?? ALL}
          onChange={pick}
          options={[
            { value: ALL, label: 'All steps' },
            ...targetLanguages.map(code => ({ value: code, label: <LanguageCode code={code} /> })),
          ]}
          // Six buttons can still overflow a narrow row, so the toggle scrolls
          // inside it; `p-1` keeps the focus ring and the checked segment's
          // shadow inside the scroll box.
          className="max-w-full overflow-x-auto p-1"
          data-testid={testId}
        />
      )}
    </div>
  )
}
