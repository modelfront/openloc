import { useEffect, useMemo, useRef, useState } from 'react'
import { Controller, useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useQuery } from '@tanstack/react-query'
import { listLanguages, type PortalConfig, type PortalNotSent, type PortalRequest, type PortalSetup, type PortalText } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { toLangOptions, langPickerProps, namedLanguages } from '@/components/lang-options'
import { Combobox, MultiCombobox } from '@/components/ui/combobox'
import { FormField } from '@/components/ui/form-field'
import { Alert } from '@/components/ui/alert'
import { addAttachments } from '@/components/issues/attachments'
import { useScrollToError } from '@/hooks/useScrollToError'
import {
  useAddPortalFiles, useCreatePortalRequest, useDeletePortalRequest, useSendPortalDraft, useTranslatePortalText,
} from '@/hooks/usePortal'
import { portalErrorText, sameLanguages, setupLanguageCodes } from '@/lib/portal'
import { PortalInputBox } from './PortalInputBox'

/** What the text box says when the picked setup translates files only. */
export const NO_TEXT_SETUP_MESSAGE = 'This setup translates files only. Add files, or pick another setup.'

function portalSchema(config: PortalConfig, takesText: boolean) {
  return z.object({
    source: z.string().min(1, 'Pick the source language'),
    targets: z.array(z.string())
      .min(1, 'Pick at least one target language')
      .max(config.max_targets, `Pick at most ${config.max_targets} target languages`),
    text: z.string(),
  }).superRefine((v, ctx) => {
    if (!v.text.trim()) {
      ctx.addIssue({ code: 'custom', path: ['text'], message: 'Type or paste some text, or add files' })
    } else if (v.text.length > config.max_text_chars) {
      ctx.addIssue({ code: 'custom', path: ['text'], message: `The text is longer than ${config.max_text_chars.toLocaleString()} characters; add it as a file` })
    } else if (!takesText) {
      ctx.addIssue({ code: 'custom', path: ['text'], message: NO_TEXT_SETUP_MESSAGE })
    }
    if (v.targets.includes(v.source)) {
      ctx.addIssue({ code: 'custom', path: ['targets'], message: 'A target language cannot be the source language' })
    }
  })
}
type PortalFormValues = z.infer<ReturnType<typeof portalSchema>>

/** Whether the languages are enough to send: a source, and targets that
 * leave it out, within the limit. */
function languagesReady(source: string, targets: string[], maxTargets: number): boolean {
  return !!source && targets.length > 0 && targets.length <= maxTargets && !targets.includes(source)
}

/**
 * The portal's form: the languages and one box for a text or files. Nothing
 * waits for a button: files go as soon as they are dropped, picked or
 * pasted, and a text on Enter.
 *
 * Files sent while the request open above (`current`) has the same workflow
 * and languages join it; otherwise they make a new request. Files sent
 * before the languages are picked wait in a draft, which survives a reload
 * and goes on its own once the languages are there (when the target picker
 * closes). The languages start on the workflow's own template languages,
 * except under a draft left from before a reload: it keeps its own source and
 * waits for the user to pick the targets, so it never goes in languages
 * nobody picked.
 */
export function PortalForm({ config, setup, current, draft, onSent, onTranslated }: {
  config: PortalConfig
  setup: PortalSetup | undefined
  /** The request open above, which new files join while they match it. */
  current: PortalRequest | undefined
  draft: PortalRequest | null
  onSent: (req: PortalRequest) => void
  onTranslated: (result: PortalText, text: string) => void
}) {
  const { data: languages } = useQuery({ queryKey: queryKeys.languages.all, queryFn: listLanguages })
  const langOptions = (codes: string[]) => toLangOptions(namedLanguages(codes, languages))

  // Every workflow translates files; only some translate pasted text.
  const takesText = !!setup?.text
  const schema = useMemo(() => portalSchema(config, takesText), [config, takesText])
  const { control, handleSubmit, watch, setValue, getValues, formState: { errors } } = useForm<PortalFormValues>({
    resolver: zodResolver(schema),
    defaultValues: { source: '', targets: [], text: '' },
  })
  useScrollToError(errors)
  const [failure, setFailure] = useState<string | null>(null)
  const [warning, setWarning] = useState<string | null>(null)
  const [uploading, setUploading] = useState<File[]>([])
  const [targetsOpen, setTargetsOpen] = useState(false)

  const source = watch('source')
  const targets = watch('targets')
  const allCodes = useMemo(() => (languages ?? []).map(l => l.code), [languages])
  const offered = useMemo(() => setupLanguageCodes(setup, allCodes), [setup, allCodes])

  // A new workflow brings its template's languages: its source, and its
  // targets (as many as one request takes). A draft waiting when the form
  // opens brings its own source instead, and no targets: the send below fires
  // on languages alone. Languages the workflow does not take go.
  const prefilled = useRef<number | null>(null)
  useEffect(() => {
    if (setup && prefilled.current !== setup.id) {
      const first = prefilled.current == null
      prefilled.current = setup.id
      if (first && draft) {
        setValue('source', draft.source_language)
      } else {
        if (setup.source_language) setValue('source', setup.source_language)
        if (setup.target_languages.length > 0) setValue('targets', setup.target_languages.slice(0, config.max_targets))
      }
    }
    if (allCodes.length > 0 && getValues('source') && !offered.sources.includes(getValues('source'))) {
      setValue('source', '')
    }
    if (allCodes.length === 0 && !setup?.target_languages.length) return
    const kept = getValues('targets').filter(t => offered.targets.includes(t))
    if (kept.length !== getValues('targets').length) setValue('targets', kept)
  // eslint-disable-next-line react-hooks/exhaustive-deps -- draft is read once, on the first prefill only
  }, [setup, offered, allCodes.length, config.max_targets, getValues, setValue])

  const onDone = (r: PortalRequest) => {
    setUploading([])
    setFailure(r.not_sent?.length ? notSentText(r.not_sent) : null)
    if (r.status !== 'draft') onSent(r)
  }
  const onError = (err: Error) => {
    setUploading([])
    setFailure(portalErrorText(err, 'Could not translate'))
  }
  const create = useCreatePortalRequest(onDone)
  const add = useAddPortalFiles(onDone)
  const send = useSendPortalDraft(onDone)
  const clear = useDeletePortalRequest(() => setFailure(null), 'files')
  const translate = useTranslatePortalText((r, input) => {
    setFailure(null)
    onTranslated(r, input.text)
  })
  const busy = create.isPending || add.isPending || send.isPending || translate.isPending

  // The draft goes once its languages are there and the target picker is
  // closed, so a pick of several targets sends once. One try per draft and
  // languages: a refusal waits for the user to change something.
  const tried = useRef('')
  useEffect(() => {
    if (!draft || targetsOpen || busy || !languagesReady(source, targets, config.max_targets)) return
    const key = `${draft.id}|${source}|${targets.join(',')}`
    if (tried.current === key) return
    tried.current = key
    setFailure(null)
    send.mutate({ id: draft.id, input: { source, targets, setup_id: draft.setup_id ?? undefined } }, { onError })
  // eslint-disable-next-line react-hooks/exhaustive-deps -- send and onError are new each render; the key guards repeats
  }, [draft, targetsOpen, busy, source, targets, config.max_targets])

  // Where new files go: the draft, the request open above while it matches,
  // else a new request (a draft when the languages are not ready).
  const sendFiles = (picked: File[]) => {
    setFailure(null)
    setWarning(null)
    const ready = languagesReady(source, targets, config.max_targets)
    const joins = draft ?? (ready && current && current.status !== 'draft' && String(current.setup_id) === String(setup?.id)
      && current.source_language === source && sameLanguages(current.target_languages, targets) ? current : undefined)
    const room = config.max_files - (joins?.files.length ?? 0)
    let files = picked
    if (files.length > room) {
      setWarning(`A project holds at most ${config.max_files} files. ${files.length - room} of these files were left out.`)
      files = files.slice(0, Math.max(room, 0))
    }
    files = addAttachments([], files, {
      max: config.max_files, maxBytes: config.max_file_bytes, maxTotalBytes: config.max_send_bytes,
      onReject: message => setWarning(w => (w ? `${w} ${message}` : message)),
    })
    if (files.length === 0) return
    setUploading(files)
    if (joins) {
      add.mutate({ id: joins.id, files }, { onError })
      return
    }
    create.mutate({
      source, targets: ready ? targets : [], setup_id: setup?.id, files,
    }, { onError })
  }

  const onSubmitText = (v: PortalFormValues) => {
    setFailure(null)
    translate.mutate({ source: v.source, targets: v.targets, setup_id: setup?.id, text: v.text }, {
      onError: err => setFailure(portalErrorText(err, 'Could not translate')),
    })
  }
  const submitText = () => { if (!busy) void handleSubmit(onSubmitText)() }

  return (
    <form onSubmit={e => { e.preventDefault(); submitText() }} className="space-y-4" data-testid="portal-form">
      <div className="grid gap-4 md:grid-cols-2">
        <FormField label="From" error={errors.source?.message} required>
          <div data-field="source">
            <Controller control={control} name="source" render={({ field }) => (
              <Combobox
                {...langPickerProps}
                value={field.value}
                onChange={field.onChange}
                options={langOptions(offered.sources)}
                placeholder="Source language"
                aria-label="Source language"
                aria-invalid={!!errors.source}
                data-testid="portal-source"
              />
            )} />
          </div>
        </FormField>
        <FormField label="To" error={errors.targets?.message} required>
          <div data-field="targets">
            <Controller control={control} name="targets" render={({ field }) => (
              <MultiCombobox
                {...langPickerProps}
                wrap
                value={field.value}
                onChange={field.onChange}
                onOpenChange={setTargetsOpen}
                options={langOptions(offered.targets.filter(c => c !== source))}
                placeholder="Target languages"
                aria-label="Target languages"
                aria-invalid={!!errors.targets}
                data-testid="portal-targets"
              />
            )} />
          </div>
        </FormField>
      </div>

      <FormField label={takesText ? 'Text or files' : 'Files'} error={errors.text?.message}>
        <div data-field="text">
          <Controller control={control} name="text" render={({ field }) => (
          <PortalInputBox
            text={field.value}
            onTextChange={field.onChange}
            onSubmitText={submitText}
            onFiles={sendFiles}
            uploading={uploading}
            draft={draft}
            onClearDraft={() => draft && clear.mutate(draft.id)}
            clearing={clear.isPending}
            maxTextChars={config.max_text_chars}
            busy={busy}
            invalid={!!errors.text}
            textField={{ name: field.name, ref: field.ref, onBlur: field.onBlur }}
            takesText={takesText}
            fileEndings={config.file_endings}
          />
          )} />
        </div>
      </FormField>

      {setup && !takesText && errors.text?.message !== NO_TEXT_SETUP_MESSAGE && (
        <p className="text-xs text-muted-foreground" data-testid="portal-no-text-setup">{NO_TEXT_SETUP_MESSAGE}</p>
      )}
      {draft && !busy && (
        <p className="text-sm text-muted-foreground" data-testid="portal-draft-hint">
          Pick the languages under From and To. The files are translated as soon as both are set.
        </p>
      )}
      {warning && <Alert tone="warning" data-testid="portal-warning">{warning}</Alert>}
      {failure && <Alert tone="error" data-testid="portal-error">{failure}</Alert>}
    </form>
  )
}

/** The files the server left out, each with why. */
function notSentText(notSent: PortalNotSent[]): string {
  return `Not sent: ${notSent.map(f => `${f.name}: ${f.error}`).join('; ')}`
}
