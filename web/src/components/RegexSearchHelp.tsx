import { Fragment, useRef, useState, type ReactNode } from 'react'
import { CircleHelp, Regex } from 'lucide-react'
import type { PopoverRoot } from '@base-ui/react/popover'
import { Button } from '@/components/ui/button'
import { IN_FIELD, REGEX_TOGGLE_LABEL } from './editor-toolbar/parts'
import { Popover, PopoverContent, PopoverDescription, PopoverTitle, PopoverTrigger } from '@/components/ui/popover'
import { InlineCode } from '@/components/ui/inline-code'
import { NAME_REGEX_HELP_PATTERNS } from '@/lib/name-filter'
import { QA_REGEX_HELP_PATTERNS, SEGMENT_REGEX_HELP_PATTERNS, TM_REGEX_HELP_PATTERNS, type RegexHelpPattern } from '@/lib/regex-help-patterns'

/** Which regex the card describes: the editor's segment search (Go RE2 on the
 *  server), the TM entry search (Postgres), a QA profile's regex rule (Go
 *  RE2, checked on save), or the name search of a list filtered in the browser
 *  (JavaScript). */
export type RegexHelpVariant = 'segments' | 'tm' | 'qa' | 'names'

interface Copy {
  title: string
  label: string
  patterns: RegexHelpPattern[]
  intro: ReactNode
  bullets: ReactNode[]
}

const containsBullet = (exact: string) => (
  <>
    It&rsquo;s &ldquo;contains&rdquo;, not &ldquo;equals&rdquo; — <InlineCode>error</InlineCode> also finds
    &ldquo;errors&rdquo;. Use <InlineCode>^…$</InlineCode>{exact} for exact.
  </>
)

const searchCopy = (patterns: RegexHelpPattern[], target: string, item: string, exact: string, invalid: string, syntax?: ReactNode): Copy => ({
  title: 'Regex search',
  label: 'How regex search works',
  patterns,
  intro: (
    <>
      The pattern matches anywhere in the text (&ldquo;contains&rdquo;), in the fields
      {' '}<strong>Search in</strong> picks: Both, Source or {target}. Case sensitive
      controls case — no slashes or flags needed.
    </>
  ),
  bullets: [
    containsBullet(exact),
    <>With Search in set to Both, {item} matches if either side matches.</>,
    ...(syntax ? [syntax] : []),
    <>Invalid pattern (e.g. a lone <InlineCode>(</InlineCode>) → {invalid}</>,
  ],
})

const COPY: Record<RegexHelpVariant, Copy> = {
  segments: searchCopy(SEGMENT_REGEX_HELP_PATTERNS, 'Translation', 'a segment', '', 'inline error + honest 0 / N badge.',
    <>RE2 syntax: no lookahead and no backreferences.</>),
  tm: searchCopy(TM_REGEX_HELP_PATTERNS, 'Target', 'an entry', ', or tick Exact', 'inline error, no results.'),
  names: {
    title: 'Regex search',
    label: 'How regex search works',
    patterns: NAME_REGEX_HELP_PATTERNS,
    intro: (
      <>
        The pattern matches anywhere in the name (&ldquo;contains&rdquo;) and ignores case — no
        slashes or flags needed.
      </>
    ),
    bullets: [
      containsBullet(''),
      <>Invalid pattern (e.g. a lone <InlineCode>(</InlineCode>) → inline error, no results.</>,
    ],
  },
  qa: {
    title: 'Regex patterns',
    label: 'How regex patterns work',
    patterns: QA_REGEX_HELP_PATTERNS,
    intro: (
      <>
        The pattern matches anywhere in the text (&ldquo;contains&rdquo;), as the editor shows it: a tag is its
        label, such as <InlineCode>&lt;1&gt;</InlineCode>. <strong>Ignore case</strong> controls case — no
        slashes or flags needed.
      </>
    ),
    bullets: [
      containsBullet(''),
      <>RE2 syntax: no lookahead and no backreferences.</>,
      <>A pattern that matches empty text, such as <InlineCode>a*</InlineCode>, is refused.</>,
      <>Invalid pattern (e.g. a lone <InlineCode>(</InlineCode>) → the reason shows under the field when you save.</>,
    ],
  },
}

interface RegexToggle {
  pressed: boolean
  onToggle: (on: boolean) => void
  testId: string
}

/**
 * The regex cheat sheet in a popover. Its trigger is the (?) help icon next to
 * a regex field (the Regex checkbox of a search options row, or a QA regex
 * rule's pattern), or, with `toggle`, the .* Regex toggle inside a search box:
 * a click turns the option on or off, and a hover shows the card.
 * A popover, not a tooltip: it stays open while the pointer travels into the
 * card — a hover tooltip dismisses the moment the mouse leaves the tiny icon,
 * which makes a reference card this size effectively unreadable.
 * The help icon is a sibling of the checkbox label, NOT inside it — a button
 * nested in the label would toggle the checkbox on click.
 */
export function RegexSearchHelp({ variant = 'segments', toggle }: { variant?: RegexHelpVariant; toggle?: RegexToggle }) {
  const copy = COPY[variant]
  const [open, setOpen] = useState(false)
  // The pointer type of the last press on the toggle.
  const pointer = useRef<string | null>(null)
  return (
    <Popover
      // As a toggle, a mouse click or Enter is the option's and leaves the card
      // as it is; a hover opens the card. Keyboard and touch have no hover:
      // keyboard focus opens it, and so does a tap, next to toggling.
      {...toggle && {
        open,
        onOpenChange: (next: boolean, details: PopoverRoot.ChangeEventDetails) => {
          if (details.reason === 'trigger-press' && pointer.current !== 'touch') return
          setOpen(next)
        },
      }}
    >
      <PopoverTrigger
        openOnHover
        delay={100}
        render={toggle ? (
          <Button
            variant="ghost"
            size="icon-xs"
            className={IN_FIELD}
            aria-pressed={toggle.pressed}
            aria-label={REGEX_TOGGLE_LABEL}
            onClick={() => toggle.onToggle(!toggle.pressed)}
            onPointerDown={e => { pointer.current = e.pointerType }}
            onFocus={e => { if (e.currentTarget.matches(':focus-visible')) setOpen(true) }}
            onBlur={() => { pointer.current = null }}
            data-testid={toggle.testId}
          />
        ) : (
          // eslint-disable-next-line no-restricted-syntax -- help popover trigger, not an action button
          <button
            type="button"
            aria-label={copy.label}
            data-testid="regex-help-trigger"
            className="text-gray-400 hover:text-gray-600 dark:hover:text-gray-300 transition-colors"
          />
        )}
      >
        {toggle ? <Regex className="size-3.5" /> : <CircleHelp className="h-3.5 w-3.5" />}
      </PopoverTrigger>
      <PopoverContent
        side="bottom" align="start" size="compact" className="w-auto max-w-md" data-testid="regex-help-card"
        // The toggle keeps the focus, so Enter and Space still turn it on or off.
        initialFocus={toggle ? false : undefined}
      >
        <PopoverTitle>{copy.title}</PopoverTitle>
        <PopoverDescription>{copy.intro}</PopoverDescription>
        <div className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
          {copy.patterns.map(p => (
            <Fragment key={p.pattern}>
              <InlineCode className="justify-self-start whitespace-nowrap">{p.pattern}</InlineCode>
              <span className="text-muted-foreground">{p.desc}</span>
            </Fragment>
          ))}
        </div>
        <ul className="list-disc space-y-0.5 pl-4 text-muted-foreground">
          {copy.bullets.map((b, i) => <li key={i}>{b}</li>)}
        </ul>
      </PopoverContent>
    </Popover>
  )
}
