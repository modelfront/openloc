import { Fragment, type ReactNode } from 'react'
import { Controller, type Control, type FieldErrors, type UseFormRegister } from 'react-hook-form'
import { Circle, Trash2 } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { getTemplate, listMTRouters, type PortalOrgSetup, type PortalTemplateLabel } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { workflowStepsFromApi } from '@/lib/workflow-steps'
import { templateWorkflowPath } from '@/lib/asset-links'
import { cn } from '@/lib/utils'
import { WorkflowTab } from '@/components/workflow/WorkflowTab'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { FormField } from '@/components/ui/form-field'
import { TextLink } from '@/components/ui/text-link'
import { Combobox, type ComboboxAction, type ComboboxOption } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'
import { Chip, chipTextClass } from '@/components/ui/chip'
import { Hint } from '@/components/ui/tooltip'
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import type { PortalSettingsForm } from './portal-settings-form'

export const NOT_USABLE = 'No longer usable'
/** Why a published template stopped qualifying. */
export const NOT_USABLE_REASON = `${NOT_USABLE}: its workflow has no steps, or it uses machine translation with no MT router`

/**
 * The window one setup is edited in: its name, template, and the
 * template's labels and workflow, each step with its engines' logos (read only;
 * Edit template opens it in a new tab). Remove (asked first) and Make default
 * are the row menu's, drawn the same. Each change saves on its own; `status`
 * says how that went.
 */
export function PortalSetupDialog({ index: i, isNew = false, open, onClose, template, unusable, isDefault, options, createActions, control, register, errors, status, onPickTemplate, onMakeDefault, onRemove }: {
  index: number
  /** Opened by Add setup: titled New setup, with no Remove or Make default. */
  isNew?: boolean
  open: boolean
  onClose: () => void
  template: PortalOrgSetup | undefined
  unusable: boolean
  isDefault: boolean
  options: ComboboxOption[]
  createActions: ComboboxAction[]
  control: Control<PortalSettingsForm>
  register: UseFormRegister<PortalSettingsForm>
  errors: FieldErrors<PortalSettingsForm>
  /** Saving, Saved, or what keeps the setups from saving. */
  status?: ReactNode
  onPickTemplate: (index: number, id: string, onChange: (v: string) => void) => void
  onMakeDefault: () => void
  /** Asks, then removes the setup. */
  onRemove: () => void
}) {
  const rowErrors = errors.org_setups?.[i]
  return (
    <Dialog open={open} onOpenChange={o => { if (!o) onClose() }}>
      <DialogContent className="max-h-[calc(100vh-4rem)] overflow-y-auto sm:max-w-2xl" data-testid={`portal-org-setup-${i}`}>
        <DialogHeader>
          <DialogTitle>{isNew ? 'New setup' : 'Edit setup'}</DialogTitle>
        </DialogHeader>
        <div className="flex flex-col gap-4">
          <FormField label="Name shown to people" error={rowErrors?.label?.message}>
            <Input
              {...register(`org_setups.${i}.label`)}
              placeholder="For example: Marketing"
              aria-label="Name shown to people"
              aria-invalid={!!rowErrors?.label}
              data-testid={`portal-org-setup-label-${i}`}
            />
          </FormField>
          <FormField label="Template" error={rowErrors?.template_id?.message}>
            <Controller control={control} name={`org_setups.${i}.template_id`} render={({ field }) => (
              <Combobox
                value={field.value}
                onChange={v => onPickTemplate(i, v, field.onChange)}
                options={options}
                actions={createActions}
                placeholder="Pick a template"
                aria-label="Template"
                aria-invalid={!!rowErrors?.template_id}
                className="w-full"
                contentClassName="w-80"
                data-testid={`portal-org-setup-template-${i}`}
              />
            )} />
          </FormField>
          {unusable && (
            <Hint label={NOT_USABLE_REASON}><span className={cn('w-fit text-xs', chipTextClass('red'))}>{NOT_USABLE}</span></Hint>
          )}
          {template?.labels && template.labels.length > 0 && (
            <div className="truncate text-xs text-muted-foreground" data-testid={`portal-org-setup-labels-${i}`}><TemplateLabels labels={template.labels} /></div>
          )}
          {template && <SetupWorkflow templateId={template.template_id} testId={`portal-org-setup-workflow-${i}`} />}
        </div>
        <DialogFooter className="items-center sm:justify-between">
          {/* The same two actions, named and drawn the same, as the row's ⋯
              menu; a setup being added has neither yet (closed empty, it is
              dropped). */}
          {isNew ? <span /> : <div className="flex items-center gap-2" data-testid={`portal-org-setup-default-${i}`}>
            <Button variant="destructive" size="sm" startIcon={<Trash2 />} onClick={onRemove} data-testid={`portal-org-setup-remove-${i}`}>
              Remove
            </Button>
            {/* A default is replaced by making another one the default, never cleared. */}
            {isDefault
              ? <Chip color="blue">Default</Chip>
              : <Button variant="outline" size="sm" startIcon={<Circle />} onClick={onMakeDefault}>Make default</Button>}
          </div>}
          <div className="flex items-center gap-3">
            {status}
            <Button size="sm" onClick={onClose} data-testid="portal-org-setup-done">Done</Button>
          </div>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

/** The template's workflow, as the template page shows it, read only, with Edit template. */
function SetupWorkflow({ templateId, testId }: { templateId: number; testId: string }) {
  const { data, isError, error, refetch } = useQuery({ queryKey: queryKeys.template.detail(templateId), queryFn: () => getTemplate(templateId) })
  const routers = useQuery({ queryKey: queryKeys.mtRouters.all, queryFn: listMTRouters })
  return (
    <div className="space-y-2" data-testid={testId}>
      <div className="flex items-center justify-between gap-3">
        <span className="text-sm font-medium text-gray-900 dark:text-gray-100">Workflow</span>
        <TextLink to={templateWorkflowPath(templateId)} newTab className="text-sm">Edit template</TextLink>
      </div>
      {isError ? <LoadFailed what="the workflow" error={error} onRetry={() => refetch()} />
        : !data ? <LoadingPlaceholder />
        : (
          <WorkflowTab
            steps={workflowStepsFromApi(data.workflow_steps ?? [])}
            workflowId={data.template.workflow_id}
            workflowName={data.template.workflow_name}
            mtRouterName={data.template.mt_router_name}
            mtRouterEngines={routers.data?.find(r => r.id === data.template.mt_router_id)?.engines}
            mtOnUpload={data.template.mt_on_upload}
            readOnly
          />
        )}
    </div>
  )
}

/** A template's labels as "Name: value" pairs, like the Customer on the Projects list. */
function TemplateLabels({ labels }: { labels: PortalTemplateLabel[] }) {
  return labels.map((l, i) => (
    <Fragment key={l.name}>
      {i > 0 && ' · '}
      <span className="text-gray-400 dark:text-gray-500">{l.name}:</span> {l.value}
    </Fragment>
  ))
}
