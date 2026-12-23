package chat

import (
	"regexp"
	"slices"
)

// pages is every page the assistant may name and open: corePages, then the
// Integrations pages.
var pages = slices.Concat(corePages, integrationPages)

// integrationPages are the Integrations list, one integration's page and the
// pages of one repo or source of a content connector.
var integrationPages = []pageDef{
	{
		name:      "integrations",
		pattern:   regexp.MustCompile(`^/integrations(?:/([a-z0-9-]+))?$`),
		slugParam: "integration_id",
		describe:  "Integrations: one list of every integration (AI and MT providers, content connectors, QE and APE providers), each with its types (MT, QE, APE, Assistant, Content), Custom or Pre-installed where it applies, and Added with a status (keys, repos, Ready, Sync failed, Update available), Add (adds a Store integration at once; owner/admin) or Request; a filter row narrows it by name, Show (Added, Not added) and Type; New integration (owner/admin) uploads a zip for this organization or opens the Store's developer platform; a row opens the integration's own page at /integrations/<id>, which shows its trust level (Verified or Custom) and where its keys, endpoint or repos are managed (integration_id opens that page: openai, claude-assistant, deepl, github)",
		path:      "/integrations",
		anchors: []Anchor{
			{"integrations.list", "the list of integrations", "every integration with its type, status and Added or Add; a row opens the integration's own page, where a provider's keys and a content connector's repos or sources are added and managed"},
		},
	},
	{
		name:     "integrations_store_settings",
		pattern:  regexp.MustCompile(`^/integrations-store$`),
		describe: "the OpenLoc Integration Store page: this server's Store connection (connect, sync now or disconnect it, and what it sends the Store once a day; instance admins) and the organization's allowed integrations by trust level (owner/admin)",
		path:     "/integrations-store",
	},
	{
		name:     "integration_connection",
		pattern:  regexp.MustCompile(`^/integrations/connections/(\d+)$`),
		idParams: []string{"connection_id"},
		describe: "the settings of content connector repo or source %s: its token, connector settings, project template, languages and sync schedule, with Sync now",
		path:     "/integrations/connections/%d",
	},
	{
		name:     "integration_connection_items",
		pattern:  regexp.MustCompile(`^/integrations/connections/(\d+)/items$`),
		idParams: []string{"connection_id"},
		describe: "the items of content connector repo or source %s: the files its syncs took in, with their version",
		path:     "/integrations/connections/%d/items",
	},
	{
		name:     "integration_connection_history",
		pattern:  regexp.MustCompile(`^/integrations/connections/(\d+)/history$`),
		idParams: []string{"connection_id"},
		describe: "the history of content connector repo or source %s: every sync and delivery, with its project and pull request",
		path:     "/integrations/connections/%d/history",
	},
}
