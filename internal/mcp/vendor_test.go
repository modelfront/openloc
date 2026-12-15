package mcp

import (
	"context"
	"errors"
	"testing"

	"openloc/internal/auth"
)

// vendorCtx is a vendor org member's request ctx, as the auth middleware
// leaves it: their own claims and the vendor org mark, with every AI switch
// of the client on.
func vendorCtx(t *testing.T, c auth.Claims) context.Context {
	t.Helper()
	return vendorCtxWith(t, c, auth.VendorAIAccess{MCP: true, Assistant: true, Edits: true})
}

func vendorCtxWith(t *testing.T, c auth.Claims, ai auth.VendorAIAccess) context.Context {
	t.Helper()
	r := auth.WithVendorOrgForTest(context.Background(), auth.VendorOrg{VendorTenantID: 30, ClientTenantID: 10, AI: ai})
	return auth.WithClaims(r, &c)
}

type grantCall struct {
	vendorID, userID int64
	target           auth.VendorTarget
	write            bool
}

func TestVendorCall(t *testing.T) {
	member := auth.Claims{TenantID: 30, UserID: 7, Role: auth.RoleLinguist}
	granted := auth.ActingVendor{VendorTenantID: 30, ClientTenantID: 10, VendorName: "Vendor One"}

	t.Run("a member of an ordinary org passes untouched", func(t *testing.T) {
		s := &Server{deps: Deps{VendorGrant: func(context.Context, int64, int64, auth.VendorTarget, bool) (auth.ActingVendor, error) {
			t.Fatal("the grant was asked for an ordinary org")
			return auth.ActingVendor{}, nil
		}}}
		c := auth.Claims{TenantID: 10, UserID: 7, Role: auth.RoleLinguist}
		ctx := auth.WithClaims(context.Background(), &c)
		got, err := s.vendorCall(ctx, toolSpec{name: "x"}, GetJobIn{JobID: 5})
		if err != nil || got != ctx {
			t.Fatalf("got (%v, %v), want the same ctx and no error", got, err)
		}
	})

	t.Run("a tool that says nothing is refused", func(t *testing.T) {
		s := &Server{}
		_, err := s.vendorCall(vendorCtx(t, member), toolSpec{name: "x"}, GetJobIn{JobID: 5})
		if !errors.Is(err, errDenied) {
			t.Fatalf("err = %v, want errDenied", err)
		}
	})

	t.Run("an own-org tool runs in the vendor org", func(t *testing.T) {
		s := &Server{}
		ctx := vendorCtx(t, member)
		got, err := s.vendorCall(ctx, toolSpec{name: "x", vendor: vendorOwn}, ListMyTasksIn{})
		if err != nil || got != ctx {
			t.Fatalf("got (%v, %v), want the same ctx and no error", got, err)
		}
	})

	t.Run("an acting tool runs as the client's linguist on the grant", func(t *testing.T) {
		var calls []grantCall
		s := &Server{deps: Deps{VendorGrant: func(_ context.Context, vendorID, userID int64, tg auth.VendorTarget, write bool) (auth.ActingVendor, error) {
			calls = append(calls, grantCall{vendorID, userID, tg, write})
			return granted, nil
		}}}
		in := vendorCtx(t, member)
		got, err := s.vendorCall(in, toolSpec{name: "x", vendor: vendorActing, requireWrite: true}, SaveDraftIn{TranslationID: 42})
		if err != nil {
			t.Fatal(err)
		}
		if len(calls) != 1 || calls[0].vendorID != 30 || calls[0].userID != 7 || !calls[0].write ||
			calls[0].target.TranslationID == nil || *calls[0].target.TranslationID != 42 {
			t.Fatalf("grant calls = %+v, want one write check of translation 42 for user 7 of vendor 30", calls)
		}
		if tid := auth.TenantIDFromContext(got); tid != 10 {
			t.Errorf("tenant = %d, want the client's 10", tid)
		}
		if role := auth.RoleFromContext(got); role != auth.RoleLinguist {
			t.Errorf("role = %q, want linguist", role)
		}
		if a, ok := auth.ActingVendorFromContext(got); !ok || a.VendorTenantID != 30 {
			t.Errorf("acting vendor = %+v, %v, want vendor 30", a, ok)
		}
		if _, ok := auth.VendorOrgFromContext(got); ok {
			t.Error("acting work still reads as made in the vendor org")
		}
		if c, _ := auth.ClaimsFromContext(in); c.TenantID != 30 || c.Role != auth.RoleLinguist {
			t.Errorf("the member's own claims changed: %+v", c)
		}
		if _, ok := auth.VendorOrgFromContext(in); !ok {
			t.Error("the member's own context no longer reads as the vendor org")
		}
	})

	t.Run("a read asks for no current step", func(t *testing.T) {
		var write bool
		s := &Server{deps: Deps{VendorGrant: func(_ context.Context, _, _ int64, _ auth.VendorTarget, w bool) (auth.ActingVendor, error) {
			write = w
			return granted, nil
		}}}
		if _, err := s.vendorCall(vendorCtx(t, member), toolSpec{name: "x", vendor: vendorActing}, GetJobIn{JobID: 5}); err != nil {
			t.Fatal(err)
		}
		if write {
			t.Error("a read tool asked for a write grant")
		}
	})

	t.Run("with AI edits off, a write is refused and a read still runs", func(t *testing.T) {
		calls := 0
		s := &Server{deps: Deps{VendorGrant: func(context.Context, int64, int64, auth.VendorTarget, bool) (auth.ActingVendor, error) {
			calls++
			return granted, nil
		}}}
		ctx := vendorCtxWith(t, member, auth.VendorAIAccess{MCP: true, Assistant: true})
		_, err := s.vendorCall(ctx, toolSpec{name: "x", vendor: vendorActing, requireWrite: true}, SaveDraftIn{TranslationID: 42})
		if !errors.Is(err, errDenied) || calls != 0 {
			t.Fatalf("write with edits off: err = %v, grant calls = %d; want errDenied before any grant", err, calls)
		}
		if _, err := s.vendorCall(ctx, toolSpec{name: "x", vendor: vendorActing}, GetJobIn{JobID: 5}); err != nil {
			t.Errorf("read with edits off: %v", err)
		}
		if _, err := s.vendorCall(ctx, toolSpec{name: "x", vendor: vendorOnly, requireWrite: true}, VendorTaskIDsIn{}); err != nil {
			t.Errorf("the vendor's own queue write with edits off: %v", err)
		}
	})

	t.Run("no task is a refusal", func(t *testing.T) {
		s := &Server{deps: Deps{VendorGrant: func(context.Context, int64, int64, auth.VendorTarget, bool) (auth.ActingVendor, error) {
			return auth.ActingVendor{}, auth.ErrNoVendorWork
		}}}
		_, err := s.vendorCall(vendorCtx(t, member), toolSpec{name: "x", vendor: vendorActing}, GetJobIn{JobID: 5})
		if !errors.Is(err, errDenied) {
			t.Fatalf("err = %v, want errDenied", err)
		}
	})

	t.Run("a failed check is an error, not a refusal", func(t *testing.T) {
		boom := errors.New("db down")
		s := &Server{deps: Deps{VendorGrant: func(context.Context, int64, int64, auth.VendorTarget, bool) (auth.ActingVendor, error) {
			return auth.ActingVendor{}, boom
		}}}
		_, err := s.vendorCall(vendorCtx(t, member), toolSpec{name: "x", vendor: vendorActing}, GetJobIn{JobID: 5})
		if !errors.Is(err, boom) || errors.Is(err, errDenied) {
			t.Fatalf("err = %v, want the check's error", err)
		}
	})

	for name, c := range map[string]auth.Claims{
		"an impersonation never acts": {TenantID: 30, UserID: 7, Role: auth.RoleLinguist, Impersonated: true},
		"the demo never acts":         {TenantID: 30, UserID: 7, Role: auth.RoleLinguist, Demo: true},
	} {
		t.Run(name, func(t *testing.T) {
			s := &Server{deps: Deps{VendorGrant: func(context.Context, int64, int64, auth.VendorTarget, bool) (auth.ActingVendor, error) {
				t.Fatal("the grant was asked")
				return granted, nil
			}}}
			_, err := s.vendorCall(vendorCtx(t, c), toolSpec{name: "x", vendor: vendorActing}, GetJobIn{JobID: 5})
			if !errors.Is(err, errDenied) {
				t.Fatalf("err = %v, want errDenied", err)
			}
		})
	}

	t.Run("no grant wired refuses", func(t *testing.T) {
		s := &Server{}
		_, err := s.vendorCall(vendorCtx(t, member), toolSpec{name: "x", vendor: vendorActing}, GetJobIn{JobID: 5})
		if !errors.Is(err, errDenied) {
			t.Fatalf("err = %v, want errDenied", err)
		}
	})
}

func TestTierRegisters(t *testing.T) {
	for _, tc := range []struct {
		name string
		t    tier
		spec toolSpec
		want bool
	}{
		{"linguist tier, member tool", tier{}, toolSpec{}, true},
		{"linguist tier, manager tool", tier{}, toolSpec{requireManager: true}, false},
		{"vendor tier, closed tool", tier{vendor: true}, toolSpec{}, false},
		{"vendor tier, own-org tool", tier{vendor: true}, toolSpec{vendor: vendorOwn}, true},
		{"vendor tier, acting tool", tier{vendor: true}, toolSpec{vendor: vendorActing}, true},
		{"vendor linguist tier, manager tool", tier{vendor: true}, toolSpec{requireManager: true, vendor: vendorOwn}, false},
		{"vendor manager tier, manager tool", tier{vendor: true, manager: true}, toolSpec{requireManager: true, vendor: vendorOwn}, true},
	} {
		if got := tc.t.registers(tc.spec); got != tc.want {
			t.Errorf("%s: registers = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestMustTargetVendorWork(t *testing.T) {
	mustTargetVendorWork[GetJobIn](toolSpec{name: "ok", vendor: vendorActing})
	mustTargetVendorWork[ListMyTasksIn](toolSpec{name: "own", vendor: vendorOwn})
	defer func() {
		if recover() == nil {
			t.Error("an acting tool whose input names no target did not stop the server")
		}
	}()
	mustTargetVendorWork[ListMyTasksIn](toolSpec{name: "bad", vendor: vendorActing})
}

// The built-in assistant reaches the same tool surface as /mcp: in a vendor
// org, its vendor tier, never the client's tools.
func TestConnectInProcessVendorTier(t *testing.T) {
	s, err := NewServer(Deps{Backend: NewDirectBackend(nil)})
	if err != nil {
		t.Fatal(err)
	}
	names := func(ctx context.Context) map[string]bool {
		t.Helper()
		cs, err := s.ConnectInProcess(ctx, auth.RoleLinguist)
		if err != nil {
			t.Fatal(err)
		}
		defer cs.Close()
		res, err := cs.ListTools(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, tool := range res.Tools {
			out[tool.Name] = true
		}
		return out
	}
	member := auth.Claims{TenantID: 30, UserID: 7, Role: auth.RoleLinguist}
	inVendor := names(vendorCtx(t, member))
	if !inVendor[toolListMyTasks] || inVendor["openloc_apply_mt"] || inVendor["openloc_list_segmentation_profiles"] {
		t.Errorf("vendor org's in-process tools are not the vendor tier: apply_mt=%v list_my_tasks=%v",
			inVendor["openloc_apply_mt"], inVendor[toolListMyTasks])
	}
	c := auth.Claims{TenantID: 10, UserID: 7, Role: auth.RoleLinguist}
	if inClient := names(auth.WithClaims(context.Background(), &c)); !inClient["openloc_apply_mt"] {
		t.Error("an ordinary org's in-process linguist tools lost apply_mt")
	}
}
