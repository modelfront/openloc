import type { PortalSetup } from '@/api'
import { Combobox } from '@/components/ui/combobox'
import { STEP_TYPE_PRESETS } from '@/components/ui/chip-presets'
import { Hint } from '@/components/ui/tooltip'
import { EngineLogos } from '@/components/ai/EngineLogos'
import { setupLanguageCount } from '@/lib/portal'

/**
 * The portal setup, out of the way at the top of the page: who translates
 * (AI, a person, or the Hybrid icon for both), the setup's name, the logos of
 * its engines and how many languages it takes. Most users never change it.
 */
export function PortalSetupPicker({ setups, value, onChange, disabled, disabledReason }: {
  setups: PortalSetup[]
  value: string
  onChange: (id: string) => void
  disabled?: boolean
  /** Why it cannot change now (a draft holds files made with it). */
  disabledReason?: string
}) {
  const options = setups.map(s => ({
    value: String(s.id),
    label: s.name,
    icon: <KindIcon setup={s} />,
    keywords: s.engines.map(e => e.name).join(' '),
    chip: <SetupFacts setup={s} testId={`portal-setup-facts-${s.id}`} />,
    triggerChip: <SetupFacts setup={s} />,
  }))
  const picker = (
    <Combobox
      value={value}
      onChange={onChange}
      options={options}
      placeholder="Organization default"
      aria-label="Setup"
      disabled={disabled}
      // Setup names are free text an admin writes: the field is wide enough
      // for a name with its logos and languages, the list for longer names.
      className="w-96 max-w-full"
      contentClassName="w-[28rem] max-w-[calc(100vw-2rem)]"
      data-testid="portal-setup"
    />
  )
  return disabled && disabledReason ? <Hint label={disabledReason}><span>{picker}</span></Hint> : picker
}

/** A setup's engine logos and its language count. */
function SetupFacts({ setup, testId }: { setup: PortalSetup; testId?: string }) {
  return (
    <span className="inline-flex items-center gap-1" data-testid={testId}>
      {/* Only a step that runs on its own uses them; people need no logo. */}
      {(setup.kind === 'ai' || setup.automated) && <EngineLogos engines={setup.engines} />}
      <LanguageCount setup={setup} />
    </span>
  )
}

/** "3 languages", or "Any language" for a setup with no language list. */
function LanguageCount({ setup }: { setup: PortalSetup }) {
  const count = setupLanguageCount(setup)
  return (
    <span className="text-xs text-muted-foreground">
      {count == null ? 'Any language' : `${count} ${count === 1 ? 'language' : 'languages'}`}
    </span>
  )
}

/** Who translates, with the step types' icons: a person, or AI (or both)
 *  while no engine is known. Once the engines are known their logos, beside
 *  the name, stand for the AI: an AI setup needs no icon, and one with a
 *  person too shows the person's. */
function KindIcon({ setup }: { setup: PortalSetup }) {
  const logos = setup.engines.length > 0 && (setup.kind === 'ai' || setup.automated)
  if (setup.kind === 'ai' && logos) return null
  const [preset, label] = setup.kind === 'ai' ? [STEP_TYPE_PRESETS.ai, 'AI']
    : setup.automated && !logos ? [STEP_TYPE_PRESETS.hybrid, 'AI and human']
    : [STEP_TYPE_PRESETS.human, 'Human']
  return <preset.Icon aria-label={label} className="size-4 text-muted-foreground" />
}
