import { Copy, FileOutput } from 'lucide-react'
import type { PortalText, PortalTextTranslation } from '@/api'
import { portalStatusChip } from '@/lib/portal'
import { CountMeta } from '@/components/ui/count-meta'
import { DotSeparator } from '@/components/ui/dot-separator'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { Chip } from '@/components/ui/chip'
import { Textarea } from '@/components/ui/textarea'
import { DeleteButton } from '@/components/ui/delete-button'
import { CopyLinkButton } from '@/components/ui/copy-link-button'
import { LanguageCode, LanguagePair } from '@/components/ui/language-code'
import { JustSentFrame } from './PortalResult'

/** A text translated on the spot, with its translations. Kept on this page
 * only, until the next one. */
export interface TextEntry extends PortalText {
  id: string
  text: string
}

/**
 * A text translated on the spot: each language's translation with Copy, or
 * why it failed. Removing it here closes it.
 */
export function TextResult({ entry, onRemove, justSent }: {
  entry: TextEntry
  onRemove: () => void
  /** When it was translated on this page: it is pointed at. */
  justSent?: number
}) {
  const targets = entry.translations.map(t => t.language)
  return (
    <JustSentFrame justSent={justSent} running={false} shown testId="portal-text-result-frame">
      <SettingsCard
        title={textTitle(entry)}
        icon={<FileOutput />}
        summary={<span className="text-xs">
          <LanguagePair source={entry.source_language} targets={targets} />
          <DotSeparator />
          <CountMeta items={[{ count: entry.word_count, noun: 'word' }]} />
        </span>}
        action={<DeleteButton size="icon-sm" aria-label="Remove this text" onClick={onRemove} data-testid="portal-text-result-remove" />}
        data-testid="portal-text-result"
      >
        <div className="space-y-4">
          {entry.translations.map(t => <TextLanguage key={t.language} result={t} />)}
        </div>
      </SettingsCard>
    </JustSentFrame>
  )
}

function TextLanguage({ result }: { result: PortalTextTranslation }) {
  const status = portalStatusChip(result.status)
  return (
    <div className="space-y-2" data-testid={`portal-text-result-${result.language}`}>
      <div className="flex items-center gap-2">
        <LanguageCode code={result.language} />
        <Chip color={status.color}>{status.label}</Chip>
        {result.status === 'done' && (
          <CopyLinkButton
            className="ml-auto"
            url={result.text ?? ''}
            label="Copy"
            icon={Copy}
            toastMessage="Translation copied"
            errorMessage="Could not copy the translation. Select the text and copy it instead."
            data-testid={`portal-text-copy-${result.language}`}
          />
        )}
      </div>
      {result.status === 'done' ? (
        <Textarea
          readOnly
          value={result.text ?? ''}
          rows={6}
          aria-label={`Translation into ${result.language.toUpperCase()}`}
          data-testid={`portal-text-translation-${result.language}`}
        />
      ) : (
        result.error && <p className="text-sm text-muted-foreground">{result.error}</p>
      )}
    </div>
  )
}

/** A text's title: its start, on one line. */
function textTitle(entry: TextEntry): string {
  const line = entry.text.replace(/\s+/g, ' ').trim()
  return line.length > 60 ? `${line.slice(0, 60)}…` : line
}
