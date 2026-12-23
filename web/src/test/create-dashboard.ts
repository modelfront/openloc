import { fireEvent, screen } from '@testing-library/react'
import { waitUntilEnabled } from './wait-until-enabled'

/** Clicks Create in the "New dashboard" dialog once the form is valid. */
export async function submitNewDashboard() {
  fireEvent.click(await waitUntilEnabled(() => screen.getByTestId('create-dashboard-submit')))
}
