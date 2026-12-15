/** The task action that updates a task from its edited bilingual XLIFF or review file: its button label. */
export const UPDATE_FROM_FILE = 'Update from file'

/** The source a segment's History names for each kind of file the update read. */
export const UPDATE_SOURCE_LABELS: Record<string, string> = {
  xliff_reimport: 'Update from XLIFF',
  review_docx: 'Update from review file',
  review_xlsx: 'Update from review file',
}

/** The button's tooltip: what the update changes. */
export const updateFromFileHint = (lang: string) =>
  `Update this task's ${lang} translation from an edited copy of its bilingual XLIFF or review file (Word or Excel)`

/** Whether the single-file editor offers Update from file: not to a customer
 *  (the Portal page has their files), not to a member who doesn't download
 *  (an online-only vendor), not to a linguist whose file is joined in a
 *  filtered view (they read it only; the server refuses the write), and not
 *  on an archived project, which is read-only. */
export const offersUpdateFromFile = ({ isCustomer, canDownload, inView, archived }: {
  isCustomer: boolean; canDownload: boolean; inView: boolean; archived: boolean
}) => !isCustomer && canDownload && !inView && !archived
