import { useMemo } from 'react'

import type { XMLLimit, XMLLimitCandidate } from '@/api'
import { limitKey, limitOfKey, limitOptions } from '@/lib/xml-limit'
import { Combobox } from '@/components/ui/combobox'
import { FormField } from '@/components/ui/form-field'
import { SectionInfo } from '@/components/ui/section-info'

/** How an XML character limit works, as an info tooltip. */
export function XMLLimitInfo() {
  return (
    <SectionInfo label="About the character limit" size="sm" data-testid="xml-limit-info">
      An attribute is read on the element that holds the text, or on its nearest parent that has it. A tag is read
      next to the text, under the same parent, and is never translated. An element with a limit stays one segment.
    </SectionInfo>
  )
}

interface Props {
  fileName: string
  /** The attributes and tags of the file that could hold the limit. */
  candidates: XMLLimitCandidate[]
  value: XMLLimit
  onChange: (limit: XMLLimit) => void
  disabled?: boolean
  testId?: string
}

/** Where a generic XML file stores its character limit: None, or one of its number attributes and tags. */
export function XMLLimitField({ fileName, candidates, value, onChange, disabled, testId = 'xml-limit' }: Props) {
  const options = useMemo(() => limitOptions(candidates, value), [candidates, value])
  return (
    <FormField label="Character limit">
      <Combobox
        options={options}
        className="w-full"
        value={limitKey(value)}
        onChange={key => onChange(limitOfKey(key, [...candidates, value]))}
        disabled={disabled}
        placeholder="None"
        aria-label={`Character limit of ${fileName}`}
        data-testid={testId}
      />
      <p className="mt-1 text-xs text-muted-foreground">
        Its value is the most characters a translation may have. A value that is not a whole number above 0 is no limit.
      </p>
    </FormField>
  )
}
