import { Ban, BookMarked, Cpu, Database, ShieldCheck } from 'lucide-react'
import { ChoiceToggle } from '@/components/ui/choice-toggle'

const resources = {
  tm: { label: 'Translation memory', icon: Database },
  mt: { label: 'Machine translation', icon: Cpu },
  terminology: { label: 'Terminology', icon: BookMarked },
  qa: { label: 'Quality assurance', icon: ShieldCheck },
}

export type Resource = keyof typeof resources

export function ResourceCard({ resource, create, enabled, onChange, disabled, required, warning, children, testId, sectionRef }: {
  resource: Resource
  create: boolean
  enabled: boolean
  onChange: (enabled: boolean) => void
  disabled: boolean
  required?: boolean
  warning?: React.ReactNode
  children: React.ReactNode
  testId: string
  sectionRef?: React.Ref<HTMLDivElement>
}) {
  const { label, icon } = resources[resource]
  return (
    <div ref={sectionRef} className="bg-card rounded-lg border border-gray-200 dark:border-gray-800 p-4 space-y-4" data-testid={testId}>
      {create ? (
        <ChoiceToggle
          aria-label={label}
          data-testid={`${resource}-mode`}
          tone="primary"
          className="max-w-full max-sm:[&>button]:h-auto max-sm:[&>button]:min-h-9 max-sm:[&>button]:whitespace-normal max-sm:[&>button]:px-2"
          value={enabled ? 'on' : 'off'}
          onChange={next => onChange(next === 'on')}
          options={[
            { value: 'on', label, icon, disabled },
            { value: 'off', label: `No ${label.toLowerCase()}`, icon: Ban, disabled: disabled || required },
          ]}
        />
      ) : (
        <h3 className="flex items-center gap-1.5 text-sm font-medium text-gray-700 dark:text-gray-300">
          {label}
          {warning}
        </h3>
      )}
      {enabled && children}
    </div>
  )
}
