import OrgNotificationRulesSection from '../../components/org/NotificationRules'
import AnalysisBandsSection from '../../components/org/AnalysisBands'
import { OrgDateTimeFormatSection } from '../../components/settings/DateTimeFormatSection'
import WordCountSettingsSection from '../../components/org/WordCountSettings'
import { SignInRulesSection } from '../../components/org/SignInRules'
import { DeleteOrgSection } from '../../components/org/DeleteOrgSection'
import { OrgPageFrame } from './OrgPageFrame'

/**
 * The Organization page's Settings tab: how people must sign in, the notification rules, how words are
 * counted, the analysis bands with their weights and the default date and time format; last, for the
 * owner only, deleting the organization.
 * Owner/admin. Who joins through the email domain is on People > Customers.
 * Each section loads and saves its own data.
 */
export default function OrgSettingsPage() {
  return (
    <OrgPageFrame>
      <SignInRulesSection />
      <OrgNotificationRulesSection />
      <WordCountSettingsSection />
      <AnalysisBandsSection />
      <OrgDateTimeFormatSection />
      <DeleteOrgSection />
    </OrgPageFrame>
  )
}
