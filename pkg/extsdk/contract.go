// Package extsdk is the contract between the server and an extension: a zip
// holding a manifest.json and a WASM module. The server uploads, validates
// and runs extensions; the WASM code talks to a vendor API through the host's
// http_request function, which only reaches the manifest's allowed hosts and
// fills in secrets, so an extension never holds the API token.
//
// Types in this file are shared by the server and extension code. The
// guest-side helpers (guest.go) build only for GOOS=wasip1.
package extsdk

// APIVersion is the contract version this server speaks. A manifest declaring
// a different api_version is rejected at upload. It changes only with a
// breaking change.
const APIVersion = 1

// Level is how much this SDK has: a whole number that only goes up. Raise it
// with anything an integration can use (a manifest field or value, a
// capability, a function, a host function, an input or output field, a
// placeholder). The build writes it into a zip's manifest as sdk_level
// (extension.mk), and a server runs a zip only when its own Level is at least
// the zip's.
const Level = 4

// Capability names. An extension exports one function per capability it
// lists in its manifest.
const (
	CapabilityQE  = "qe"  // scores translations: approve or reject
	CapabilityAPE = "ape" // may also return a post-edited translation
)

// Exported function names.
const (
	FuncCheckKey = "check_key"
	FuncPredict  = "predict"
)

// HostFunction is the import name of the host's HTTP function, in Extism's
// user namespace ("extism:host/user").
const HostFunction = "http_request"

// Setting keys a v1 manifest may declare. The token is stored encrypted as
// the extension's API key; base_url is the endpoint of the key's connection.
// license_key is optional and secret: an app that sells its own licenses
// asks for one and checks it against its owner's server.
const (
	SettingToken      = "token"
	SettingBaseURL    = "base_url"
	SettingLicenseKey = "license_key"
)

// SecretPlaceholder is replaced by the host with the API token, in the URL,
// headers and body of an outgoing request, and only for allowed hosts.
const SecretPlaceholder = "{{secret.token}}"

// LicenseKeyPlaceholder is replaced by the host with the license key the
// admin saved, the same way and in the same places as SecretPlaceholder.
// With no license key saved it is replaced by an empty string.
const LicenseKeyPlaceholder = "{{secret.license_key}}"

// Manifest is manifest.json at the root of an extension zip.
type Manifest struct {
	// ID is a stable slug (lowercase letters, digits, dashes). Uploading a zip
	// with an ID that is already installed replaces that extension.
	ID string `json:"id"`
	// Name may be left out from SDK level 3: the Store's listing names an
	// integration (extsign.Listing), and OpenLoc asks for a name when a zip
	// without one is uploaded by hand.
	Name       string `json:"name,omitempty"`
	Version    string `json:"version"`
	APIVersion int    `json:"api_version"`
	// SDKLevel is the Level of the SDK the zip was built with, written by the
	// build. A manifest without it has level 1.
	SDKLevel int `json:"sdk_level,omitempty"`
	// Description is optional. The Store's listing describes an
	// integration; this one is shown only for a zip uploaded by hand.
	Description  string    `json:"description,omitempty"`
	Capabilities []string  `json:"capabilities"`
	Settings     []Setting `json:"settings"`
	// AllowedHosts are the only hosts http_request may call. An entry
	// "{settings.base_url}" allows the host of the key's connection URL.
	AllowedHosts []string `json:"allowed_hosts"`
	Limits       Limits   `json:"limits"`
	// Entry is the WASM file inside the zip.
	Entry string `json:"entry"`
	// Icon is an optional square PNG inside the zip. The Store's listing has
	// the logo; this one is shown only where there is no listing: a zip
	// uploaded by hand, or a server that cannot reach the Store.
	Icon string `json:"icon,omitempty"`
	// Config are the non-secret fields of a cms_connector's connection
	// (see cms.go). Other capabilities declare none.
	Config []ConfigField `json:"config,omitempty"`
	// Auth, when set, makes the token setting a client secret that the host
	// trades for a short-lived access token; {{secret.token}} is then
	// filled with that access token.
	Auth *Auth `json:"auth,omitempty"`
	// SignIn, when set, lets an admin connect by signing in to the vendor
	// instead of pasting a secret, on a server that holds the operator's
	// client id for this integration.
	SignIn *SignIn `json:"sign_in,omitempty"`
	// MT describes an mt_engine (see engines.go).
	MT *MT `json:"mt,omitempty"`
}

// AuthOAuthClientCredentials is the OAuth 2.0 client credentials grant.
const AuthOAuthClientCredentials = "oauth_client_credentials"

// Auth describes how the host gets an access token. The host POSTs
// grant_type=client_credentials with the client id, the secret (the token
// setting) and Scope to TokenURL, caches the access token until it
// expires, and never hands the secret or the access token to the module.
type Auth struct {
	Type string `json:"type"`
	// TokenURL is https and its host is listed in allowed_hosts, or it is
	// "{settings.base_url}" and a path, for systems where each account has
	// its own address.
	TokenURL string `json:"token_url"`
	// ClientIDField is the config field holding the client id.
	ClientIDField string `json:"client_id_field"`
	Scope         string `json:"scope,omitempty"`
}

// SignIn describes the OAuth 2.0 authorization code flow with PKCE (S256)
// that the host runs when an admin clicks "Sign in". The admin picks one of
// Logins (each host listed in allowed_hosts); the authorize and token URLs
// are that login plus AuthorizePath and TokenPath. The host
// keeps the refresh token, renews access tokens, and fills
// {{secret.token}} with the access token, so the module cannot tell which
// way a connection was made.
type SignIn struct {
	AuthorizePath string  `json:"authorize_path"`
	TokenPath     string  `json:"token_path"`
	Scope         string  `json:"scope,omitempty"`
	Logins        []Login `json:"logins"`
	// BaseURLField names the token answer field holding the account's own
	// https address, saved as the connection's base_url. Empty keeps the
	// login.
	BaseURLField string `json:"base_url_field,omitempty"`
}

// Login is one sign-in address the admin can pick, such as production or
// sandbox.
type Login struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// Setting is one field the admin fills in on the settings page.
type Setting struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Secret  bool   `json:"secret,omitempty"`
	Default string `json:"default,omitempty"`
	// Source is SourceDeployment on a base_url the server's operator sets,
	// not an admin. Only a pre-installed integration may declare it.
	Source string `json:"source,omitempty"`
}

// SourceDeployment marks a base_url the server's deployment provides, such
// as a vendor running next to the server. The host then also reaches it over
// http and on an internal address, and the integration needs no token.
const SourceDeployment = "deployment"

// Limits tell the server how to call the extension.
type Limits struct {
	// BatchSize is the most rows sent in one predict call, or texts in one
	// translate.
	BatchSize int `json:"batch_size,omitempty"`
	// RequestsPerSecond caps the extension's outgoing HTTP requests per second
	// for one key, shared by every call running at once in a server process.
	RequestsPerSecond int `json:"requests_per_second,omitempty"`
}

// Context is sent with every call. Settings holds the non-secret settings
// (base_url); the token is never included. Config holds a cms_connector
// connection's config values, keyed by ConfigField.Key.
type Context struct {
	SourceLang string            `json:"source_lang"`
	TargetLang string            `json:"target_lang"`
	Settings   map[string]string `json:"settings,omitempty"`
	Config     map[string]string `json:"config,omitempty"`
	// Options are an engine's saved options, keyed by ParamDef.Key.
	Options map[string]any `json:"options,omitempty"`
	// KeyHint is the last 4 characters of the key, for a vendor whose address
	// depends on the kind of key. Only a pre-installed integration gets it.
	KeyHint string `json:"key_hint,omitempty"`
}

// PredictRequest is the input of predict.
type PredictRequest struct {
	Context Context      `json:"context"`
	Meta    PredictMeta  `json:"meta"`
	Rows    []PredictRow `json:"rows"`
}

// PredictMeta says where a batch comes from. A file is sent in batches of
// at most the manifest's batch_size; BatchIndex is 0-based.
type PredictMeta struct {
	FileID      string `json:"file_id"`
	FileName    string `json:"file_name"`
	ProjectID   string `json:"project_id"`
	ProjectName string `json:"project_name"`
	// StepName is the workflow step running the review, as named in the TMS.
	StepName   string `json:"step_name"`
	BatchIndex int    `json:"batch_index"`
	BatchCount int    `json:"batch_count"`
}

// PredictRow is one segment to score. Inline tags are encoded as {1}, {/1},
// {2/} placeholders; a postedit must keep them.
type PredictRow struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
	// Origin is "mt" for machine translation or "tm" for a memory match.
	Origin string `json:"origin"`
}

// PredictResponse is the output of predict. Rows may be in any order and may
// leave a row out; a missing row is left for the human reviewer.
type PredictResponse struct {
	Rows []PredictResult `json:"rows"`
}

// PredictResult is the verdict for one row.
type PredictResult struct {
	ID       string `json:"id"`
	Approved bool   `json:"approved"`
	// Postedit replaces the translation when set (ape capability only).
	Postedit *string `json:"postedit,omitempty"`
	// PosteditApproved approves the postedit. Approved is ignored when a
	// postedit is returned.
	PosteditApproved *bool `json:"postedit_approved,omitempty"`
	// Score is an optional 0-100 quality score shown to the reviewer.
	Score *int `json:"score,omitempty"`
	// Comment is an optional note shown to the reviewer.
	Comment *string `json:"comment,omitempty"`
}

// CheckKeyRequest is the input of check_key: it should make the cheapest
// authenticated request the vendor offers. Return an error for a bad key.
type CheckKeyRequest struct {
	Context Context `json:"context"`
}

// HTTPRequest is what an extension passes to the host's http_request.
type HTTPRequest struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    []byte            `json:"body,omitempty"`
}

// HTTPResponse is what http_request returns. Error is set when the host
// refused or could not send the request; Status is then 0.
type HTTPResponse struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    []byte            `json:"body,omitempty"`
	Error   string            `json:"error,omitempty"`
}
