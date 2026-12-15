import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { getAppearance, updateAppearance, type Appearance } from '../api/appearance'
import { isDemoReadOnly } from '../lib/demo'
import { queryKeys } from '../lib/query-keys'
import { autoEvent, DEFAULT_DARK_ID, DEFAULT_LIGHT_ID, eventPalette, readCachedAppearance, shownEventPalette, type Palette } from '../lib/palettes'

const DEFAULTS: Appearance = {
  light_palette: DEFAULT_LIGHT_ID,
  dark_palette: DEFAULT_DARK_ID,
  event_palette: '',
  event_auto: true,
  event_auto_off: '',
  custom_palettes: [],
}

/** The appearance saved in this browser, filled out with the defaults. */
const cachedOrDefaults = (): Appearance => ({ ...DEFAULTS, ...readCachedAppearance() })

/**
 * Reads + writes the current user's appearance. Saving updates the
 * `['appearance']` query cache optimistically, so PaletteProvider re-applies the
 * new colors instantly (no wait for the round-trip).
 *
 * `anonymous` is for signed-out pages, which have no account to read or save:
 * it starts from the appearance saved in this browser, and a save changes only
 * the query cache, which PaletteProvider then applies and saves in the browser.
 */
export function useAppearance({ anonymous = false }: { anonymous?: boolean } = {}) {
  const qc = useQueryClient()
  const { data, error, refetch } = useQuery({
    queryKey: queryKeys.appearance.current,
    queryFn: getAppearance,
    staleTime: Infinity,
    retry: false,
    enabled: !anonymous,
  })
  // Signed in, nothing may be saved before the stored appearance is here.
  const loaded = anonymous || !!data

  // Raw useMutation: the optimistic update and its rollback need onMutate,
  // which useMutationWithToast does not offer.
  const mut = useMutation({
    mutationFn: updateAppearance,
    onMutate: async (next: Appearance) => {
      await qc.cancelQueries({ queryKey: queryKeys.appearance.current })
      const prev = qc.getQueryData<Appearance>(queryKeys.appearance.current)
      qc.setQueryData(queryKeys.appearance.current, next)
      return { prev }
    },
    onError: (e, _next, ctx) => {
      if (ctx?.prev) qc.setQueryData(queryKeys.appearance.current, ctx.prev)
      // The demo organization's refusal has its own notice (main.tsx).
      if (!isDemoReadOnly(e)) toast.error('Failed to save appearance')
    },
    onSuccess: saved => qc.setQueryData(queryKeys.appearance.current, saved),
  })

  const appearance = data ?? (anonymous ? cachedOrDefaults() : DEFAULTS)
  /** What a save sends, or null (and an error shown) when it must not send. */
  const prepare = (picked: Appearance): Appearance | null => {
    // Signed in, a save writes the whole row: before the stored appearance
    // has loaded (or when its read failed), the defaults would overwrite it.
    if (!loaded) {
      toast.error("Your appearance settings aren't loaded, so nothing was saved. Reload the page and try again.")
      return null
    }
    // An event theme that no longer exists would make the server refuse the
    // whole save; it shows as none, so it is saved as none.
    return {
      ...picked,
      event_palette: eventPalette(picked.event_palette) ? picked.event_palette : '',
      event_auto_off: eventPalette(picked.event_auto_off?.split(':')[0]) ? picked.event_auto_off : '',
    }
  }

  /** Sends the save, or returns false having sent nothing (and said so). */
  const save = (picked: Appearance): boolean => {
    const next = prepare(picked)
    if (!next) return false
    if (anonymous) qc.setQueryData(queryKeys.appearance.current, next)
    else mut.mutate(next)
    return true
  }

  /** Saves and resolves once the server has it: true, or false when nothing
   *  was sent or the save failed (its error already shown, the cache rolled
   *  back). For a caller that must not say "done" before it is. */
  const saveConfirmed = async (picked: Appearance): Promise<boolean> => {
    const next = prepare(picked)
    if (!next) return false
    if (anonymous) {
      qc.setQueryData(queryKeys.appearance.current, next)
      return true
    }
    try {
      await mut.mutateAsync(next)
      return true
    } catch {
      return false
    }
  }

  return {
    appearance,
    /** Signed in: the stored appearance is here (until then nothing saves). */
    loaded,
    loadError: anonymous ? null : error,
    reload: () => { void refetch() },
    save,
    saveConfirmed,
    /** Leave the event theme: the light and dark palettes show again. A theme
     *  on its own days stays off until its next occurrence. */
    leaveEventTheme: (): boolean => {
      const auto = autoEvent(appearance, new Date())
      return save({ ...appearance, event_palette: '', event_auto_off: auto ? auto.occurrence : appearance.event_auto_off })
    },
    saving: mut.isPending,
  }
}

/**
 * The event theme on screen (picked, or on its days), or null. It reads what
 * PaletteProvider fetched, or the copy saved in this browser, and never
 * fetches: it runs above the sign-in check, where a 401 would send a
 * signed-out page to the login.
 */
export function useEventTheme(): Palette | null {
  const { data } = useQuery({
    queryKey: queryKeys.appearance.current,
    queryFn: getAppearance,
    staleTime: Infinity,
    enabled: false,
  })
  return shownEventPalette(data ?? readCachedAppearance())
}
