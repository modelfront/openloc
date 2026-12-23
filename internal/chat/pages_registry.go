package chat

import "regexp"

// Page and anchor catalog. Every route in web/src/App.tsx that a signed-in
// user can open has an entry (pinned by TestRegistryCoversAppRoutes); every
// anchor id exists as a data-guide attribute in web/src (pinned by
// TestAnchorsExistInFrontend).
//
// An anchor is a named UI element the assistant may point at with the
// highlight and start_tour tools. Ids are "<area>.<element>". Explains is
// what the model tells the user the element is for.

// navAnchors are on every page: the left rail items (the editor's collapsed
// rail still shows them as icons) and the assistant panel. The panel anchors
// other than chat.launcher sit inside the panel, which the tour runner opens
// first (web/src/lib/guide.ts).
var navAnchors = []Anchor{
	{"nav.projects", "Projects in the left menu", "all translation projects"},
	{"nav.tasks", "Tasks in the left menu", "the user's own assigned work"},
	{"nav.memories", "Translation memories in the left menu", "TM collections and TM profiles"},
	{"nav.terminology", "Terminology in the left menu", "term bases (glossaries)"},
	{"nav.labels", "Labels in the left menu", "project labels such as customer and domain"},
	{"nav.templates", "Templates in the left menu", "project templates with preset settings"},
	{"nav.workflows", "Workflows in the left menu", "workflow and step libraries"},
	{"nav.mt", "MT in the left menu", "machine translation routers, engines and prompts"},
	{"nav.ai", "AI in the left menu", "AI review (QE+APE) routers, engines and prompts"},
	{"nav.integrations", "Integrations in the left menu", "CMS connectors"},
	{"nav.quality", "QA profiles in the left menu", "QA check profiles"},
	{"nav.file_configurations", "File configurations in the left menu", "how uploaded files are handled: the Segmentation profiles tab and the File import settings tab (file configurations)"},
	{"nav.dashboards", "Dashboards in the left menu", "saved metric charts"},
	{"nav.api", "API in the left menu", "the user's own access keys for scripts and tools that cannot sign in, and a link to the developer docs"},
	{"chat.launcher", "the assistant button", "opens the AI assistant, bottom right"},
	{"chat.messages", "the assistant's conversation", "answers with charts, highlights on the page, tours and confirm cards"},
	{"chat.mode", "the assistant's mode", "read-only by default; write mode may change things, and deletes ask first"},
}

// demoAnchors exist only in the demo organization, in the example
// conversation its assistant panel shows (ChatDemoPanel). The live assistant
// never runs there, so it cannot point at them, and a saved tour outside the
// demo leaves their steps out.
var demoAnchors = []Anchor{
	{"chat.example.project", "the example: a project created and run", "one exchange of the example conversation"},
	{"chat.example.knowledge", "the example: an answer from help and memories", "one exchange of the example conversation"},
	{"chat.example.dashboard", "the example: a dashboard built in the chat", "one exchange of the example conversation"},
	{"chat.example.tour", "the example: a guided tour made on request", "one exchange of the example conversation"},
	{"chat.example.confirm", "the example: a delete that waits for a click", "one exchange of the example conversation"},
}

var corePages = []pageDef{
	{
		name:     "job_editor",
		pattern:  regexp.MustCompile(`^/projects/(\d+)/jobs/(\d+)/edit$`),
		idParams: []string{"project_id", "job_id"},
		describe: "the CAT editor for job %[2]s in project %[1]s (segments, translations, QA)",
		path:     "/projects/%d/jobs/%d/edit",
		anchors: []Anchor{
			{"editor.segments", "the segment grid", "source on the left, translation on the right; click a target cell to edit"},
			{"editor.toolbar", "the editor toolbar", "save, confirm, find and replace, QA and spell check"},
			{"editor.filters", "the segment filters", "show segments by status, origin, QA result or text"},
			{"editor.sidebar", "the Resources panel", "TM matches, terminology, comments, QA and history for the active segment"},
			{"editor.complete", "the Complete button", "finish this workflow step and hand the job to the next step"},
		},
	},
	{
		name:     "project_create",
		pattern:  regexp.MustCompile(`^/projects/new$`),
		describe: "the New project form",
		path:     "/projects/new",
		anchors: []Anchor{
			{"project_create.start", "the From template / From scratch choice", "start with a template's settings or configure everything yourself"},
			{"project_create.files", "the file upload area", "add the documents to translate"},
			{"project_create.submit", "the Create project button", "create the project and start its workflow"},
		},
	},
	{
		name:     "project",
		pattern:  regexp.MustCompile(`^/projects/(\d+)$`),
		idParams: []string{"project_id"},
		describe: "the Tasks tab of project %s: each job per target language and who works on which step",
		path:     "/projects/%d",
		anchors: []Anchor{
			{"project.tabs", "the project tabs", "files, tasks, analyses, workflow, settings and history of the project"},
		},
	},
	{
		name:     "project_files",
		pattern:  regexp.MustCompile(`^/projects/(\d+)/files$`),
		idParams: []string{"project_id"},
		describe: "the Files tab of project %s (upload, download and remove files)",
		path:     "/projects/%d/files",
		anchors: []Anchor{
			{"project.files", "the files list", "the project's files; their jobs per target language are on the Tasks tab"},
		},
	},
	{
		name:     "project_analyses",
		pattern:  regexp.MustCompile(`^/projects/(\d+)/analyses$`),
		idParams: []string{"project_id"},
		describe: "the Analyses tab of project %s (word counts and TM leverage)",
		path:     "/projects/%d/analyses",
		anchors: []Anchor{
			{"project_analyses.list", "the saved analyses", "word counts and translation memory leverage per job; open one to see its breakdown"},
			{"project_analyses.new", "the New analysis button", "compute a fresh snapshot of TM and MT leverage for the project's jobs"},
		},
	},
	{
		name:     "project_workflow",
		pattern:  regexp.MustCompile(`^/projects/(\d+)/workflow$`),
		idParams: []string{"project_id"},
		describe: "the Workflow tab of project %s (steps and assignments)",
		path:     "/projects/%d/workflow",
		anchors: []Anchor{
			{"project_workflow.picker", "the workflow picker and steps", "choose a library workflow for the project and see its steps"},
		},
	},
	{
		name:     "project_settings",
		pattern:  regexp.MustCompile(`^/projects/(\d+)/settings$`),
		idParams: []string{"project_id"},
		describe: "the Settings tab of project %s (TM, terminology, MT, QA)",
		path:     "/projects/%d/settings",
		anchors: []Anchor{
			{"project_settings.editor", "the project settings", "translation memories, term bases, MT router, QA profile and TM profile this project uses"},
		},
	},
	{
		name:     "project_history",
		pattern:  regexp.MustCompile(`^/projects/(\d+)/history$`),
		idParams: []string{"project_id"},
		describe: "the History tab of project %s",
		path:     "/projects/%d/history",
		anchors: []Anchor{
			{"project_history.list", "the project history", "every change to the project: who did what, and when"},
			{"project_history.filters", "the history filters", "show only one type of change, or one person's changes"},
		},
	},
	{
		name:     "projects",
		pattern:  regexp.MustCompile(`^/(projects)?$`),
		describe: "the projects list",
		path:     "/projects",
		anchors: []Anchor{
			{"projects.list", "the first project in the list", "each row is one project, with its languages, status, customer and deadline"},
			{"projects.new", "the New project button", "start a new translation project"},
			{"projects.filters", "the project filters", "narrow the list by status, customer, creator or text"},
		},
	},
	{
		name:     "tasks",
		pattern:  regexp.MustCompile(`^/tasks$`),
		describe: "their Tasks page (their own assigned work; owners and admins see every assignee's)",
		path:     "/tasks",
		anchors: []Anchor{
			{"tasks.list", "the task list", "one card per job on its current step, with deadline, step and progress; filters for search, step and deadline"},
		},
	},
	{
		name:     "notifications",
		pattern:  regexp.MustCompile(`^/notifications$`),
		describe: "their Notifications page (every notification they received in this organization, newest first; Show: Unread keeps the unread ones)",
		path:     "/notifications",
	},
	{
		name:     "learn",
		pattern:  regexp.MustCompile(`^/learn$`),
		describe: "the Learn page (the guided tours the user can take, and the way into the Playground)",
		path:     "/learn",
		anchors: []Anchor{
			{"learn.tours", "the tour list", "one card per tour with a Start tour button; tours run in the Playground"},
		},
	},
	{
		name:     "start",
		pattern:  regexp.MustCompile(`^/start$`),
		describe: "the Start page (the first-setup steps: the AI assistant, connecting MCP, the Store and integrations, then the first project; a finished step opens to show what was set up); owners, admins and project managers",
		path:     "/start",
	},
	{
		name:     "about",
		pattern:  regexp.MustCompile(`^/about$`),
		describe: "the About page (what OpenLoc is and who supports it, and this instance's version, hosting, support (the issue tracker) and integrations (the Store), with whether each is connected)",
		path:     "/about",
	},
	{
		name:     "reported_issues",
		pattern:  regexp.MustCompile(`^/issues$`),
		describe: "Reported issues (bugs, enhancements, feature requests, questions and feedback sent to the support team, with their status: a manager sees the whole organization's, anyone else their own)",
		path:     "/issues",
	},
	{
		name:     "issue",
		pattern:  regexp.MustCompile(`^/issues/(\d+)$`),
		idParams: []string{"issue_id"},
		describe: "reported issue %s, with its conversation with the support team",
		path:     "/issues/%d",
	},
	{
		name:     "tm_profile",
		pattern:  regexp.MustCompile(`^/memories/profiles/(\d+)$`),
		idParams: []string{"tm_profile_id"},
		describe: "TM profile %s",
		path:     "/memories/profiles/%d",
		anchors: []Anchor{
			{"tm_profile.settings", "the profile's settings", "fuzzy threshold, match penalties, and the memories it reads and writes with their priority"},
			{"tm_profile.usage", "the usage line", "how many projects and templates follow this profile; edits apply to all of them"},
		},
	},
	{
		name:     "tm_profiles",
		pattern:  regexp.MustCompile(`^/memories/profiles$`),
		describe: "the TM profiles list",
		path:     "/memories/profiles",
		anchors: []Anchor{
			{"tm_profiles.list", "the TM profiles", "reusable bundles of memories and match settings that projects and templates follow"},
			{"tm_profiles.new", "the New TM profile button", "create a profile"},
		},
	},
	{
		name:     "tm",
		pattern:  regexp.MustCompile(`^/memories/(\d+)$`),
		idParams: []string{"tm_id"},
		describe: "the browser of translation memory %s",
		path:     "/memories/%d",
		anchors: []Anchor{
			{"tm.entries", "the memory's entries", "source and target pairs, searchable, editable in place"},
			{"tm.import", "the Import button", "a menu: import a TMX or XLIFF file into the memory, or open the import history"},
		},
	},
	{
		name:     "tms",
		pattern:  regexp.MustCompile(`^/memories$`),
		describe: "the translation memories list",
		path:     "/memories",
		anchors: []Anchor{
			{"tms.new", "the New translation memory button", "create an empty TM"},
			{"tms.list", "the translation memories", "every TM with its languages and size; open one to browse its entries"},
		},
	},
	{
		name:     "term_base",
		pattern:  regexp.MustCompile(`^/terminology/(\d+)$`),
		idParams: []string{"term_base_id"},
		describe: "the browser of term base %s",
		path:     "/terminology/%d",
		anchors: []Anchor{
			{"term_base.concepts", "the concepts", "each concept with its approved terms per language"},
			{"term_base.import", "the Import button", "load terms from an Excel, CSV or TBX file"},
		},
	},
	{
		name:     "terminology",
		pattern:  regexp.MustCompile(`^/terminology$`),
		describe: "the term bases list",
		path:     "/terminology",
		anchors: []Anchor{
			{"terminology.new", "the New term base button", "create a glossary"},
		},
	},
	{
		name:     "mt_routers",
		pattern:  regexp.MustCompile(`^/mt$`),
		describe: "the MT routers page (which MT engine translates which language)",
		path:     "/mt",
		anchors: []Anchor{
			{"mt_routers.list", "the MT routers", "which machine translation engine translates each target language"},
		},
	},
	{
		name:     "mt_engines",
		pattern:  regexp.MustCompile(`^/mt/engines$`),
		describe: "the MT engines page",
		path:     "/mt/engines",
		anchors: []Anchor{
			{"mt_engines.providers", "the provider engines", "machine translation engines from a provider key on Integrations, with that provider's options"},
			{"mt_engines.llm", "the LLM engines", "engines that translate with a large language model and an MT prompt"},
		},
	},
	{
		name:     "mt_prompts",
		pattern:  regexp.MustCompile(`^/mt/prompts$`),
		describe: "the MT prompts page (LLM translation prompts)",
		path:     "/mt/prompts",
		anchors: []Anchor{
			{"mt_prompts.list", "the first MT prompt in the list", "one of the instructions the LLM translation engines follow; built-ins can be duplicated"},
		},
	},
	{
		name:     "mt_calls",
		pattern:  regexp.MustCompile(`^/mt/logs$`),
		describe: "the MT logs page (this organization's recent AI translation requests to AI providers)",
		path:     "/mt/logs",
		anchors: []Anchor{
			{"mt_calls.list", "the MT logs", "each AI translation request: the prompt, the response, status and timing; open one to read it"},
		},
	},
	{
		name:     "mt_prompt",
		pattern:  regexp.MustCompile(`^/mt/prompts/(\d+)$`),
		idParams: []string{"prompt_id"},
		describe: "the editor of MT prompt %s",
		path:     "/mt/prompts/%d",
		anchors: []Anchor{
			{"mt_prompt.form", "the prompt editor", "the base prompt and extra prompts per target language"},
			{"mt_prompt.instructions", "the base prompt", "the full instructions, in plain words, that the model follows"},
			{"mt_prompt.languages", "the language rules", "extra instructions for single target languages, such as a formal register"},
			{"mt_prompt.context", "the segment context", "what each segment brings to the model, such as TM matches and glossary terms"},
			{"mt_prompt.schema", "the output format", "the reply format and the JSON schema the provider holds every reply to"},
		},
	},
	{
		name:     "ai_routers",
		pattern:  regexp.MustCompile(`^/ai$`),
		describe: "the AI routers page (which AI review engine runs for which language)",
		path:     "/ai",
		anchors: []Anchor{
			{"ai_routers.list", "the AI routers", "which AI review engine checks and post-edits each target language"},
		},
	},
	{
		name:     "ai_engines",
		pattern:  regexp.MustCompile(`^/ai/engines$`),
		describe: "the AI engines page (QE+APE review engines)",
		path:     "/ai/engines",
		anchors: []Anchor{
			{"ai_engines.list", "the AI engines", "each review engine: its provider, model, prompt and mode (QE, QE+APE, APE or Comment only)"},
		},
	},
	{
		name:     "ai_prompts",
		pattern:  regexp.MustCompile(`^/ai/prompts$`),
		describe: "the AI prompts page (review prompts)",
		path:     "/ai/prompts",
		anchors: []Anchor{
			{"ai_prompts.list", "the first review prompt in the list", "one of the instructions an AI engine follows, with the context each segment carries"},
		},
	},
	{
		name:     "ai_calls",
		pattern:  regexp.MustCompile(`^/ai/logs$`),
		describe: "the AI logs page (this organization's recent quality estimation, post-editing and integration requests to AI providers)",
		path:     "/ai/logs",
		anchors: []Anchor{
			{"ai_calls.list", "the AI logs", "each review request: the prompt, the response, status and timing; open one to read it"},
		},
	},
	{
		name:     "llm_calls",
		pattern:  regexp.MustCompile(`^/logs$`),
		describe: "the Logs page (this organization's recent requests sent by its integrations to external services, every kind: machine translation, AI, quality estimation, post-editing, content connectors and other integrations)",
		path:     "/logs",
		anchors: []Anchor{
			{"llm_calls.list", "the logs", "each request: the prompt, the response, status and timing; open one to read it"},
		},
	},
	{
		name:     "ai_prompt",
		pattern:  regexp.MustCompile(`^/ai/prompts/(\d+)$`),
		idParams: []string{"prompt_id"},
		describe: "the editor of AI prompt %s",
		path:     "/ai/prompts/%d",
		anchors: []Anchor{
			{"ai_prompt.form", "the prompt editor", "what the prompt does (QE, QE+APE, APE or Comment only), its base prompt and extra prompts per target language"},
			{"ai_prompt.instructions", "the base prompt", "the full instructions, in plain words, that the model follows"},
			{"ai_prompt.languages", "the language rules", "extra instructions for single target languages, such as a formal register"},
			{"ai_prompt.context", "the segment context", "what each segment brings to the model, such as TM matches and glossary terms"},
			{"ai_prompt.schema", "the output format", "the reply format and the JSON schema the provider holds every reply to"},
		},
	},
	{
		name:     "templates",
		pattern:  regexp.MustCompile(`^/templates$`),
		describe: "the project templates list",
		path:     "/templates",
		anchors: []Anchor{
			{"templates.new", "the New template button", "create a template that presets project settings"},
			{"templates.list", "the template list", "every project template; open one to change its settings and workflow"},
		},
	},
	{
		name:     "template_create",
		pattern:  regexp.MustCompile(`^/templates/new$`),
		describe: "the New template form",
		path:     "/templates/new",
		anchors: []Anchor{
			{"template_create.submit", "the Create template button", "create the template from the name, workflow and settings on the page"},
		},
	},
	{
		name:     "template",
		pattern:  regexp.MustCompile(`^/templates/(\d+)$`),
		idParams: []string{"template_id"},
		describe: "template %s",
		path:     "/templates/%d",
		anchors: []Anchor{
			{"template.tabs", "the template tabs", "the template's settings and its workflow"},
			{"template.settings", "the template settings", "languages, memories, term bases, MT, QA and labels a new project copies"},
		},
	},
	{
		name:     "quality",
		pattern:  regexp.MustCompile(`^/quality$`),
		describe: "the QA profiles page",
		path:     "/quality",
		anchors: []Anchor{
			{"quality.list", "the QA profiles", "sets of QA checks; open one to switch checks on or off"},
			{"quality.new", "the New QA profile button", "create a QA profile"},
		},
	},
	{
		name:     "qa_profile",
		pattern:  regexp.MustCompile(`^/quality/(\d+)$`),
		idParams: []string{"qa_profile_id"},
		describe: "QA profile %s (its checks in groups: Completeness, Tags & placeables, Numbers & locale, Terminology, Consistency, Typography, Custom regex rules; Duplicate, Export, Import rules)",
		path:     "/quality/%d",
		anchors: []Anchor{
			{"quality.checks", "the checks", "every check of the profile in collapsible groups, each with a severity or Disabled"},
			{"quality.group_actions", "a group's All control", "switches every check of a group on at one severity, or off, in one click"},
		},
	},
	{
		name:     "labels",
		pattern:  regexp.MustCompile(`^/(labels|customers)$`),
		describe: "the labels page (customer, domain and custom project labels)",
		path:     "/labels",
		anchors: []Anchor{
			{"labels.list", "the labels", "customer, domain and custom labels with their values"},
		},
	},
	{
		name:     "dashboard",
		pattern:  regexp.MustCompile(`^/dashboards/(\d+)$`),
		idParams: []string{"dashboard_id"},
		describe: "dashboard %s (saved metric charts)",
		path:     "/dashboards/%d",
		anchors: []Anchor{
			{"dashboard.charts", "the first chart", "one of the dashboard's charts; open any on its own page"},
			{"dashboard.filters", "the dashboard filters", "time window and filters that apply to every chart"},
			{"dashboard.new_chart", "the New chart button", "add a chart to this dashboard"},
			{"chart_builder.metrics", "the metric list of the New chart dialog", "every measure a chart can show, such as words, AI review results, editing effort, QA issues and AI tokens; the step opens the dialog"},
			{"chart_builder.options", "the chart options of the New chart dialog", "chart type, axis, breakdown, units and the filters on the card; the step opens the dialog"},
		},
	},
	{
		name:     "dashboard_chart",
		pattern:  regexp.MustCompile(`^/dashboards/(\d+)/charts/(\d+)$`),
		idParams: []string{"dashboard_id", "chart_id"},
		describe: "dashboard %s, chart %s on its own page (the view people share by link)",
		path:     "/dashboards/%d/charts/%d",
		anchors: []Anchor{
			{"dashboard_chart.chart", "the chart", "one chart with the definition of its measure"},
			{"dashboard_chart.actions", "the chart actions", "download, share by link and edit the chart"},
		},
	},
	{
		name:     "dashboards",
		pattern:  regexp.MustCompile(`^/dashboards/organization$`),
		describe: "the Organization dashboards tab of the dashboards list (saved metric charts the whole organization sees)",
		path:     "/dashboards/organization",
		anchors: []Anchor{
			{"dashboards.grid", "the first dashboard", "one of the dashboards of saved charts of volume, quality and speed"},
		},
	},
	{
		name:     "my_dashboards",
		pattern:  regexp.MustCompile(`^/dashboards/mine$`),
		describe: "the My dashboards tab of the dashboards list (the user's own saved metric charts, visible only to them)",
		path:     "/dashboards/mine",
	},
	{
		name:     "pinned_dashboards",
		pattern:  regexp.MustCompile(`^/dashboards/pinned$`),
		describe: "the Pinned tab of the dashboards list (the user's own collection of charts pinned from other dashboards, visible only to them)",
		path:     "/dashboards/pinned",
	},
	{
		name:     "pinned_dashboard",
		pattern:  regexp.MustCompile(`^/dashboards/pinned/(\d+)$`),
		idParams: []string{"pinned_dashboard_id"},
		describe: "pinned dashboard %s (the user's own arrangement of charts pinned from other dashboards; the charts themselves live on their original dashboards)",
		path:     "/dashboards/pinned/%d",
	},
	{
		name:     "workflows",
		pattern:  regexp.MustCompile(`^/workflows$`),
		describe: "the workflow library",
		path:     "/workflows",
		anchors: []Anchor{
			{"workflows.new", "the New template button", "build a workflow: an ordered list of library steps"},
			{"workflows.list", "the workflow library", "every reusable workflow and its steps"},
		},
	},
	{
		name:     "workflow_steps",
		pattern:  regexp.MustCompile(`^/workflows/steps$`),
		describe: "the step library (reusable workflow steps)",
		path:     "/workflows/steps",
		anchors: []Anchor{
			{"workflow_steps.new", "the New step button", "create a step: human, hybrid (AI then a person) or AI (AI completes it)"},
			{"workflow_steps.list", "the step library", "reusable steps; hybrid and AI steps name the AI router they run"},
		},
	},
	{
		name:     "org",
		pattern:  regexp.MustCompile(`^/org/people(/team|/vendors|/customers)?$`),
		describe: "the People tab of the Organization page: the Team, Vendors and Customers lists on one page (the organization's own people with their roles, language pairs, steps and domains; the vendor organizations it invited; who uses the translation portal, under a Customer defaults card; and each list's invitations; owner/admin only)",
		path:     "/org/people",
		anchors: []Anchor{
			{"org.tabs", "the tabs of the Organization page", "People, Settings and Portal"},
			{"org.members", "the Team list", "everyone on the team, the most powerful role first, with their roles and language pairs; search by name or email, filter by role or language, or show pending or accepted invitations; 10 per page; a row opens the person in a window"},
			{"org.invite", "the Add member button in the Team list header", "opens a window to add a team member by email with a role: someone new gets an invitation, and one of your customers joins the team right away (owner or admin only)"},
			{"org.vendor_orgs", "the Vendors list", "the vendor organizations this organization invited, with their admins, status and languages; search by name or admin email, filter by source or target language or by vendor status, or show pending or accepted invitations; 10 per page; a row opens the vendor in a window"},
			{"org.vendor_invite", "the Invite vendor button in the Vendors list header", "opens a window to set up a vendor organization: its name and the email of its admin"},
			{"org.customers", "the Customers list", "a Customer defaults card above the list (human translation for every customer set to Default, and whether people of the email domain can sign up on the Portal) with Change defaults, which opens the domain's window; then each customer with whether they may use human translation, marked Default when they follow the default; search by name or email, or show pending or accepted invitations; a row opens the customer in a window"},
			{"org.customer_invite", "the Invite customer button in the Customers list header", "opens a window to invite a customer by email"},
		},
	},
	{
		name:     "org_member",
		pattern:  regexp.MustCompile(`^/org/people/team/(\d+)$`),
		idParams: []string{"user_id"},
		describe: "team member %s in a window over the People tab (roles, language pairs, steps and domains, and turning their access off or on; owner/admin only)",
		path:     "/org/people/team/%d",
	},
	{
		name:     "org_vendor",
		pattern:  regexp.MustCompile(`^/org/people/vendors/(\d+)$`),
		idParams: []string{"vendor_id"},
		describe: "vendor organization %s in a window over the People tab (its admins, AI access, online-only, steps and domains, and its status; owner/admin only)",
		path:     "/org/people/vendors/%d",
	},
	{
		name:     "org_customer_domain",
		pattern:  regexp.MustCompile(`^/org/people/customers/domain$`),
		describe: "the organization's email domain in a window over the People tab (whether people of the domain can sign up on the Portal, the workflows they may use, and who joined through it; owner/admin only)",
		path:     "/org/people/customers/domain",
	},
	{
		name:     "org_customer",
		pattern:  regexp.MustCompile(`^/org/people/customers/(\d+)$`),
		idParams: []string{"user_id"},
		describe: "customer %s in a window over the People tab (the portal setups they may use, moving them to the team with a role, and turning their access off or on; owner/admin only)",
		path:     "/org/people/customers/%d",
	},
	{
		name:     "org_settings",
		pattern:  regexp.MustCompile(`^/org/settings$`),
		describe: "the Settings tab of the Organization page (notification rules, word count, analysis weights and the date and time format; owner/admin only)",
		path:     "/org/settings",
	},
	{
		name:     "org_usage",
		pattern:  regexp.MustCompile(`^/org/usage$`),
		describe: "the Usage tab of the Organization page (new human words, processed words and storage per month, the plan and its limits; owner/admin only)",
		path:     "/org/usage",
	},
	{
		name:     "portal",
		pattern:  regexp.MustCompile(`^/portal$`),
		describe: "the translation portal (paste text or upload a file, pick a portal setup and the languages, then copy the translation or download the file; owner, admin, project managers and customers, never linguists; a customer has their own file requests under Projects and no Tasks page)",
		path:     "/portal",
	},
	{
		name:     "portal_settings",
		pattern:  regexp.MustCompile(`^/portal/settings$`),
		describe: "the Settings tab of the Portal page (the setups people pick in the translation portal, one the default; each has a name and a template, and shows who works on it, AI, Human or both, its languages and the template's labels; owner/admin only)",
		path:     "/portal/settings",
	},
	{
		name:     "segmentation_profiles",
		pattern:  regexp.MustCompile(`^/file-configurations/segmentation-profiles$`),
		describe: "the Segmentation profiles tab of the File configurations page (how files are split into segments: the built-in profiles and the organization's own, each for one or more source languages or for any language; each project and template names one; owners, admins and project managers)",
		path:     "/file-configurations/segmentation-profiles",
		anchors: []Anchor{
			{"segmentation.list", "the profile list", "built-in and organization segmentation profiles with their source languages"},
			{"segmentation.import", "the Import SRX button", "read profiles from an SRX file and save the ones you keep"},
		},
	},
	{
		name:     "segmentation_profile",
		pattern:  regexp.MustCompile(`^/file-configurations/segmentation-profiles/(\d+)$`),
		idParams: []string{"segmentation_profile_id"},
		describe: "segmentation profile %s (its rules, abbreviation lists and a live preview)",
		path:     "/file-configurations/segmentation-profiles/%d",
		anchors: []Anchor{
			{"segmentation.rules", "the rules table", "ordered break and no-break rules; the first rule that matches a position decides"},
			{"segmentation.preview", "the preview", "sample text split with the rules as they are now, with the rule behind each break"},
		},
	},
	{
		name:     "filter_profiles",
		pattern:  regexp.MustCompile(`^/file-configurations/filter-profiles$`),
		describe: "the File import settings tab of the File configurations page (file configurations: how uploaded files of one format are read: HTML, Excel, JSON, PO, plain text, Markdown or XML; other supported formats need no configuration; the built-in configurations and the organization's own; each template picks one per format, a project takes its template's or the organization's default, and each upload can pick another; owners, admins and project managers)",
		path:     "/file-configurations/filter-profiles",
		anchors: []Anchor{
			{"filter_profiles.list", "the file configuration list", "built-in and organization file configurations with their format, their extra file endings and a summary of their options"},
		},
	},
	{
		name:     "filter_profile",
		pattern:  regexp.MustCompile(`^/file-configurations/filter-profiles/(\d+)$`),
		idParams: []string{"filter_profile_id"},
		describe: "file configuration %s (its format, its extra file endings such as .arb read as JSON, and its import options)",
		path:     "/file-configurations/filter-profiles/%d",
		anchors: []Anchor{
			{"filter_profiles.options", "the import options", "whether strings contain HTML, and for Excel which sheets and columns to translate and whether row 1 is a header"},
		},
	},
	{
		name:     "mcp_settings",
		pattern:  regexp.MustCompile(`^/mcp-settings$`),
		describe: "the MCP settings page (a tile per AI tool, Claude, Copilot, ChatGPT or More, that shows its numbered steps and the MCP address; Connections: the AI tools the user connected); provider keys are on Integrations, personal access keys on API",
		path:     "/mcp-settings",
		anchors: []Anchor{
			{"mcp_settings.connect", "connecting an AI tool", "a tile per AI tool (Claude, Copilot, ChatGPT, More) and its numbered steps to connect by signing in, starting with the MCP server address"},
			{"mcp_settings.connected", "the Connections section", "the AI tools the user connected, each with a trash button to disconnect it"},
		},
	},
	{
		name:     "api",
		pattern:  regexp.MustCompile(`^/api$`),
		describe: "the API page (the user's own personal access keys, and a link to the developer docs)",
		path:     "/api",
		anchors: []Anchor{
			{"access_keys.tokens", "the personal access keys", "the user's own keys for tools that cannot sign in, and for scripts"},
		},
	},
	{
		name:     "settings",
		pattern:  regexp.MustCompile(`^/settings$`),
		describe: "the personal settings page",
		path:     "/settings",
		anchors: []Anchor{
			{"settings.profile", "the profile", "the user's name and email"},
			{"settings.notifications", "the email notifications", "which email notifications the user gets"},
		},
	},
	{
		name:      "docs",
		pattern:   regexp.MustCompile(`^/docs(?:/([a-z0-9-]+(?:/[a-z0-9-]+)*))?$`),
		slugParam: "doc_slug",
		describe:  "the docs pages",
		path:      "/docs",
	},
	{
		name:      "api_docs",
		pattern:   regexp.MustCompile(`^/api-docs(?:/([A-Za-z0-9-]+(?:/[A-Za-z0-9-]+)*))?$`),
		slugParam: "doc_slug",
		describe:  "the API docs (guides for calling OpenLoc's API with an access key, and every endpoint with its roles, parameters and responses)",
		path:      "/api-docs",
	},
}

// routesWithoutPage are App.tsx routes deliberately absent from the registry:
// public auth pages, redirects, create-mode aliases of a listed page, and
// internal tools.
var routesWithoutPage = map[string]string{
	"/signin":                   "public",
	"/create-account":           "public",
	"/portal/sign-in":           "public",
	"/login":                    "redirects to /signin",
	"/invite/:token":            "public",
	"/forgot-password":          "public",
	"/reset-password/:token":    "public",
	"/confirm-email/:token":     "public (an emailed link)",
	"/select-org":               "public",
	"/create-org":               "public",
	"/start-trial":              "redirects to /free-trial",
	"/get-started":              "redirects to /start",
	"/free-trial":               "shown outside the app until an owner or admin starts a waiting trial",
	"/store-terms":              "shown outside the app until an owner or admin accepts the Store Terms",
	"/awaiting-approval":        "public",
	"/login/two-step":           "public (the code step of a password sign-in)",
	"/setup":                    "public, only while the server has no organization (first-run setup)",
	"/sign-in-required":         "shown outside the app while the org's sign-in rules refuse the session",
	"/shared/charts/:token":     "public (a chart share link)",
	"/tour/:name/:step?":        "entry address of a saved tour link; opens the step's own page",
	"/*":                        "layout wrapper",
	"*":                         "signed out: anything but the help redirects to /signin",
	"/engines":                  "redirects to /mt/engines",
	"/vendors":                  "redirects to /org/people/vendors",
	"/org":                      "redirects to /org/people/team",
	"/org/vendors":              "redirects to /org/people/vendors",
	"/org/portal":               "redirects to /portal/settings",
	"/platform/issues":          "the support team's view of Reported issues for a platform admin, or the way to the issue tracker",
	"/platform/issues/:issueId": "the support team's view of Reported issues for a platform admin, or the way to the issue tracker",
	"/dashboards":               "redirects to /dashboards/pinned or /dashboards/organization",
	"/ai/engines/new":           "create mode of ai_engines",
	"/ai/new":                   "create mode of ai_routers",
	"/workflows/steps/new":      "create mode of workflow_steps",
	"/file-configurations":      "redirects to /file-configurations/segmentation-profiles",
	"/file-configurations/segmentation-profiles/new": "create mode of segmentation_profiles",
	"/file-configurations/filter-profiles/new":       "create mode of filter_profiles",
	"/integrations/connections/new":                  "create mode of integration_connection, opened from Add repo (or Add source) on a content connector's integration page",
	"/workflows/:workflowId":                         "redirects into the workflow editor",
	"/templates/:templateId/workflow":                "tab of template",
	"/debug/*":                                       "developer gallery",
	"/debug/llm":                                     "redirects to /platform/logs",
	"/llm-logs/*":                                    "redirects to /logs, keeping the rest of the address",
	"/llm-calls":                                     "redirects to /logs",
	"/platform/llm-logs":                             "redirects to /platform/logs",
	"/platform/llm-calls":                            "redirects to /platform/logs",
	"/mt/calls":                                      "redirects to /mt/logs",
	"/ai/calls":                                      "redirects to /ai/logs",
	"/ai-settings":                                   "redirects to /mcp-settings",
	"/access-keys":                                   "redirects to /api",
	"/ai-settings/store":                             "redirects to /integrations",
	"/integrations/store":                            "redirects to /integrations",
	"/platform/app-store":                            "redirects to /integrations-store",
	"/integrations-store/coming-soon":                "shown by Connect to the Store while the Store is not open",
	"/projects/:projectId/jobs/:jobId/preview":       "the CAT editor's pop-out preview window; opened from the editor, never on its own",
}

// describedPages are pages the assistant is told about but cannot open: their
// address carries a list or an id the model has no way to build (the
// multi-file editor's `?jobs=`, an LLM call's id). Like platformPages they have
// no name and no anchors.
var describedPages = []pageDef{
	{
		pattern:  regexp.MustCompile(`^/logs/[A-Za-z0-9_-]+$`),
		describe: "one of the requests this organization's integrations sent, opened from a copied link: its prompt, the response, status and timing",
	},
	{
		pattern:  regexp.MustCompile(`^/projects/(\d+)/edit$`),
		idParams: []string{"project_id"},
		describe: "the CAT editor for several files of project %s opened together (one segment grid, repetitions and propagation across the open files, one Complete step for all of them)",
	},
}
