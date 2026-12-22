/**
 * Loads `path` in full once the session has entered another organization, so
 * every cached query (me, projects, …) refetches under the new org's token.
 * `replace` keeps the address that led here out of the history.
 */
export function loadInOrg(path = '/', { replace = false }: { replace?: boolean } = {}) {
  if (replace) window.location.replace(path)
  else window.location.assign(path)
}
