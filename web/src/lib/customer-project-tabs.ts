// The project tabs a portal customer reads on their own request, all
// read-only: their shell routes them (PortalRoutes) and the project page shows
// only these (ProjectDetail). Tasks is not one of them.
export const REQUESTER_PROJECT_TABS = ['files', 'analyses', 'workflow', 'settings', 'history'] as const
