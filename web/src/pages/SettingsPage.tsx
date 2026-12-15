import { useState, useEffect } from 'react'
import { useSearchParams } from 'react-router-dom'
import { Mail, UserRound } from 'lucide-react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Button, NOTHING_CHANGED_REASON } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { FormField } from '@/components/ui/form-field'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageContainer } from '@/components/layout/PageContainer'
import { PageHeader } from '@/components/layout/PageHeader'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { useScrollToError } from '../hooks/useScrollToError'
import { getMe, updateMe, getNotificationPreferences, updateNotificationPreferences, EMAIL_CHANGE_ERRORS, type NotificationPreferences } from '../api'
import { ChangeEmailDialog } from '../components/auth/ChangeEmailDialog'
import { Alert } from '@/components/ui/alert'
import { AppearanceSection } from '../components/settings/AppearanceSection'
import { MyDateTimeFormatSection } from '../components/settings/DateTimeFormatSection'
import { TwoStepSection } from '../components/settings/TwoStepSection'
import { toast } from 'sonner'
import { errorText } from '@/lib/error-text'

const profileSchema = z.object({
  name: z.string().min(1, 'Name is required'),
})
type ProfileFormValues = z.infer<typeof profileSchema>

/**
 * Personal settings. A customer has no email notifications to tune.
 */
export default function SettingsPage({ customer = false }: { customer?: boolean }) {
  const [loading, setLoading] = useState(true)
  // Shown, never edited here: invitations and sign-in trust this address, so
  // it changes only through ChangeEmailDialog, which proves the new one.
  const [email, setEmail] = useState('')
  const [changingEmail, setChangingEmail] = useState(false)
  // Why Change sign-in email is off: an operator logged in as someone, or a demo visit.
  const [emailLocked, setEmailLocked] = useState<string | undefined>()
  // A change through Google or Microsoft that the server refused comes back
  // with its reason.
  const [params, setParams] = useSearchParams()
  const [emailChangeError] = useState(() => params.get('email_change_error'))
  useEffect(() => {
    if (emailChangeError) setParams({}, { replace: true })
  }, [emailChangeError, setParams])
  // An operator logged in as an org sees the org owner's profile, which isn't
  // theirs to save (the server refuses it too).
  const [impersonating, setImpersonating] = useState(false)

  const {
    register,
    handleSubmit,
    reset,
    watch,
    formState: { errors, isSubmitting, isDirty },
  } = useForm<ProfileFormValues>({
    resolver: zodResolver(profileSchema),
    defaultValues: { name: '' },
  })
  useScrollToError(errors)

  useEffect(() => {
    getMe().then(user => {
      reset({ name: user.name })
      setEmail(user.email)
      setImpersonating(user.impersonating === true)
      setEmailLocked(user.impersonating ? "The email can't be changed while you are logged in as someone else."
        : user.demo ? "The email can't be changed in the demo." : undefined)
      setLoading(false)
    }).catch(() => {
      toast.error('Failed to load profile')
      setLoading(false)
    })
  }, [reset])

  const onSubmit = async (data: ProfileFormValues) => {
    try {
      const updated = await updateMe({ name: data.name })
      reset({ name: updated.name })
      toast.success('Profile updated')
    } catch (err) {
      toast.error(errorText(err, 'Failed to update profile'))
    }
  }

  if (loading) {
    return <LoadingPlaceholder />
  }

  return (
    <PageContainer>
      <PageHeader title="Settings" />

      {/* The sections, a fixed gap apart. */}
      <div className="space-y-5">
        {/* Profile */}
        <SettingsCard
          title="Profile"
          icon={<UserRound />}
          summary={email ? `${watch('name') || 'No name'} · ${email}` : undefined}
          action={
            <Button
              type="button"
              variant="outline"
              size="sm"
              startIcon={<Mail />}
              onClick={() => setChangingEmail(true)}
              disabled={!!emailLocked}
              disabledReason={emailLocked}
              data-testid="settings-change-email"
            >
              Change sign-in email
            </Button>
          }
          data-guide="settings.profile"
        >
          {emailChangeError && (
            <Alert tone="error" className="mb-4" data-testid="email-change-error">
              {EMAIL_CHANGE_ERRORS[emailChangeError] ?? EMAIL_CHANGE_ERRORS.failed}
            </Alert>
          )}
          <form onSubmit={handleSubmit(onSubmit)} className="space-y-4">
            <FormField label="Name" error={errors.name?.message} required>
              <Input {...register('name')} placeholder="Your name" readOnly={impersonating} maxLength={200} />
            </FormField>
            <FormField label="Email">
              <p className="text-sm text-gray-900 dark:text-gray-100 break-all" data-testid="settings-email">{email}</p>
              <p className="mt-1 text-xs text-gray-500 dark:text-gray-400">
                Changing it changes it in all organizations you are in. Your access to each stays off until an owner or admin there enables it again.
              </p>
            </FormField>
            <Button
              type="submit"
              disabled={isSubmitting || impersonating || !isDirty}
              disabledReason={
                impersonating ? "The profile can't be changed while you are logged in as someone else."
                  : !isDirty ? NOTHING_CHANGED_REASON
                    : undefined
              }
            >
              {isSubmitting ? 'Saving...' : 'Save changes'}
            </Button>
          </form>
        </SettingsCard>
        {changingEmail && <ChangeEmailDialog from="settings" onClose={() => setChangingEmail(false)} />}

        <TwoStepSection locked={emailLocked} />

        {/* Notifications */}
        {!customer && <NotificationPreferencesSection />}

        {/* Appearance */}
        <AppearanceSection />

        <MyDateTimeFormatSection readOnly={impersonating} />

      </div>
    </PageContainer>
  )
}

const NOTIF_EVENTS = [
  { key: 'email_assignment' as const, label: 'Task assignment', description: 'When you are assigned to a workflow step' },
  { key: 'email_rejection' as const, label: 'Step rejection', description: 'When your work is rejected and sent back' },
  { key: 'email_completion' as const, label: 'Workflow completion', description: 'When all workflow steps are completed' },
  { key: 'email_deadline' as const, label: 'Deadline approaching', description: 'When a job deadline is within 24 hours' },
  { key: 'email_issue_updates' as const, label: 'Issue updates', description: 'When the support team replies to or updates an issue you reported' },
  { key: 'email_comments' as const, label: 'Comments', description: 'When someone mentions you in a segment comment, or replies in a comment thread you wrote in' },
]

function prefsSummary(prefs: NotificationPreferences) {
  const muted = NOTIF_EVENTS.filter(e => !prefs[e.key])
  if (muted.length === 0) return `All ${NOTIF_EVENTS.length} emails on`
  if (muted.length === NOTIF_EVENTS.length) return 'All emails muted'
  return `${NOTIF_EVENTS.length - muted.length} of ${NOTIF_EVENTS.length} on · muted: ${muted.map(e => e.label).join(', ')}`
}

function NotificationPreferencesSection() {
  const [prefs, setPrefs] = useState<NotificationPreferences | null>(null)
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    getNotificationPreferences().then(setPrefs).catch(() => {
      // No preferences = defaults (all true)
      setPrefs({ email_assignment: true, email_rejection: true, email_completion: true, email_deadline: true, email_issue_updates: true, email_comments: true })
    })
  }, [])

  const toggle = async (key: keyof NotificationPreferences) => {
    if (!prefs) return
    const updated = { ...prefs, [key]: !prefs[key] }
    setPrefs(updated)
    setSaving(true)
    try {
      await updateNotificationPreferences(updated)
      toast.success('Notification preferences saved')
    } catch {
      setPrefs(prefs) // revert
      toast.error('Failed to save preferences')
    } finally {
      setSaving(false)
    }
  }

  if (!prefs) return null

  return (
    <SettingsCard
      title="Email notifications"
      icon={<Mail />}
      summary={prefsSummary(prefs)}
      data-guide="settings.notifications"
      description="Opt out of email notifications for specific events. Your organization admin controls which notifications are enabled — you can only mute events they've turned on."
    >
      <div className="space-y-3">
        {NOTIF_EVENTS.map(evt => (
          <CheckboxField
            key={evt.key}
            checked={prefs[evt.key]}
            onChange={() => toggle(evt.key)}
            disabled={saving}
            label={evt.label}
            description={evt.description}
          />
        ))}
      </div>
    </SettingsCard>
  )
}
