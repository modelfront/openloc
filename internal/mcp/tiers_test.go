package mcp_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"openloc/internal/auth"
	"openloc/internal/mcp"
)

// noBackend satisfies Backend for building the tool tiers; registering a
// tool never calls the backend.
type noBackend struct{ mcp.Backend }

// TestEveryTierBuilds builds every tier with every optional tool on, as the
// server does at start: a tool whose schema the SDK refuses panics here, in
// a unit test, instead of on a tier's first call.
func TestEveryTierBuilds(t *testing.T) {
	s, err := mcp.NewServer(mcp.Deps{Backend: noBackend{}, Version: "test", IssueReports: true, LLMLog: true, Prebuild: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.BuiltTiersForTest(); got != 7 {
		t.Fatalf("Prebuild built %d tiers, want 7", got)
	}
}

func TestTierBuiltOnFirstUseOnce(t *testing.T) {
	s, err := mcp.NewServer(mcp.Deps{Backend: noBackend{}, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if got := s.BuiltTiersForTest(); got != 0 {
		t.Fatalf("built %d tiers before any call, want 0", got)
	}
	var wg sync.WaitGroup
	got := make([]*sdk.Server, 16)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i] = s.TierServerForTest(true, false, false)
		}()
	}
	wg.Wait()
	for i, srv := range got {
		if srv == nil || srv != got[0] {
			t.Fatalf("call %d got server %p, want the one shared server %p", i, srv, got[0])
		}
	}
	if n := s.BuiltTiersForTest(); n != 1 {
		t.Fatalf("built %d tiers after calls to one, want 1", n)
	}
	if s.TierServerForTest(true, true, true) != nil {
		t.Fatal("a tier that does not exist got a server")
	}
}

// schemaType is the top-level "type" of a tool schema as it goes on the wire.
func schemaType(t *testing.T, tool, which string, schema any) string {
	t.Helper()
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatalf("marshal %s for %q: %v", which, tool, err)
	}
	var s struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("unmarshal %s for %q: %v", which, tool, err)
	}
	return s.Type
}

// TestOutputSchemasAreObjectsAndOpen pins two rules on every tool's
// tools/list entry:
//
//   - The outputSchema is an OBJECT. A bare Go slice infers `type: "array"`,
//     which the negotiated protocol version forbids, and a real client then
//     rejects the WHOLE tools/list. The Go SDK permits slices and its own
//     client does not check, so a round-trip alone passes; the emitted schema
//     is what counts. The inputSchema must be an object too.
//   - The outputSchema is never closed (`additionalProperties: false`, the Go
//     struct default), nested types included: a client holding a cached
//     tools/list validates a new field against the old schema and rejects the
//     whole response. Input schemas stay closed on purpose: rejecting an
//     unknown argument catches a model's typo.
func TestOutputSchemasAreObjectsAndOpen(t *testing.T) {
	s, err := mcp.NewServer(mcp.Deps{Backend: noBackend{}, Version: "test", IssueReports: true, LLMLog: true})
	if err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithClaims(context.Background(), &auth.Claims{TenantID: 1, UserID: 1, Role: "owner"})
	cs, err := s.ConnectInProcess(ctx, "owner")
	if err != nil {
		t.Fatalf("ConnectInProcess: %v", err)
	}
	defer cs.Close()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(res.Tools) == 0 {
		t.Fatal("no tools returned")
	}
	for _, tool := range res.Tools {
		if tool.OutputSchema == nil {
			t.Errorf("tool %q has no outputSchema", tool.Name)
			continue
		}
		if typ := schemaType(t, tool.Name, "outputSchema", tool.OutputSchema); typ != "object" {
			t.Errorf("tool %q has outputSchema.type=%q, want \"object\" "+
				"— wrap the result in a struct (see the note in backend.go)", tool.Name, typ)
		}
		if tool.InputSchema != nil {
			if typ := schemaType(t, tool.Name, "inputSchema", tool.InputSchema); typ != "object" {
				t.Errorf("tool %q has inputSchema.type=%q, want \"object\"", tool.Name, typ)
			}
		}
		raw, err := json.Marshal(tool.OutputSchema)
		if err != nil {
			t.Fatalf("marshal %s: %v", tool.Name, err)
		}
		if strings.Contains(string(raw), `"additionalProperties":false`) {
			t.Errorf("%s advertises a CLOSED output schema — adding any field later "+
				"will break clients with a cached schema. Schema: %s", tool.Name, raw)
		}
	}
}
