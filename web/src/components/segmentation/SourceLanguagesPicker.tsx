import { useMemo } from 'react'
import { MultiCombobox } from '@/components/ui/combobox'
import { langPickerProps, toLangOptions, type LangOption } from '@/components/lang-options'

/**
 * A segmentation profile's source languages: several languages, or Any
 * language, which stands alone. An empty list means any language.
 */
export function SourceLanguagesPicker({ value, onChange, languages, disabled, 'data-testid': testId }: {
  value: string[]
  onChange: (languages: string[]) => void
  languages: LangOption[]
  disabled?: boolean
  'data-testid'?: string
}) {
  const options = useMemo(() => toLangOptions(languages), [languages])
  return (
    <MultiCombobox {...langPickerProps} wrap value={value} options={options} disabled={disabled} className="w-full"
      onChange={onChange} anyLabel="Any language" aria-label="Source languages" data-testid={testId} />
  )
}
