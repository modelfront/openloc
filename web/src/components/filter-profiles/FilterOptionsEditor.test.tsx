import { describe, it, expect, vi } from 'vitest'
import { useState } from 'react'
import { render, screen, fireEvent, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)
vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return {
    ...actual,
    listLanguages: vi.fn().mockResolvedValue([{ code: 'de', name: 'German' }, { code: 'es', name: 'Spanish' }, { code: 'fr', name: 'French' }]),
  }
})
import type { FilterFormat } from '@/lib/filter-formats'
import { DEFAULT_FLARE, DEFAULT_XML, valuesOf, type FilterOptionValues } from '@/lib/filter-options'
import { FilterOptionsEditor } from './FilterOptionsEditor'

function Harness({ format, readOnly = false, onValues, stored }: {
  format: FilterFormat; readOnly?: boolean; onValues?: (v: FilterOptionValues) => void
  /** The stored options the editor opens with; none: a new profile. */
  stored?: Parameters<typeof valuesOf>[0]
}) {
  const [value, setValue] = useState(valuesOf(stored))
  const [qc] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false } } }))
  return (
    <QueryClientProvider client={qc}>
      <FilterOptionsEditor format={format} value={value} readOnly={readOnly}
        onChange={patch => setValue(v => { const next = { ...v, ...patch }; onValues?.(next); return next })} />
    </QueryClientProvider>
  )
}

describe('FilterOptionsEditor', () => {
  it('offers only the HTML switch for JSON, PO and plain text', () => {
    let latest: FilterOptionValues | undefined
    render(<Harness format="po" onValues={v => { latest = v }} />)
    expect(screen.queryByTestId('filter-xlsx-rules')).toBeNull()
    const box = screen.getByTestId('filter-inline-html') as HTMLInputElement
    expect(box.checked).toBe(true)
    fireEvent.click(box)
    expect(latest?.inlineHTML).toBe(false)
  })

  it('offers keys to leave out for JSON only', () => {
    let latest: FilterOptionValues | undefined
    render(<Harness format="json_i18n" onValues={v => { latest = v }} />)
    const keys = screen.getByTestId('filter-json-exclude-keys') as HTMLInputElement
    fireEvent.change(keys, { target: { value: '^@' } })
    expect(latest?.jsonExcludeKeys).toEqual(['^@'])
  })

  it('shows no keys to leave out for PO', () => {
    render(<Harness format="po" />)
    expect(screen.queryByTestId('filter-json-exclude-keys')).toBeNull()
  })

  it('adds the Excel rules for Excel', () => {
    let latest: FilterOptionValues | undefined
    render(<Harness format="xlsx" onValues={v => { latest = v }} />)
    expect(screen.getByTestId('filter-inline-html')).toBeTruthy()
    fireEvent.click(screen.getByTestId('filter-xlsx-header-row'))
    expect(latest?.headerRow).toBe(true)
  })

  it('adds, fills and deletes Excel target columns, offering each language once', async () => {
    const user = userEvent.setup()
    let latest: FilterOptionValues | undefined
    render(<Harness format="xlsx" onValues={v => { latest = v }} />)
    expect(screen.queryByTestId('filter-xlsx-target-0')).toBeNull()
    fireEvent.click(screen.getByTestId('filter-xlsx-target-add'))
    fireEvent.click(screen.getByTestId('filter-xlsx-target-add'))
    const [first, second] = screen.getAllByLabelText('Language') as HTMLSelectElement[]
    await screen.findAllByRole('option', { name: 'French' })
    await user.selectOptions(first, 'fr')
    await user.type(screen.getByTestId('filter-xlsx-target-column-0'), 'c')
    expect(latest?.targetColumns).toEqual([{ language: 'fr', column: 'C' }, { language: '', column: '' }])
    // The second row no longer offers French.
    expect([...second.options].map(o => o.value)).not.toContain('fr')
    await user.selectOptions(second, 'de')
    fireEvent.click(screen.getByTestId('filter-xlsx-target-delete-0'))
    expect(latest?.targetColumns).toEqual([{ language: 'de', column: '' }])
  })

  it('shows the HTML options, starting from the defaults', () => {
    let latest: FilterOptionValues | undefined
    render(<Harness format="html" onValues={v => { latest = v }} />)
    expect(screen.queryByTestId('filter-inline-html')).toBeNull()
    expect((screen.getByTestId('filter-html-meta') as HTMLInputElement).checked).toBe(true)
    expect((screen.getByTestId('filter-html-skip-pre') as HTMLInputElement).checked).toBe(true)
    expect(screen.getAllByLabelText('Element').map(e => (e as HTMLInputElement).value)).toEqual(['a', 'abbr', 'img', 'input', 'td', 'th'])
    fireEvent.click(screen.getByTestId('filter-html-skip-pre'))
    expect(latest?.skipPre).toBe(false)
    fireEvent.click(screen.getByTestId('filter-html-add'))
    expect(latest?.htmlAttributes.at(-1)).toEqual({ element: '', attributes: [] })
    fireEvent.click(screen.getByTestId('filter-html-row-delete-0'))
    expect(latest?.htmlAttributes.map(r => r.element)).toEqual(['abbr', 'img', 'input', 'td', 'th', ''])
  })

  it('shows the XML lists', () => {
    render(<Harness format="xml" />)
    expect(screen.getByTestId('filter-xml-options')).toBeTruthy()
    for (const id of ['filter-xml-skip', 'filter-xml-no-translate', 'filter-xml-inline', 'filter-xml-ref-elements', 'filter-xml-ref-attributes']) {
      expect(screen.getByTestId(id)).toBeTruthy()
    }
    expect(screen.queryByTestId('filter-inline-html')).toBeNull()
  })

  it('offers only the parent pages switch for InDesign, on for a new profile', () => {
    let latest: FilterOptionValues | undefined
    render(<Harness format="idml" onValues={v => { latest = v }} />)
    const box = screen.getByTestId('filter-idml-parent-pages') as HTMLInputElement
    expect(box.checked).toBe(true)
    expect(screen.queryByTestId('filter-tag-patterns')).toBeNull()
    expect(screen.queryByTestId('filter-inline-html')).toBeNull()
    fireEvent.click(box)
    expect(latest?.idmlParentPages).toBe(false)
  })

  it('shows the XML lists for MadCap Flare, with how to write a MadCap name', () => {
    const { unmount } = render(<Harness format="flare" stored={{ xml: DEFAULT_FLARE }} />)
    for (const id of ['filter-xml-skip', 'filter-xml-no-translate', 'filter-xml-inline', 'filter-xml-ref-elements', 'filter-xml-ref-attributes']) {
      expect(screen.getByTestId(id)).toBeTruthy()
    }
    expect(screen.getByTestId('filter-xml-attr-row-0')).toBeTruthy()
    expect(screen.getByTestId('filter-xml-options').textContent).toContain('variable, not MadCap:variable')
    expect(screen.queryByTestId('filter-tag-patterns')).toBeNull()
    unmount()
    render(<Harness format="xml" />)
    expect(screen.getByTestId('filter-xml-options').textContent).not.toContain('MadCap')
  })

  it('adds, names and deletes XML attribute rows, starting with none', () => {
    let latest: FilterOptionValues | undefined
    render(<Harness format="xml" onValues={v => { latest = v }} />)
    expect(screen.queryByTestId('filter-xml-attr-row-0')).toBeNull()
    fireEvent.click(screen.getByTestId('filter-xml-attr-add'))
    fireEvent.click(screen.getByTestId('filter-xml-attr-add'))
    const [first, second] = screen.getAllByLabelText('Element')
    fireEvent.change(first, { target: { value: 'TocEntry' } })
    fireEvent.change(second, { target: { value: '*' } })
    // XML names keep their case.
    expect(latest?.xmlAttributes).toEqual([{ element: 'TocEntry', attributes: [] }, { element: '*', attributes: [] }])
    fireEvent.click(screen.getByTestId('filter-xml-attr-row-delete-0'))
    expect(latest?.xmlAttributes).toEqual([{ element: '*', attributes: [] }])
  })

  it('shows XML attribute rows read-only without add or delete', () => {
    render(<Harness format="xml" readOnly stored={{ xml: { ...DEFAULT_XML, attributes: { TocEntry: ['Title'] } } }} />)
    const row = screen.getByTestId('filter-xml-attr-row-0')
    const element = within(row).getByLabelText('Element') as HTMLInputElement
    expect(element.value).toBe('TocEntry')
    expect(element.disabled).toBe(true)
    expect((within(row).getByTestId('filter-xml-attr-attributes-0') as HTMLButtonElement).disabled).toBe(true)
    expect(screen.queryByTestId('filter-xml-attr-row-delete-0')).toBeNull()
    expect(screen.queryByTestId('filter-xml-attr-add')).toBeNull()
  })

  it('sets where an XML file stores its character limit', async () => {
    const user = userEvent.setup()
    let latest: FilterOptionValues | undefined
    render(<Harness format="xml" onValues={v => { latest = v }} />)
    // No limit: there is no name to type.
    expect(screen.queryByTestId('filter-xml-limit-name')).toBeNull()

    await user.click(within(screen.getByTestId('filter-xml-limit-kind')).getByRole('radio', { name: 'Attribute' }))
    await user.type(screen.getByTestId('filter-xml-limit-name'), 'maxlen')
    expect(latest).toMatchObject({ xmlLimitKind: 'attribute', xmlLimitName: 'maxlen' })

    await user.click(within(screen.getByTestId('filter-xml-limit-kind')).getByRole('radio', { name: 'None' }))
    expect(latest?.xmlLimitKind).toBe('')
    expect(screen.queryByTestId('filter-xml-limit-name')).toBeNull()
  })

  it('disables every control when read-only', () => {
    render(<Harness format="xlsx" readOnly />)
    expect((screen.getByTestId('filter-inline-html') as HTMLInputElement).disabled).toBe(true)
    expect((screen.getByTestId('filter-xlsx-header-row') as HTMLInputElement).disabled).toBe(true)
    expect(screen.queryByTestId('filter-xlsx-target-add')).toBeNull()
  })

  it('adds a tag pattern by hand and from a preset, and deletes one, for Markdown', async () => {
    const user = userEvent.setup()
    let latest: FilterOptionValues | undefined
    render(<Harness format="markdown" onValues={v => { latest = v }} />)
    expect(screen.queryByTestId('filter-inline-html')).toBeNull()
    fireEvent.click(screen.getByTestId('filter-tag-pattern-add'))
    fireEvent.change(screen.getByTestId('filter-tag-pattern-regex-0').querySelector('input') ?? screen.getByTestId('filter-tag-pattern-regex-0'), { target: { value: '\\[[^\\]]+\\]' } })
    expect(latest?.tagPatterns).toEqual([{ name: '', pattern: '\\[[^\\]]+\\]' }])
    await user.click(screen.getByTestId('filter-tag-pattern-presets'))
    await user.click(await screen.findByTestId('filter-tag-pattern-preset-Template tag'))
    expect(latest?.tagPatterns?.map(p => p.name)).toEqual(['', 'Template tag'])
    fireEvent.click(screen.getByTestId('filter-tag-pattern-delete-0'))
    expect(latest?.tagPatterns?.map(p => p.name)).toEqual(['Template tag'])
  })

  it('shows tag patterns read-only without add or delete', () => {
    render(<Harness format="txt" readOnly />)
    expect(screen.getByTestId('filter-tag-patterns')).toBeTruthy()
    expect(screen.queryByTestId('filter-tag-pattern-add')).toBeNull()
  })
})

describe('FilterOptionsEditor for regex text', () => {
  it('edits the rules, from a preset too, beside the tag patterns', async () => {
    const user = userEvent.setup()
    let latest: FilterOptionValues | undefined
    render(<Harness format="regex" onValues={v => { latest = v }} />)
    expect(screen.getByTestId('filter-tag-patterns')).toBeTruthy()
    expect(screen.queryByTestId('filter-inline-html')).toBeNull()
    await user.click(screen.getByTestId('filter-regex-rule-presets'))
    await user.click(await screen.findByTestId('filter-regex-rule-preset-Quoted text'))
    expect(latest?.regexRules).toEqual([{ name: 'Quoted text', pattern: expect.stringContaining('(?P<source>') }])
    await user.type(screen.getByTestId('filter-regex-rule-name-0'), '!')
    expect(latest?.regexRules[0].name).toBe('Quoted text!')
    // The box only wraps: a pasted or typed line break is no part of the rule.
    fireEvent.change(screen.getByTestId('filter-regex-rule-regex-0'), { target: { value: '(?P<source>a)\r\n' } })
    expect(latest?.regexRules[0].pattern).toBe('(?P<source>a)')
    await user.type(screen.getByTestId('filter-regex-rule-regex-0'), '{Enter}b')
    expect(latest?.regexRules[0].pattern).toBe('(?P<source>a)b')
    await user.click(screen.getByTestId('filter-regex-rule-delete-0'))
    expect(latest?.regexRules).toEqual([])
  })
})
