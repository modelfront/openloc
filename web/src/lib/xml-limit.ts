import type { XMLLimit, XMLLimitCandidate, XMLLimitInspection } from '@/api'
import type { ComboboxOption } from '@/components/ui/combobox'
import { filterFormatOfFilename, type FileEndings } from './filter-formats'

/** The answer "this file has no character limit". */
export const NO_XML_LIMIT: XMLLimit = { kind: '', name: '' }

/** Whether a picked file is an XML file the upload may ask about: an .xml,
 *  or an ending an XML configuration of the org names. */
export function isXMLFile(file: File, endings?: FileEndings): boolean {
  return filterFormatOfFilename(file.name, endings) === 'xml'
}

/**
 * Whether the upload asks where the character limit is: the file has a
 * number attribute or tag named like a limit, and its filter profile does not
 * already name a limit the file has.
 */
export function asksXMLLimit(inspection: XMLLimitInspection): boolean {
  return inspection.suggested !== undefined && inspection.configured === undefined
}

/** A limit as one string, for a field's value; '' is no limit. */
export function limitKey(limit: XMLLimit): string {
  return limit.kind === '' ? '' : `${limit.kind}:${limit.name}`
}

const KIND_LABEL: Record<string, string> = { attribute: 'Attribute', tag: 'Tag' }

/** "3 values: 30, 45" under a candidate's name. */
function candidateDescription(c: XMLLimitCandidate): string {
  return `${c.count} ${c.count === 1 ? 'value' : 'values'}: ${c.samples.join(', ')}`
}

/**
 * The choices of a character limit field: None, then the file's candidates.
 * A current limit the file does not offer is still listed, so its field shows
 * it instead of falling back to None.
 */
export function limitOptions(candidates: XMLLimitCandidate[], current: XMLLimit): ComboboxOption[] {
  const options: ComboboxOption[] = [
    { value: '', label: 'None' },
    ...candidates.map(c => ({
      value: limitKey(c),
      label: c.name,
      chip: KIND_LABEL[c.kind] ?? c.kind,
      description: candidateDescription(c),
    })),
  ]
  const key = limitKey(current)
  if (key !== '' && !options.some(o => o.value === key)) {
    options.push({ value: key, label: current.name, chip: KIND_LABEL[current.kind] ?? current.kind, description: 'Not in this file' })
  }
  return options
}

/** The limit a field's value stands for; `known` are the limits it offered. */
export function limitOfKey(key: string, known: XMLLimit[]): XMLLimit {
  const found = known.find(l => limitKey(l) === key)
  return found ? { kind: found.kind, name: found.name } : NO_XML_LIMIT
}
