import { Mail } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { SUPPORT_EMAIL } from '@/lib/store-plan'

/** An email to our team; the person writes the subject. */
export function ContactTeam() {
  return (
    <Button
      variant="ghost"
      size="sm"
      className="mt-4"
      startIcon={<Mail />}
      nativeButton={false}
      role="link"
      render={<a href={`mailto:${SUPPORT_EMAIL}`} />}
      data-testid="contact-team"
    >
      Contact the OpenLoc team
    </Button>
  )
}
