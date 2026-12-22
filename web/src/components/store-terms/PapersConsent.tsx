import { Fragment, type ReactNode } from 'react'
import type { Paper } from '../../api'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { TextLink } from '@/components/ui/text-link'

/** "the A, the B and the C", each name a link to its paper; `tone` as TextLink's. */
export function paperNames(papers: Paper[], tone?: 'inherit'): ReactNode {
  return papers.map((p, i) => (
    <Fragment key={p.id}>
      {i === 0 ? '' : i === papers.length - 1 ? ' and ' : ', '}
      the <TextLink href={p.url} newTab newTabIcon={false} wrap tone={tone} underlined={!!tone}>{p.name}</TextLink>
    </Fragment>
  ))
}

/**
 * The one tick of a shared server, built from the server's list: the papers
 * to accept for the organization, then the ones to read. A new paper or
 * version changes nothing here.
 */
export function PapersConsent({ papers, checked, onChange, className }: {
  papers: Paper[]
  checked: boolean
  onChange: (checked: boolean) => void
  className?: string
}) {
  const accept = papers.filter(p => p.accept)
  const read = papers.filter(p => !p.accept)
  return (
    <CheckboxField
      size="legal"
      checked={checked}
      onChange={onChange}
      className={className}
      data-testid="accept-papers"
      label={<>
        {accept.length > 0 && <>I accept {paperNames(accept)} for this organization.</>}
        {accept.length > 0 && read.length > 0 && ' '}
        {read.length > 0 && <>I have read {paperNames(read)}.</>}
      </>}
    />
  )
}
