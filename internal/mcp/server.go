package mcp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/projectarchive"
	"openloc/internal/signedtoken"
	"openloc/internal/taskedit"
)

// Deps is what the MCP server needs from the application.
type Deps struct {
	// Backend serves the tools. Required.
	Backend Backend
	// Audit receives one row per tool call. Optional — nil disables the audit
	// trail, which is appropriate only in tests.
	Audit auditWriter
	// Version is reported to clients as the server version.
	Version string
	// ConfirmKey signs guarded-tool confirm tokens (guard.go). Must be the
	// same on every replica; build it with DeriveConfirmKey. Empty means a
	// random per-process key, which is fine for tests only.
	ConfirmKey []byte
	// StepUpChallenge is the WWW-Authenticate value returned in a tool result
	// when a read-scoped OAuth grant calls a write tool. Empty sends none.
	StepUpChallenge string
	// IssueReports lists the issue tools: true when the server names an issue
	// tracker. Whether it may reach it is checked on each call.
	IssueReports bool
	// LLMLog lists the LLM call log tools: true when the backend has a log
	// (WireLLMLog). The support team's log tool also needs the caller to be a
	// platform operator.
	LLMLog bool
	// VendorGrant decides whether a vendor org's member may call a tool on
	// their client's job (vendor.go). Nil refuses every such call.
	VendorGrant auth.VendorTargetGrant
	// Prebuild builds every tier in NewServer, so a tool that cannot register
	// (a bad schema panics in the SDK) stops the server at boot, and the
	// first call pays nothing. The server sets it; a test router leaves it
	// off and builds only the tiers its calls reach.
	Prebuild bool
}

// tier is one tool surface: the role tier (manager, linguist or customer),
// whether the caller is on the support team, which adds the support tools,
// and whether they call from a vendor org, which keeps only the tools a
// vendor org may use (vendor.go). The customer tier stands alone: a
// customer is never an operator's surface nor in a vendor org.
type tier struct{ manager, operator, vendor, customer bool }

// Server holds the per-tier SDK servers and serves them over HTTP.
type Server struct {
	deps Deps
	// One SDK server per tier, built once: at construction with
	// Deps.Prebuild, else on the tier's first use.
	//
	// Building per-request would mean re-running JSON Schema inference for every
	// tool on every call. Building one shared server would mean a linguist sees
	// manager tools in tools/list and gets a 403 from each. One server per tier
	// gives correctly filtered listings at no per-request cost. Building all six
	// is most of the CPU of building a test router; a test that never calls
	// /mcp skips it.
	// The map's keys are fixed in NewServer; only the entries fill in.
	servers map[tier]*lazyServer

	confirmKey []byte
	now        func() time.Time
}

// NewServer builds the MCP servers. Returns an error if Deps is incomplete.
func NewServer(deps Deps) (*Server, error) {
	if deps.Backend == nil {
		return nil, errors.New("mcp: Backend is required")
	}
	if deps.Version == "" {
		deps.Version = serverVersionUnset
	}
	s := &Server{deps: deps, confirmKey: deps.ConfirmKey, now: time.Now}
	if len(s.confirmKey) == 0 {
		s.confirmKey = signedtoken.RandomKey()
	}
	s.servers = map[tier]*lazyServer{}
	for _, manager := range []bool{true, false} {
		for _, operator := range []bool{true, false} {
			s.servers[tier{manager: manager, operator: operator}] = &lazyServer{}
		}
		s.servers[tier{manager: manager, vendor: true}] = &lazyServer{}
	}
	s.servers[tier{customer: true}] = &lazyServer{}
	if deps.Prebuild {
		for t := range s.servers {
			s.server(t)
		}
	}
	return s, nil
}

// lazyServer is one tier's SDK server, built on first use.
type lazyServer struct {
	mu  sync.Mutex
	srv atomic.Pointer[sdk.Server]
}

// server returns tier t's SDK server, building it on first use; nil for a
// tier that does not exist. Concurrent first calls build it once. A build
// that panics stores nothing, so the panic reaches every caller, as it
// reaches NewServer with Deps.Prebuild; sync.Once would instead hand the
// later callers a nil server.
func (s *Server) server(t tier) *sdk.Server {
	l := s.servers[t]
	if l == nil {
		return nil
	}
	if srv := l.srv.Load(); srv != nil {
		return srv
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if srv := l.srv.Load(); srv != nil {
		return srv
	}
	srv := s.build(t)
	l.srv.Store(srv)
	return srv
}

// Handler returns the Streamable HTTP handler to mount at /mcp.
//
// Stateless mode (SEP-2567 / the 2026-07-28 spec direction): no Mcp-Session-Id,
// no session store, no sticky sessions. That means /mcp is an ordinary stateless
// route which scales across replicas on the existing Deployment with no extra
// infrastructure — the reason this endpoint is cheap to operate.
func (s *Server) Handler() http.Handler {
	return sdk.NewStreamableHTTPHandler(s.serverFor, &sdk.StreamableHTTPOptions{
		Stateless: true,
	})
}

// serverFor picks the role-appropriate server for this request.
//
// Claims are already in the request context because auth.Middleware ran first
// (the /mcp route is mounted inside the authenticated group). Returning nil
// makes the SDK serve 400; that should be unreachable, but it fails closed.
func (s *Server) serverFor(r *http.Request) *sdk.Server {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		logging.Error(r.Context(), nil, "MCP request reached the endpoint without auth claims; refused", "mcp-no-claims")
		return nil
	}
	if !hasMCPTier(claims.Role) {
		return nil
	}
	return s.server(s.tierFor(r.Context(), claims))
}

// tierFor is the tool surface the caller gets: their role tier, plus the
// support team's tools when they are a platform operator (isOperator). A
// vendor org's member gets the vendor tier of their role, never the support
// tools.
func (s *Server) tierFor(ctx context.Context, claims *auth.Claims) tier {
	if claims.Role == auth.RoleCustomer {
		return tier{customer: true}
	}
	if _, vendor := auth.VendorOrgFromContext(ctx); vendor {
		return tier{manager: isManagerRole(claims.Role), vendor: true}
	}
	return tier{manager: isManagerRole(claims.Role), operator: s.isOperator(ctx, claims)}
}

// isOperator reports whether the caller is on the support team
// (operatorCheck). A failed check serves the member tools.
func (s *Server) isOperator(ctx context.Context, claims *auth.Claims) bool {
	on, err := s.operatorCheck(ctx, claims)
	if err != nil {
		logging.Error(ctx, err, "checking whether the MCP caller is a platform operator failed; serving the member tools", "mcp-operator-check-failed")
		return false
	}
	return on
}

// operatorCheck reports whether the caller is on the support team: a platform
// operator acting as themselves, not while viewing an organization as an
// operator nor in the demo organization. The error is the account lookup's.
func (s *Server) operatorCheck(ctx context.Context, claims *auth.Claims) (bool, error) {
	if claims.Impersonated || claims.Demo {
		return false, nil
	}
	return s.deps.Backend.IsOperator(ctx)
}

// isManagerRole mirrors auth.IsManager, which operates on *http.Request. The MCP
// tool layer only ever has claims, so the role tiers are compared directly
// against the same constants — one source of truth for the role names.
func isManagerRole(role string) bool {
	return role == auth.RoleOwner || role == auth.RoleAdmin || role == auth.RoleProjectManager
}

// hasToolTier reports whether a role gets the built-in assistant's tools:
// managers and linguists do; a customer or an unknown role gets none.
func hasToolTier(role string) bool {
	return isManagerRole(role) || role == auth.RoleLinguist
}

// hasMCPTier reports whether a role gets tools over /mcp: the assistant's
// roles, and a customer, who gets the portal's tools and the docs only.
func hasMCPTier(role string) bool {
	return hasToolTier(role) || role == auth.RoleCustomer
}

// isOwnerAdminRole mirrors auth.RequireRole("owner", "admin") — the gate the
// REST routes for AI prompts and AI engines use, and the one writes to a SHARED
// dashboard follow. A project manager reads those but does not create them, and
// MCP must not become the way around that.
func isOwnerAdminRole(role string) bool {
	return role == auth.RoleOwner || role == auth.RoleAdmin
}

// build registers the tool set for one tier.
//
// manager=false yields the linguist surface: their own tasks, and the
// job-scoped editor tools they legitimately need (segments, QA, TM, terms).
// The project/job *enumeration* tools are manager-only, matching the
// auth.RequireManager gate on the equivalent REST routes — a linguist must not
// be able to enumerate the org's projects through a side door. operator adds
// the support team's tools (the LLM call log of every organization).
func (s *Server) build(t tier) *sdk.Server {
	srv := sdk.NewServer(&sdk.Implementation{
		Name:    serverName,
		Version: s.deps.Version,
	}, nil)
	if s.deps.StepUpChallenge != "" {
		srv.AddReceivingMiddleware(stepUpMiddleware(s.deps.StepUpChallenge))
	}
	b := s.deps.Backend

	// tools/list order does not depend on call order: the SDK sorts by name.
	registerDocs(s, srv, t, b)
	registerProjects(s, srv, t, b)
	registerDeadlines(s, srv, t, b)
	registerJobs(s, srv, t, b)
	registerTerminology(s, srv, t, b)
	registerMetrics(s, srv, t, b)
	registerTheme(s, srv, t, b)
	registerPortal(s, srv, t, b)
	registerAIConfig(s, srv, t, b)
	registerProjectOps(s, srv, t, b)
	registerJobOps(s, srv, t, b)
	registerFilteredViews(s, srv, t, b)
	registerResources(s, srv, t, b)
	registerConfig(s, srv, t, b)
	registerSegmentation(s, srv, t, b)
	registerFilterProfiles(s, srv, t, b)
	registerInsights(s, srv, t, b)
	registerVendorStatus(s, srv, t, b)
	registerIssues(s, srv, t, b)
	registerVendorWork(s, srv, t, b)
	registerLLMLog(s, srv, t, b)

	return srv
}

// openOutputSchema infers the output schema for Out and then REMOVES the
// `additionalProperties: false` that Go-struct inference adds by default.
//
// Why: that flag turns every additive change into a breaking change. A client
// caches tools/list; we deploy a version that adds one field to a result; the
// client validates the new payload against its older schema and rejects the
// WHOLE response with "must NOT have additional properties" — intermittently,
// when the new field is omitempty.
//
// Closed output schemas buy us nothing: the server is the sole producer, and its
// payloads are generated from these very types. Input schemas stay strict —
// there, rejecting an unknown argument catches a model's typo, which is worth
// having.
//
// Returns nil on inference failure so AddTool falls back to its own inference;
// a schema we couldn't relax is better than no tool.
func openOutputSchema[Out any](tool string) any {
	schema, err := jsonschema.For[Out](nil)
	if err != nil {
		logging.Warn(context.Background(), err, "MCP output schema could not be inferred", "mcp-output-schema-failed", logging.Label("tool", tool))
		return nil
	}
	relaxAdditionalProperties(schema)
	return schema
}

// relaxAdditionalProperties clears the closed-object constraint throughout a
// schema — nested objects and array items included, since a field added to a
// nested type breaks clients the same way a top-level one does.
func relaxAdditionalProperties(s *jsonschema.Schema) {
	if s == nil {
		return
	}
	s.AdditionalProperties = nil
	for _, prop := range s.Properties {
		relaxAdditionalProperties(prop)
	}
	relaxAdditionalProperties(s.Items)
	for _, sub := range s.Defs {
		relaxAdditionalProperties(sub)
	}
}

// addTool registers one tool, wrapping the backend call with the cross-cutting
// concerns every tool needs: role gate, capability gate, error sanitisation, and
// the audit row.
//
// The runtime role check duplicates the structural tier filtering on purpose: if
// a future refactor registers a manager tool on the linguist tier, the request is
// denied and audited rather than silently authorised.
func addTool[In, Out any](
	s *Server,
	srv *sdk.Server,
	tr tier,
	spec toolSpec,
	fn func(context.Context, In) (Out, error),
) {
	if !tr.registers(spec) {
		return
	}
	mustTargetVendorWork[In](spec)
	var archiveFields []archiveField
	if spec.requireWrite && !spec.archivedOpen {
		archiveFields = archiveFieldsOf[In](spec.name)
	}
	if spec.title == "" {
		panic("mcp: tool " + spec.name + " has no title (directory requirement)")
	}
	name := spec.name
	// Annotations are the protocol-native read/write signal: the
	// built-in chat keys its confirmation flow off them, and Desktop clients
	// use the same hints for their own approval UX. readOnly and the security
	// scheme's scope are derived from requireWrite so the gate and the hints
	// can never disagree; destructive and openWorld are per-tool. All hints
	// are explicit, because unset ones default to the cautious value.
	readOnly := !spec.requireWrite && !spec.allowReadOnly
	destructive := spec.destructive
	openWorld := spec.openWorld
	scope := auth.CapabilityRead
	if spec.requireWrite {
		scope = auth.CapabilityWrite
	}
	// securitySchemes goes in _meta, the mirror OpenAI documents for it: the
	// SDK's Tool has no top-level field for it.
	meta := sdk.Meta{"securitySchemes": []map[string]any{{"type": "oauth2", "scopes": []string{scope}}}}
	for k, v := range spec.meta {
		meta[k] = v
	}
	if spec.allowReadOnly {
		meta[readOnlyModeMeta] = true
	}
	sdk.AddTool(srv, &sdk.Tool{
		Meta:         meta,
		Name:         name,
		Description:  spec.description,
		OutputSchema: openOutputSchema[Out](name),
		Annotations: &sdk.ToolAnnotations{
			Title:           spec.title,
			ReadOnlyHint:    readOnly,
			DestructiveHint: &destructive,
			OpenWorldHint:   &openWorld,
		},
	}, func(ctx context.Context, _ *sdk.CallToolRequest, in In) (*sdk.CallToolResult, Out, error) {
		started := time.Now()
		var zero Out

		if spec.requireOperator {
			// A failed lookup is an internal error, not a denial: the caller
			// should try again, and the audit row says which it was.
			var operator bool
			var err error
			if claims, ok := auth.ClaimsFromContext(ctx); ok {
				operator, err = s.operatorCheck(ctx, claims)
			}
			if err != nil {
				logging.Error(ctx, err, "checking whether the MCP caller is a platform operator failed", "mcp-operator-check-failed", logging.Label("tool", name))
				record(ctx, s.deps.Audit, name, in, outcomeError, toolErrCodeInternal, started)
				return nil, zero, fmt.Errorf("%s failed; the error has been logged", name)
			}
			if !operator {
				record(ctx, s.deps.Audit, name, in, outcomeDenied, toolErrCodeDenied, started)
				return nil, zero, errors.New("only the support team can do this")
			}
		}
		if spec.requireOwnerAdmin {
			claims, ok := auth.ClaimsFromContext(ctx)
			if !ok || !isOwnerAdminRole(claims.Role) {
				record(ctx, s.deps.Audit, name, in, outcomeDenied, toolErrCodeDenied, started)
				return nil, zero, errors.New("only an owner or admin can do this")
			}
		}
		if spec.requireManager {
			claims, ok := auth.ClaimsFromContext(ctx)
			if !ok || !isManagerRole(claims.Role) {
				record(ctx, s.deps.Audit, name, in, outcomeDenied, toolErrCodeDenied, started)
				return nil, zero, errors.New("your role does not permit this operation")
			}
		}
		if spec.requirePortalUser {
			claims, ok := auth.ClaimsFromContext(ctx)
			if !ok || !(isManagerRole(claims.Role) || claims.Role == auth.RoleCustomer) {
				record(ctx, s.deps.Audit, name, in, outcomeDenied, toolErrCodeDenied, started)
				return nil, zero, errors.New("your role does not permit this operation")
			}
		}
		if testOrgPeopleTools[name] && auth.InTestOrg(ctx) {
			record(ctx, s.deps.Audit, name, in, outcomeDenied, toolErrCodeDenied, started)
			return nil, zero, errors.New(auth.MsgTestOrgPeople)
		}

		if spec.requireWrite {
			// Fails CLOSED when there is no PAT metadata at all. A caller on
			// /mcp is always a PAT in practice; a nil here means either a browser
			// cookie reached this route or a future credential type didn't
			// populate PATInfo. Neither should be able to mutate content, and
			// "unknown capability" must never be read as "allowed".
			// Two ways in: a write-capability PAT, or a human-confirmed write
			// grant (set only by the chat confirm executor for calls
			// a user just approved). The chat's normal loop has neither, so an
			// unconfirmed model write still fails closed.
			info := auth.PATInfoFromContext(ctx)
			patWrite := info != nil && info.Capability == auth.CapabilityWrite
			if !patWrite && !auth.HasWriteGrant(ctx) {
				record(ctx, s.deps.Audit, name, in, outcomeDenied, toolErrCodeReadOnly, started)
				if info != nil && info.Kind == auth.CredentialOAuth {
					return nil, zero, errInsufficientScope
				}
				return nil, zero, errors.New(writeRefused)
			}
		}

		// A vendor org's member: a tool on the client's job runs as the
		// client's linguist on the editor's grant, from here on (the audit row
		// included).
		ctx, err := s.vendorCall(ctx, spec, in)
		if err != nil {
			if errors.Is(err, errDenied) {
				record(ctx, s.deps.Audit, name, in, outcomeDenied, toolErrCodeDenied, started)
				return nil, zero, errors.New(strings.TrimPrefix(err.Error(), "denied: "))
			}
			logging.Error(ctx, err, "checking the vendor task of an MCP call failed", "mcp-vendor-grant-failed", logging.Label("tool", name))
			record(ctx, s.deps.Audit, name, in, outcomeError, toolErrCodeInternal, started)
			return nil, zero, fmt.Errorf("%s failed; the error has been logged", name)
		}

		// After vendorCall: a vendor's call is checked in the client's org.
		if target := archiveTarget(archiveFields, in); !target.Empty() {
			if err := s.deps.Backend.CheckArchived(ctx, target); err != nil {
				if errors.Is(err, projectarchive.ErrArchived) {
					record(ctx, s.deps.Audit, name, in, outcomeError, toolErrCodeArchived, started)
					return nil, zero, errors.New(projectarchive.Message)
				}
				if errors.Is(err, errNotFound) {
					record(ctx, s.deps.Audit, name, in, outcomeError, toolErrCodeNotFound, started)
					return nil, zero, errors.New(notFoundText)
				}
				logging.Error(ctx, err, "checking whether an MCP call's project is archived failed", "mcp-archive-check-failed", logging.Label("tool", name))
				record(ctx, s.deps.Audit, name, in, outcomeError, toolErrCodeInternal, started)
				return nil, zero, fmt.Errorf("%s failed; the error has been logged", name)
			}
		}

		// A tool never reopens a completed workflow task; a person does that
		// in the editor.
		out, err := fn(taskedit.WithoutReopen(ctx), in)
		if err != nil {
			// errNotFound is deliberately identical for "absent" and "belongs to
			// another tenant" so a caller cannot probe for other tenants' data.
			if errors.Is(err, errNotFound) {
				record(ctx, s.deps.Audit, name, in, outcomeError, toolErrCodeNotFound, started)
				return nil, zero, errors.New(notFoundText)
			}
			if errors.Is(err, errDenied) {
				record(ctx, s.deps.Audit, name, in, outcomeDenied, toolErrCodeDenied, started)
				return nil, zero, errors.New(strings.TrimPrefix(err.Error(), "denied: "))
			}
			// A concurrent edit. Told apart from not-found on purpose: the model
			// should re-read the segment and reconsider, not conclude it's gone.
			if errors.Is(err, errConflict) {
				record(ctx, s.deps.Audit, name, in, outcomeError, toolErrCodeConflict, started)
				return nil, zero, errors.New(
					"someone else changed this segment since you read it — " +
						"re-read it with openloc_list_segments and decide again " +
						"before overwriting their work")
			}
			// Caller-fixable mistakes carry their own message. These are authored
			// for the model, so unlike internal errors they are safe to surface
			// verbatim — that's why errInvalid is a distinct type rather than a
			// plain fmt.Errorf.
			var inv errInvalid
			if errors.As(err, &inv) {
				logReportedFailure(ctx, err, name)
				record(ctx, s.deps.Audit, name, in, outcomeError, toolErrCodeInvalid, started)
				return nil, zero, inv
			}
			var lim errLimited
			if errors.As(err, &lim) {
				record(ctx, s.deps.Audit, name, in, outcomeError, toolErrCodeRateLimited, started)
				return nil, zero, lim
			}
			// Everything else is logged in full server-side and reduced to a
			// generic message: raw error text can carry query fragments, schema
			// names, and connection details, and this response crosses a trust
			// boundary to a third-party client.
			logging.Error(ctx, err, "MCP tool failed", "mcp-tool-failed", logging.Label("tool", name))
			record(ctx, s.deps.Audit, name, in, outcomeError, toolErrCodeInternal, started)
			return nil, zero, fmt.Errorf("%s failed; the error has been logged", name)
		}

		// Mutations get the durable audit: the row is written
		// synchronously, and losing it is a reportable event, not a log line.
		// The write itself has already happened — say so honestly instead of
		// failing as if it hadn't.
		if spec.requireWrite || spec.allowReadOnly {
			if err := recordDurable(ctx, s.deps.Audit, name, in, outcomeOK, "", started); err != nil {
				logging.Error(ctx, err, "MCP durable write-audit failed", "mcp-audit-durable-failed", logging.Label("tool", name))
				return nil, zero, fmt.Errorf(
					"the change was applied, but could not be recorded in the audit log — report this to an administrator")
			}
			return resultOf(out), out, nil
		}
		recordRead(ctx, s.deps.Audit, name, in, spec.download, started)
		return resultOf(out), out, nil
	})
}

// AuditQuerier is the db.Querier slice used for the audit trail, re-exported so
// callers can wire a *db.Queries without importing the unexported interface.
type AuditQuerier = auditWriter

var _ AuditQuerier = (db.Querier)(nil)
