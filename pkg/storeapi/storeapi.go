// Package storeapi is the contract between an OpenLoc server and the app
// store: the connect hand-off, the daily report, the instance key and the
// sign-ups on a server we host and share. Only the OpenLoc server talks to
// the store; browsers never do.
package storeapi

import (
	"crypto/sha256"
	"encoding/base64"
	"time"
)

// Paths on the store.
const (
	// PathConnect is the page a platform admin is sent to. Query:
	// redirect_uri, state, code_challenge (S256 of the verifier), QueryEmail.
	PathConnect = "/connect"
	// PathExchange swaps the one-time code for the instance credentials.
	PathExchange = "/v1/instances/exchange"
	// PathHeartbeat sends the report and returns a fresh instance key.
	PathHeartbeat = "/v1/instances/heartbeat"
	// PathDisconnect disconnects the calling server, when its admin
	// disconnects it in OpenLoc: its secret and key stop working, and the
	// server host is free for the next connect. No body in the answer. A
	// server we host cannot (ErrHosted).
	PathDisconnect = "/v1/instances/disconnect"
	// PathSignup asks for the trial of an organization that signs up on a
	// server we host and share. Only such a server may call it.
	PathSignup = "/v1/organizations/signup"
	// PathOrganizationsDeleted tells the store which organizations of
	// HeartbeatResponse.OrganizationRecords the server no longer has. No body
	// in the answer. Only a server we host may call it.
	PathOrganizationsDeleted = "/v1/organizations/deleted"
	// PathFindOrganization tells a server which other servers we share have
	// an organization of an email domain. Only a server we host and share
	// may call it.
	PathFindOrganization = "/v1/organizations/find"
	// PathSyncRequest is on the OpenLoc server, not the store: the store
	// knocks there after a staff change that the server learns when it syncs,
	// and the server then syncs with its own credentials. The knock is signed
	// with the store's signing key (extsign.SignSyncRequest). No body either way.
	PathSyncRequest = "/api/app-store/sync-request"
)

// QueryEmail is the PathConnect query key for the email of the OpenLoc user
// who pressed Connect, trimmed and in lower case: the Store connects only as
// that email.
const QueryEmail = "email"

// Callback query values the store sends back to redirect_uri.
const (
	// StatusConnected comes with a `code` to exchange.
	StatusConnected = "connected"
	// StatusSales means the admin got no store access and no trial: our team
	// will contact them.
	StatusSales = "sales"
	// StatusCancelled means the admin left the store without choosing.
	StatusCancelled = "cancelled"
)

// Plans an instance can hold. A server shows a plan it does not know as
// text.
const (
	PlanOwnContent = "own_content"
	PlanHosted     = "hosted"
	PlanTrial      = "trial"
	PlanTeam       = "team"
	PlanBusiness   = "business"
	PlanEnterprise = "enterprise"
)

// States of an instance's connection.
const (
	StateTrial   = "trial"
	StateActive  = "active"
	StateExpired = "expired"
	StateRevoked = "revoked"
)

// Access is the state of an instance's connection, as the store knows it.
// It comes with the credentials, with every heartbeat answer, and in the body
// of a refusal that is about the state. A server reads a refusal that carries
// Access by its State, whatever the error code.
type Access struct {
	// State is one of the State constants.
	State string `json:"state"`
	// Reason is text for the server's admin.
	Reason string `json:"reason,omitempty"`
	// Since is when this state began.
	Since *time.Time `json:"since,omitempty"`
	// LicenseEndsAt is the end date of a paid license.
	LicenseEndsAt *time.Time `json:"license_ends_at,omitempty"`
	// AccessEndsAt is when store access stops if nothing changes: the end of
	// a trial or of a license. Missing: no end.
	AccessEndsAt *time.Time `json:"access_ends_at,omitempty"`
	// Limits are the plan's limits, for the server's usage page. Missing:
	// no limit. No plan has limits in the store yet.
	Limits *Limits `json:"limits,omitempty"`
}

// Limits are what a plan allows in each Period. A number that is 0 has no
// limit.
type Limits struct {
	// Period: the Store sends LimitsPerYear; OpenLoc's own limits of a test
	// organization use "month".
	Period         string `json:"period"`
	ProcessedWords int64  `json:"processed_words,omitempty"`
	NewHumanWords  int64  `json:"new_human_words,omitempty"`
	StorageBytes   int64  `json:"storage_bytes,omitempty"`
	// ProcessedWordsPerDayOver is the processed words a day that still run
	// at full speed once ProcessedWords is used up; the rest waits for the
	// next day. 0 or missing: the server's own default.
	ProcessedWordsPerDayOver int64 `json:"processed_words_per_day_over,omitempty"`
}

// LimitsPerYear is the period of the limits: a year of the plan.
const LimitsPerYear = "year"

// KeyLifetime is how long an instance key is valid. The daily report renews
// it, so an instance that stops reporting loses store access after this.
const KeyLifetime = 7 * 24 * time.Hour

// ExchangeRequest swaps a one-time code. RedirectURI must be the one the
// code was issued for; CodeVerifier must hash to its code_challenge.
type ExchangeRequest struct {
	Code         string `json:"code"`
	RedirectURI  string `json:"redirect_uri"`
	CodeVerifier string `json:"code_verifier"`
}

// DisconnectRequest names the server that disconnects itself
// (PathDisconnect), with its credentials.
type DisconnectRequest struct {
	InstanceID string `json:"instance_id"`
	Secret     string `json:"secret"`
}

// OrganizationsDeletedRequest names organizations that are deleted on the
// server, by the server's own number for each, at most
// MaxReportOrganizations. The store marks its records of them and skips one
// it does not know. The mark changes no access, and a later report that
// lists the organization takes it away.
type OrganizationsDeletedRequest struct {
	InstanceID    string   `json:"instance_id"`
	Secret        string   `json:"secret"`
	Organizations []string `json:"organizations"`
}

// FindOrganizationRequest asks where an email domain has its organization
// (PathFindOrganization). EmailDomain is the whole domain of a verified
// email.
type FindOrganizationRequest struct {
	InstanceID  string `json:"instance_id"`
	Secret      string `json:"secret"`
	EmailDomain string `json:"email_domain"`
}

// FindOrganizationResponse names the hosts of the other shared servers that
// have an organization of the domain, as each connected to the store; empty
// when none has. A sign-up refused because its company already had a trial
// does not count.
type FindOrganizationResponse struct {
	ServerHosts []string `json:"server_hosts"`
}

// Credentials identify an instance to the store. Secret never leaves the
// OpenLoc server; Key goes with every catalog and download call.
type Credentials struct {
	InstanceID   string    `json:"instance_id"`
	Secret       string    `json:"secret"`
	Plan         string    `json:"plan"`
	Key          string    `json:"key"`
	KeyExpiresAt time.Time `json:"key_expires_at"`
	Access       *Access   `json:"access,omitempty"`
}

// Report limits. The store refuses a report over them, and a refused report
// does not renew the key. So the sender cuts: it lists the
// MaxReportOrganizations organizations with the most users, says the real
// number in OrganizationCount, and drops more from the end while the request
// is over MaxReportBytes.
const (
	MaxReportOrganizations = 5000
	// MaxReportBytes caps the whole heartbeat request.
	MaxReportBytes = 8 << 20
	// MaxReportText caps a name, an id or a version, in bytes; also in a
	// sign-up.
	MaxReportText = 200
)

// Report is everything an instance sends the store, and nothing else: apart
// from the admin's email no user addresses, no user names, no email domains
// of users, no file names, no translation content. The Privacy Policy lists
// exactly these fields; a test in each side pins them. The plan is not in
// it: the store sets the plan and sends it to the server.
type Report struct {
	Company    string            `json:"company"`
	AdminEmail string            `json:"admin_email"`
	Version    string            `json:"version"`
	Extensions []ReportExtension `json:"extensions"`
	// UsageDay is the UTC day LastDay counts, as YYYY-MM-DD. A second report
	// for the same day replaces the first.
	UsageDay string `json:"usage_day"`
	// LastDay is what happened on UsageDay; Total is everything up to the
	// report, Total.Users the number of users on the server. The store
	// refuses a report without UsageDay, LastDay or Total.
	LastDay *Usage `json:"last_day"`
	Total   *Usage `json:"total"`
	// OrganizationCount is how many organizations the server has, also when
	// Organizations lists fewer.
	OrganizationCount int64                `json:"organization_count,omitempty"`
	Organizations     []ReportOrganization `json:"organizations,omitempty"`
}

// Usage is one set of numbers, of a server or of one organization: of one
// day (LastDay) or up to now (Total). A missing number is 0. Words are
// counted since the server counts them; in LastDay, the words of that day.
// For things that exist (users, email domains, memories, entries, projects,
// files, storage) Total is how many exist now and LastDay how many were
// added that day.
type Usage struct {
	// The report's five groups: the four below, and for security the
	// Report's Version and Extensions.
	//
	// Numbers to count new human words. The four match counts split the
	// words handled. NewHumanWords are words with no match, counted when a
	// person confirms the segment.
	WordsExact       int64 `json:"words_exact,omitempty"`
	WordsFuzzy       int64 `json:"words_fuzzy,omitempty"`
	WordsRepetitions int64 `json:"words_repetitions,omitempty"`
	WordsNoMatch     int64 `json:"words_no_match,omitempty"`
	NewHumanWords    int64 `json:"new_human_words,omitempty"`
	// Numbers to count processed words: every word that goes through
	// OpenLoc, and of them the machine-translated and the AI words.
	ProcessedWords int64 `json:"processed_words,omitempty"`
	MTWords        int64 `json:"mt_words,omitempty"`
	AIWords        int64 `json:"ai_words,omitempty"`
	// Numbers to check the license. EmailDomains is the number of
	// different email domains of the users, never the domains.
	Users        int64 `json:"users,omitempty"`
	EmailDomains int64 `json:"email_domains,omitempty"`
	// Numbers on size, against abuse.
	Memories      int64 `json:"memories,omitempty"`
	MemoryEntries int64 `json:"memory_entries,omitempty"`
	Projects      int64 `json:"projects,omitempty"`
	Files         int64 `json:"files,omitempty"`
	StorageBytes  int64 `json:"storage_bytes,omitempty"`
}

// ReportOrganization is one organization on the server.
type ReportOrganization struct {
	// ID is the server's own number for the organization; it stays the same
	// from report to report.
	ID string `json:"id"`
	// Name never holds an email address: the sender cuts one to its domain.
	Name string `json:"name"`
	// EmailDomain is the email domain that belongs to the organization, only
	// on a server we host and share: PathFindOrganization finds it by this.
	EmailDomain string `json:"email_domain,omitempty"`
	// Total.Users is the organization's number of users.
	LastDay *Usage `json:"last_day,omitempty"`
	Total   *Usage `json:"total,omitempty"`
	// TestOf is set on a test organization: the ID of the organization it
	// belongs to. OpenLoc counts its words toward no plan but its own, and
	// leaves it out of the Report's words and storage.
	TestOf string `json:"test_of,omitempty"`
	// Papers is the organization's tick on a shared server
	// (HeartbeatResponse.Papers), in every report once it ticked. The store
	// keeps the first it gets of each paper.
	Papers []AcceptedPaper `json:"papers,omitempty"`
	// AICreditSpentCents is what the organization has spent of its trial AI
	// credit so far, in US cents: both budgets together.
	AICreditSpentCents int64 `json:"ai_credit_spent_cents,omitempty"`
	// AICreditAssistantSpentCents and AICreditTranslationSpentCents are what
	// each budget of the credit spent so far, in US cents, rounded up.
	AICreditAssistantSpentCents   int64 `json:"ai_credit_assistant_spent_cents,omitempty"`
	AICreditTranslationSpentCents int64 `json:"ai_credit_translation_spent_cents,omitempty"`
	// AICreditOn and AICreditTranslationOn: an owner or admin turned the
	// assistant's budget, or AI translation's, on.
	AICreditOn            bool `json:"ai_credit_on,omitempty"`
	AICreditTranslationOn bool `json:"ai_credit_translation_on,omitempty"`
	// Only for an organization whose feature use the server counts (always
	// on a shared server; on any other while the organization's setting is
	// on), for the report's usage day:
	// FeatureUses is how often the organization used each feature, by name
	// (a fixed list in the sender; a feature with none is left out): what
	// people did and the runs that did work, not the pages they opened.
	// ActiveUsers is the number of different people who opened or did
	// something. Counts only.
	FeatureUses map[string]int64 `json:"feature_uses,omitempty"`
	ActiveUsers int64            `json:"active_users,omitempty"`
	// FirstSteps comes with FeatureUses: the UTC days of the
	// organization's first steps that it took.
	FirstSteps *FirstSteps `json:"first_steps,omitempty"`
	// StepsLastDay and StepsTotal come with FeatureUses: how many
	// segments the organization confirmed, AI keys it added and invites it
	// sent on the usage day and in total. Nil when all three are 0.
	StepsLastDay *StepCounts `json:"steps_last_day,omitempty"`
	StepsTotal   *StepCounts `json:"steps_total,omitempty"`
}

// FirstSteps are UTC days, "YYYY-MM-DD"; a step not taken yet is left out.
type FirstSteps struct {
	Project string `json:"project,omitempty"`
	File    string `json:"file,omitempty"`
	// ConfirmedSegment is the first day with new human words.
	ConfirmedSegment string `json:"confirmed_segment,omitempty"`
	// AIKey is the first key of a language model provider the organization
	// added.
	AIKey  string `json:"ai_key,omitempty"`
	Invite string `json:"invite,omitempty"`
}

// StepCounts are counts of an organization's steps. ConfirmedSegments are
// the segments a person confirmed for the first time; AIKeys the keys of a
// language model provider it added; Invites the invites it sent. They count
// from the day the sending server started recording them; a key or invite
// removed after the day it was recorded still counts.
type StepCounts struct {
	ConfirmedSegments int64 `json:"confirmed_segments,omitempty"`
	AIKeys            int64 `json:"ai_keys,omitempty"`
	Invites           int64 `json:"invites,omitempty"`
}

// ReportExtension is one installed extension.
type ReportExtension struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Tier    string `json:"tier"`
}

// HeartbeatRequest is the daily report.
type HeartbeatRequest struct {
	InstanceID string `json:"instance_id"`
	Secret     string `json:"secret"`
	Report     Report `json:"report"`
}

// HeartbeatResponse carries the renewed key and the current version of each
// pre-installed integration. A server we host also gets the
// plan and state of each organization that signed up on it, also after it
// is no longer marked shared. An organization that signed up and is
// missing here has no access: its trial or its paid plan ended more than
// 30 days ago (after its DeleteAt), or the Store deleted its sign-up 3
// years after its trial or its last plan ended.
type HeartbeatResponse struct {
	Plan          string               `json:"plan"`
	Key           string               `json:"key"`
	KeyExpiresAt  time.Time            `json:"key_expires_at"`
	Access        *Access              `json:"access,omitempty"`
	Organizations []OrganizationAccess `json:"organizations,omitempty"`
	Preinstalled  []Preinstalled       `json:"preinstalled,omitempty"`
	// Shared says the server is one we host and share: organizations that
	// sign up on it get a trial from the Store.
	Shared bool `json:"shared,omitempty"`
	// TrialsWaiting are the organizations staff gave a trial that has not
	// started, by the server's own number for each; only on a shared server.
	// Such an organization is not in Organizations and keeps what it has. Its
	// trial starts when the server sends a SignupRequest with Waiting for it.
	TrialsWaiting []string `json:"trials_waiting,omitempty"`
	// Papers are what a person ticks for an organization on a shared server,
	// in the order the tick names them; only on a shared server.
	Papers []Paper `json:"papers,omitempty"`
	// OrganizationRecords are the organizations a server we host has a record
	// of in the store, by the server's own number for each, without those its
	// report lists and those it said are deleted; at most
	// MaxReportOrganizations. The server answers with the ones it no longer
	// has (PathOrganizationsDeleted). The list says nothing about access.
	OrganizationRecords []string `json:"organization_records,omitempty"`
}

// Paper ids.
const (
	PaperStoreTerms    = "store-terms"
	PaperHostedTerms   = "hosted-terms"
	PaperHostedDPA     = "hosted-dpa"
	PaperStorePrivacy  = "store-privacy"
	PaperHostedPrivacy = "hosted-privacy"
)

// Paper is one paper a person on a shared server accepts or reads, for
// their organization, with one tick.
type Paper struct {
	// ID is one of the Paper ids.
	ID string `json:"id"`
	// Name is as the tick says it: "Hosted Terms".
	Name string `json:"name"`
	// URL is the paper's fixed, absolute link.
	URL     string `json:"url"`
	Version string `json:"version"`
	// Accept: the organization accepts it. Else the person says they read
	// it.
	Accept bool `json:"accept"`
}

// AcceptedPaper is one paper of an organization's tick: which version, and
// when. It names no person.
type AcceptedPaper struct {
	ID         string    `json:"id"`
	Version    string    `json:"version"`
	AcceptedAt time.Time `json:"accepted_at"`
}

// SignupRequest is an organization that signs up on a server we host and
// share. The store gives it a trial when its company had none: one trial
// per company, over self-hosting and our shared hosting, known by the
// email domain. Asked again for the same organization, the store answers
// as before. A refusal is an Error with ErrTrialUsed or ErrBlocked, whose
// Message the person reads; a request with a missing or too long field, a
// consumer mail domain, or without TermsAccepted, gets ErrInvalidReport.
// After ErrTrialUsed the organization is in the HeartbeatResponse with its
// trial ended, as staff may still sell it a plan.
type SignupRequest struct {
	InstanceID string `json:"instance_id"`
	Secret     string `json:"secret"`
	// Organization is the server's own number for it, as in
	// ReportOrganization.ID.
	Organization string `json:"organization"`
	// EmailDomain is the domain of the email of the person who signs up.
	EmailDomain string `json:"email_domain"`
	Company     string `json:"company"`
	// TermsAccepted is the tick of the person who signs up: they accept
	// the Store Terms for the whole organization. The store keeps its
	// current Terms version and the time, unless Papers names one.
	TermsAccepted bool `json:"terms_accepted"`
	// Papers is the tick on a shared server: every paper of
	// HeartbeatResponse.Papers, with the version the person saw. The store
	// keeps them, also with Waiting.
	Papers []AcceptedPaper `json:"papers,omitempty"`
	// Waiting starts the trial staff gave an organization that never signed
	// up (HeartbeatResponse.TrialsWaiting), once an owner or admin of it
	// accepted the Store Terms. The store reads only Organization,
	// TermsAccepted and Papers. It starts the trial at the first request and answers the
	// same after. It never makes a sign-up: for an organization it does not
	// know it answers ErrInvalidReport.
	Waiting bool `json:"waiting,omitempty"`
}

// OrganizationAccess is the plan and state of one organization on a server
// we host and share: the answer to a sign-up, and a part of each heartbeat
// answer. The server follows it: with State expired the organization is
// read-only; its people may still export and delete their data.
type OrganizationAccess struct {
	// ID is the server's own number for the organization.
	ID     string `json:"id"`
	Plan   string `json:"plan"`
	Access Access `json:"access"`
	// DeleteAt is set when the trial or the paid plan ended with nothing
	// bought, 30 days after that end: the server deletes the organization's
	// data then, and emails its admins before.
	DeleteAt *time.Time `json:"delete_at,omitempty"`
	// AICreditCents is the limit of the trial AI credit's assistant budget in
	// US cents. Absent or 0: no credit for the assistant is offered.
	AICreditCents int64 `json:"ai_credit_cents,omitempty"`
	// AICreditTranslationCents is the limit of its AI translation budget in US
	// cents. Absent: AICreditCents is translation's limit too. 0: no credit
	// for translation is offered.
	AICreditTranslationCents *int64 `json:"ai_credit_translation_cents,omitempty"`
}

// Error is the body of every non-2xx store response. Message is safe to
// show to a platform admin. Access is set when the refusal is about the
// state of the connection.
type Error struct {
	Code    string  `json:"code"`
	Message string  `json:"message"`
	Access  *Access `json:"access,omitempty"`
}

// Error codes.
const (
	ErrInvalidCode   = "invalid_code"
	ErrUnknown       = "unknown_instance"
	ErrRevoked       = "revoked"
	ErrInvalidReport = "invalid_report"
	ErrKeyExpired    = "key_expired"
	ErrKeyInvalid    = "key_invalid"
	// ErrExpired is an ended trial or license; Access says when it ended.
	ErrExpired = "expired"
	// ErrSecondServer refuses a second server for one connection: the first
	// stays until it is disconnected in the Store or has not reported for
	// KeyLifetime.
	ErrSecondServer = "second_server"
	// ErrTrialUsed refuses a sign-up whose company already had its trial or
	// has a license, or the exchange of a trial that waits, for the same
	// reason.
	ErrTrialUsed = "trial_used"
	// ErrNotShared refuses a sign-up from a server we do not host and share.
	ErrNotShared = "not_shared"
	// ErrBlocked refuses a sign-up of a company we blocked; the person reads
	// the Message.
	ErrBlocked = "blocked"
	// ErrHosted refuses PathDisconnect from a server we host: its agreement
	// decides when it stops.
	ErrHosted = "hosted"
)

// CodeChallenge is the S256 challenge for a verifier, as in OAuth PKCE.
func CodeChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
