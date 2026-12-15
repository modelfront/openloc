// Which target languages a project's step runs for, as one button in the
// step's row: "All languages", "Only DE" or "All except JA". Its popover holds
// the choice and, for the two limited ones, the languages. A job of a language
// the step does not run for has no task for it.
import { useQuery } from '@tanstack/react-query'
import { ChevronDown } from 'lucide-react'
import { listLanguages, type StepLanguageScope } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { cn } from '@/lib/utils'
import { stepRunsForNone } from '@/lib/workflow-steps'
import { Button } from '@/components/ui/button'
import { CheckboxList } from '@/components/ui/checkbox-list'
import { ChoiceToggle, type ChoiceToggleOption } from '@/components/ui/choice-toggle'
import { LanguageCode } from '@/components/ui/language-code'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { namedLanguages } from '@/components/lang-options'

/** The three choices, in the order the toggle offers them. */
const SCOPE_WORDS: Record<StepLanguageScope, string> = { all: 'All languages', only: 'Only', except: 'All except' }

const SCOPE_OPTIONS: ChoiceToggleOption<StepLanguageScope>[] =
  (Object.keys(SCOPE_WORDS) as StepLanguageScope[]).map(value => ({ value, label: SCOPE_WORDS[value] }))

export function StepLanguagesPicker({ index, scope, languages, targetLanguages, onChange }: {
  /** The row's position, for the labels and the test ids. */
  index: number
  scope: StepLanguageScope
  /** The languages `only` or `except` names. */
  languages: string[]
  targetLanguages: string[]
  onChange: (change: { language_scope?: StepLanguageScope; scope_languages?: string[] }) => void
}) {
  const { data: allLanguages } = useQuery({ queryKey: queryKeys.languages.all, queryFn: listLanguages })
  const limited = scope !== 'all'
  // In the project's order, so the button reads the same whatever was ticked first.
  const picked = targetLanguages.filter(code => languages.includes(code))
  // "Only" with no language, or "All except" every one, runs for nothing: the
  // row is unfinished.
  const unfinished = stepRunsForNone({ language_scope: scope, scope_languages: languages }, targetLanguages)

  return (
    <Popover>
      <PopoverTrigger
        render={
          <Button
            variant={limited ? 'outline' : 'ghost'}
            className={cn('h-input w-full min-w-0 justify-between font-normal', !limited && 'text-muted-foreground')}
            aria-label={`Languages step ${index + 1} runs for: ${SCOPE_WORDS[scope]} ${picked.join(', ')}`.trim()}
            aria-invalid={unfinished}
            data-testid={`workflow-step-languages-${index}`}
          />
        }
      >
        <span className="min-w-0 truncate">
          {SCOPE_WORDS[scope]}
          {picked.map((code, i) => (
            <span key={code}>{i > 0 ? ', ' : ' '}<LanguageCode code={code} /></span>
          ))}
          {picked.length === 0 && unfinished && '…'}
        </span>
        <ChevronDown aria-hidden className="text-muted-foreground" />
      </PopoverTrigger>
      <PopoverContent align="start">
        <ChoiceToggle
          size="sm"
          fill
          value={scope}
          onChange={language_scope => onChange({ language_scope })}
          options={SCOPE_OPTIONS}
          aria-label={`Languages step ${index + 1} runs for`}
          data-testid={`workflow-step-scope-${index}`}
        />
        {limited && (
          <CheckboxList
            label={scope === 'only' ? 'Runs for' : 'Skips'}
            items={namedLanguages(targetLanguages, allLanguages).map(({ code, name }) => ({
              key: code,
              label: <>{name} <LanguageCode code={code} className="text-muted-foreground" /></>,
            }))}
            selected={new Set(languages)}
            onChange={next => onChange({ scope_languages: targetLanguages.filter(code => next.has(code)) })}
            data-testid={`workflow-step-scope-languages-${index}`}
          />
        )}
      </PopoverContent>
    </Popover>
  )
}
