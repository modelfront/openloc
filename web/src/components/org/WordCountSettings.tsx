import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Hash } from 'lucide-react'
import { Switch } from '@/components/ui/switch'
import { QueryBoundary } from '@/components/layout/QueryBoundary'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { getOrgSettings, updateOrgSettings } from '../../api'

/** The org's word-count choice: whether a standalone number is a word. */
function WordCountSettingsSection() {
  const queryClient = useQueryClient()
  const settingsQuery = useQuery({
    queryKey: queryKeys.orgSettings.general,
    queryFn: getOrgSettings,
  })
  const save = useMutationWithToast({
    mutationFn: (countNumbers: boolean) => updateOrgSettings({ count_numbers_as_words: countNumbers }),
    successMessage: (updated) => updated.count_numbers_as_words
      ? 'Numbers count as words in new uploads'
      : 'Numbers no longer count as words in new uploads',
    errorMessage: 'Failed to update word count settings',
    invalidateKeys: [queryKeys.orgSettings.general],
    onSuccess: (updated) => queryClient.setQueryData(queryKeys.orgSettings.general, updated),
  })

  return (
    <SettingsCard
      title="Word count"
      icon={<Hash />}
      summary={settingsQuery.data && (settingsQuery.data.count_numbers_as_words ? 'Numbers count as words' : 'Numbers are not counted')}
      description="Applies to files uploaded after a change. Files already uploaded keep their word counts."
    >
      <QueryBoundary query={settingsQuery} what="word count settings">{settings => (
        <label className="flex items-center gap-3 cursor-pointer group">
          <Switch
            checked={settings.count_numbers_as_words}
            onCheckedChange={() => save.mutate(!settings.count_numbers_as_words)}
            disabled={save.isPending}
            aria-label="Count numbers as words"
          />
          <div>
            <span className="text-sm font-medium text-gray-900 dark:text-gray-100">Count numbers as words</span>
            <p className="text-xs text-gray-500 dark:text-gray-400">
              {settings.count_numbers_as_words
                ? 'A number on its own, such as 12345, 1,000.50, $100 or 100%, counts as one word.'
                : 'A number on its own, such as 12345, 1,000.50, $100 or 100%, is not counted as a word.'}
            </p>
          </div>
        </label>
      )}</QueryBoundary>
    </SettingsCard>
  )
}

export default WordCountSettingsSection
