// Stand-ins for the People page behind a person's dialog: the frame passes its
// children through and each list card is an empty marker, so a detail page's
// test checks the dialog without the lists' requests. vi.mock factories are
// hoisted, so import this dynamically inside each factory:
//
//   vi.mock('../OrgPageFrame', async () => (await import('@/test/people-page-mock')).orgFrameMock)
//   vi.mock('./TeamPage', async () => (await import('@/test/people-page-mock')).peopleCardsMock)
//   vi.mock('./VendorsPage', async () => (await import('@/test/people-page-mock')).peopleCardsMock)
//   vi.mock('./CustomersListPage', async (importOriginal) => ({
//     ...(await importOriginal<object>()), ...(await import('@/test/people-page-mock')).peopleCardsMock,
//   }))
import type { ReactNode } from 'react'

export const orgFrameMock = { OrgPageFrame: ({ children }: { children: ReactNode }) => <>{children}</> }

export const peopleCardsMock = {
  TeamCard: () => <p data-testid="people-team-card" />,
  VendorsCard: () => <p data-testid="people-vendors-card" />,
  CustomersCard: () => <p data-testid="people-customers-card" />,
}
