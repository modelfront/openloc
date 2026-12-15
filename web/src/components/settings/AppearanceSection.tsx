import { useState, type ReactNode } from 'react'
import { useThemeSwitch } from '@/hooks/useThemeSwitch'
import { Sun, Moon, Monitor, Plus, Pencil, Check, Palette as PaletteIcon } from 'lucide-react'
import { toast } from 'sonner'
import { Button } from '../ui/button'
import { Switch } from '../ui/switch'
import { DeleteButton } from '../ui/delete-button'
import { DuplicateButton } from '../ui/duplicate-button'
import { ChoiceToggle, type ChoiceToggleOption } from '../ui/choice-toggle'
import { useAppearance } from '../../hooks/useAppearance'
import { useApricotO } from '../../hooks/useApricotO'
import { toggleApricotO } from '../../lib/apricot-o'
import { Apricot } from '../layout/wordmark-themes'
import {
  eventPalette,
  formatEventDays,
  palettesForMode,
  shownEventPalette,
  EVENT_PALETTES,
  DEFAULT_DARK_ID,
  DEFAULT_LIGHT_ID,
  type Palette,
  type PaletteMode,
} from '../../lib/palettes'
import { SettingsCard } from '../layout/SettingsCard'
import { LoadFailed } from '../layout/LoadFailed'
import { LoadingPlaceholder } from '../layout/LoadingPlaceholder'
import { PalettePreview } from './PalettePreview'
import { PaletteEditorDialog, type EditorTarget } from './PaletteEditorDialog'

const MODES: ChoiceToggleOption<'light' | 'dark' | 'system'>[] = [
  { value: 'light', label: 'Light', icon: Sun },
  { value: 'dark', label: 'Dark', icon: Moon },
  { value: 'system', label: 'System', icon: Monitor },
]

export function AppearanceSection() {
  const { theme, setTheme } = useThemeSwitch()
  const { appearance, loaded, loadError, reload, save, saveConfirmed, leaveEventTheme } = useAppearance()
  // The event theme on screen: picked by hand, or on its days.
  const event = shownEventPalette(appearance)
  const eventIsAuto = !!event && !eventPalette(appearance.event_palette)
  const apricotO = useApricotO()
  const [editor, setEditor] = useState<EditorTarget>(null)

  const selectPalette = (mode: PaletteMode, id: string) =>
    save({
      ...appearance,
      [mode === 'dark' ? 'dark_palette' : 'light_palette']: id,
    })

  const savePalette = async (p: Palette) => {
    const exists = appearance.custom_palettes.some(c => c.id === p.id)
    const custom_palettes = exists
      ? appearance.custom_palettes.map(c => (c.id === p.id ? p : c))
      : [...appearance.custom_palettes, p]
    // Newly created palettes also become the active one for their mode.
    const activeKey = p.mode === 'dark' ? 'dark_palette' : 'light_palette'
    // The editor closes only once the server has the palette: if the save
    // does not go through, the user's palette is still there to retry.
    if (!(await saveConfirmed({ ...appearance, custom_palettes, [activeKey]: exists ? appearance[activeKey] : p.id }))) return
    setEditor(null)
    toast.success(exists ? 'Palette updated' : 'Palette created')
  }

  const deletePalette = async (p: Palette) => {
    const custom_palettes = appearance.custom_palettes.filter(c => c.id !== p.id)
    // If the deleted palette was active, fall back to the mode's default.
    const next = { ...appearance, custom_palettes }
    if (appearance.dark_palette === p.id) next.dark_palette = DEFAULT_DARK_ID
    if (appearance.light_palette === p.id) next.light_palette = DEFAULT_LIGHT_ID
    if (await saveConfirmed(next)) toast.success('Palette deleted')
  }

  const mode = MODES.find(m => m.value === theme)
  const paletteName = (m: PaletteMode, id: string) =>
    palettesForMode(m, appearance.custom_palettes).find(p => p.id === id)?.name ?? id
  const darkName = paletteName('dark', appearance.dark_palette)
  const lightName = paletteName('light', appearance.light_palette)
  const modeShown = theme === 'dark' ? darkName : theme === 'light' ? lightName : `${darkName} / ${lightName}`
  const shown = event ? `${event.name} event theme${eventIsAuto ? ' (its days)' : ''}` : modeShown
  // Picking a mode leaves the event theme, as the header's theme button does.
  const chooseMode = (t: 'light' | 'dark' | 'system') => {
    setTheme(t)
    if (event) leaveEventTheme()
  }
  const newPalette = (m: PaletteMode) => <NewPaletteButton onClick={() => setEditor({ kind: 'new', mode: m })} />

  return (
    <SettingsCard
      title="Appearance"
      icon={<PaletteIcon />}
      summary={mode ? `${mode.label} · ${shown}` : shown}
      toolbar={
        <ChoiceToggle
          aria-label="Theme"
          options={MODES}
          value={mode?.value ?? null}
          onChange={chooseMode}
        />
      }
      description="Your palette choices are saved to your account and follow you across organizations."
    >

      {!loaded ? (
        loadError
          ? <LoadFailed what="appearance" error={loadError} onRetry={reload} />
          : <LoadingPlaceholder message="Loading your appearance..." />
      ) : (
        <>
        <PaletteGroup
          title="Dark palette"
          selectedId={appearance.dark_palette}
          palettes={palettesForMode('dark', appearance.custom_palettes)}
          onSelect={id => selectPalette('dark', id)}
          action={newPalette('dark')}
          onDuplicate={p => setEditor({ kind: 'new', mode: p.mode, seed: p })}
          onEdit={p => setEditor({ kind: 'edit', palette: p })}
          onDelete={deletePalette}
        />

        <div className="h-6" />

        <PaletteGroup
          title="Light palette"
          selectedId={appearance.light_palette}
          palettes={palettesForMode('light', appearance.custom_palettes)}
          onSelect={id => selectPalette('light', id)}
          action={newPalette('light')}
          onDuplicate={p => setEditor({ kind: 'new', mode: p.mode, seed: p })}
          onEdit={p => setEditor({ kind: 'edit', palette: p })}
          onDelete={deletePalette}
        />

        <div className="h-6" />

        <PaletteGroup
          title="Event themes"
          titleToggle={{ pressed: apricotO, onToggle: toggleApricotO }}
          description="Shown in place of your dark and light palettes until you turn it off here or with the theme button in the header. Each one also turns on by itself on its days."
          selectedId={event?.id ?? ''}
          note={formatEventDays}
          palettes={EVENT_PALETTES}
          onSelect={id => save({ ...appearance, event_palette: id })}
          action={(event || apricotO) && (
            <div className="flex items-center gap-1">
              {apricotO && (
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  onClick={toggleApricotO}
                  endIcon={<Apricot />}
                  aria-label="Turn off the apricot in the logo"
                  className={GROUP_ACTION_CLASS}
                >
                  Turn off
                </Button>
              )}
              {event && (
                <Button type="button" variant="ghost" size="sm" onClick={leaveEventTheme} className={GROUP_ACTION_CLASS}>
                  Turn off
                </Button>
              )}
            </div>
          )}
          onDuplicate={p => setEditor({ kind: 'new', mode: p.mode, seed: p })}
          onEdit={p => setEditor({ kind: 'edit', palette: p })}
          onDelete={deletePalette}
        />

        <div className="mt-3 flex items-center gap-2">
          <Switch
            checked={appearance.event_auto}
            onCheckedChange={on => save({ ...appearance, event_auto: on })}
            aria-label="Turn event themes on automatically on their days"
            data-testid="event-auto-switch"
          />
          <span className="text-xs text-gray-700 dark:text-gray-300">Turn event themes on automatically on their days</span>
        </div>
        </>
      )}

      <PaletteEditorDialog target={editor} onClose={() => setEditor(null)} onSave={savePalette} />
    </SettingsCard>
  )
}

const GROUP_ACTION_CLASS = 'text-xs text-gray-500 dark:text-gray-400 hover:text-gray-900 dark:hover:text-gray-100'

function NewPaletteButton({ onClick }: { onClick: () => void }) {
  return (
    <Button type="button" variant="ghost" size="sm" onClick={onClick} startIcon={<Plus />} className={GROUP_ACTION_CLASS}>
      New palette
    </Button>
  )
}

interface GroupProps {
  title: string
  /** A short line under each palette's name (an event theme's days). */
  note?: (p: Palette) => string
  /** Makes the title a toggle button (the hidden apricot O on "Event themes"). */
  titleToggle?: { pressed: boolean; onToggle: () => void }
  description?: string
  selectedId: string
  palettes: Palette[]
  onSelect: (id: string) => void
  /** The button at the end of the title row. */
  action?: ReactNode
  onDuplicate: (p: Palette) => void
  onEdit: (p: Palette) => void
  onDelete: (p: Palette) => void
}

function PaletteGroup({ title, note, titleToggle, description, selectedId, palettes, onSelect, action, onDuplicate, onEdit, onDelete }: GroupProps) {
  return (
    <div role="group" aria-label={title}>
      <div className="flex items-center justify-between mb-2 min-h-8">
        <div>
          <h3 className="text-sm font-medium text-gray-700 dark:text-gray-300">
            {titleToggle ? (
              // eslint-disable-next-line no-restricted-syntax -- a toggle that reads as the plain heading: a hidden extra, not an action button
              <button type="button" aria-pressed={titleToggle.pressed} onClick={titleToggle.onToggle} className="cursor-pointer rounded-sm">
                {title}
              </button>
            ) : title}
          </h3>
          {description && <p className="text-xs text-muted-foreground">{description}</p>}
        </div>
        {action}
      </div>
      <div className="grid grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 gap-3">
        {palettes.map(p => {
          const selected = p.id === selectedId
          return (
            <div
              key={p.id}
              className={`group relative rounded-lg border p-2 cursor-pointer transition-colors ${
                selected
                  ? 'border-primary ring-1 ring-ring'
                  : 'border-gray-200 dark:border-gray-700 hover:border-gray-300 dark:hover:border-gray-600'
              }`}
              onClick={() => onSelect(p.id)}
              data-testid={`palette-${p.id}`}
              data-selected={selected}
            >
              <PalettePreview anchors={p.anchors} className="h-14" />
              <div className="mt-1.5 flex items-center gap-1">
                {selected && <Check className="w-3.5 h-3.5 text-primary shrink-0" />}
                <span className="text-xs font-medium text-gray-900 dark:text-gray-100 truncate">{p.name}</span>
                {/* Duplicate works on any palette (incl. built-ins): an
                    editable custom copy. Only real customs get Edit / Delete. */}
                <span className="ml-auto flex items-center gap-0.5">
                  <DuplicateButton
                    size="icon-xs"
                    onClick={e => { e.stopPropagation(); onDuplicate(p) }}
                    aria-label={`Duplicate ${p.name}`}
                  />
                  {!p.builtin && (
                    <>
                      <Button
                        variant="ghost"
                        size="icon-xs"
                        onClick={e => { e.stopPropagation(); onEdit(p) }}
                        className="text-gray-400 hover:text-gray-900 dark:hover:text-gray-100"
                        aria-label={`Edit ${p.name}`}
                      >
                        <Pencil className="w-3 h-3" />
                      </Button>
                      <DeleteButton
                        size="icon-xs"
                        onClick={e => { e.stopPropagation(); onDelete(p) }}
                        aria-label={`Delete ${p.name}`}
                      />
                    </>
                  )}
                </span>
              </div>
              {note?.(p) && <p className="text-xs text-muted-foreground">{note(p)}</p>}
            </div>
          )
        })}
      </div>
    </div>
  )
}
