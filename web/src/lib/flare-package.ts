// A MadCap Flare project goes into a project as one zip (.zip, or the
// .flprjzip Flare writes), on its own: never mixed with other files.

const ZIP_EXTENSIONS = ['.zip', '.flprjzip']

/** The file picker's `accept` for a Flare project zip. */
export const FLARE_PACKAGE_ACCEPT = ZIP_EXTENSIONS.join(',')

const isFlarePackageFile = (file: File) => {
  const name = file.name.toLowerCase()
  return ZIP_EXTENSIONS.some(ext => name.endsWith(ext))
}

/** What to do with files a person dropped or picked on a project. */
export type SortedUpload =
  | { kind: 'files'; files: File[] }
  | { kind: 'flare'; zip: File }
  | { kind: 'refused'; message: string }

export function sortUpload(files: File[]): SortedUpload {
  if (!files.some(isFlarePackageFile)) return { kind: 'files', files }
  if (files.length === 1) return { kind: 'flare', zip: files[0] }
  return { kind: 'refused', message: 'Upload a MadCap Flare project zip on its own, without other files.' }
}
