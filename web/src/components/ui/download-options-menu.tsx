// DownloadOptionsMenu — the Download button and its menu of choices: an
// OptionsMenu with the download icon, whose label says so while a download
// runs. It only shows the choices; what a choice downloads is the caller's
// (DownloadMenu for files and jobs, AnalysisExportMenu for a saved analysis,
// TMExportMenu for a translation memory).

import { Download } from 'lucide-react'

import { OptionsMenu, type MenuOption, type OptionsMenuProps } from './options-menu'

export type DownloadOption<K extends string> = MenuOption<K>

type Props<K extends string> = Omit<OptionsMenuProps<K>, 'icon' | 'label' | 'guide'> & {
  /** A download is running: the label says so and the button is disabled. */
  busy?: boolean
  /** The button's text; "Download" when left out. */
  label?: string
}

export function DownloadOptionsMenu<K extends string>({
  busy = false,
  disabled = false,
  label = 'Download',
  ...menu
}: Props<K>) {
  return (
    <OptionsMenu
      icon={Download}
      label={busy ? 'Downloading…' : label}
      disabled={busy || disabled}
      {...menu}
    />
  )
}
