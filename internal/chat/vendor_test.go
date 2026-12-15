package chat

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"openloc/internal/auth"
)

// Every route of a vendor org's app (VendorOrgRoutes.tsx) has a vendor page,
// so the assistant there can name and open every page its user can, and only
// those: a page it would open lands somewhere real.
func TestVendorRegistryCoversVendorRoutes(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "web", "src", "components", "layout", "VendorOrgRoutes.tsx"))
	if err != nil {
		t.Fatalf("read VendorOrgRoutes.tsx: %v", err)
	}
	routes := map[string]bool{}
	for _, m := range regexp.MustCompile(`path="([^"]+)"`).FindAllStringSubmatch(string(src), -1) {
		routes[m[1]] = true
	}
	if len(routes) < 15 {
		t.Fatalf("found only %d routes — the VendorOrgRoutes.tsx parse is broken", len(routes))
	}
	// The catch-all goes home, /ai-settings and /access-keys redirect; issue detail and
	// shared charts are opened from a link, never named.
	without := map[string]bool{"*": true, "/ai-settings": true, "/access-keys": true, "/issues/:issueId": true, "/shared/charts/:token": true, "/dashboards/:dashboardId/charts/:chartId": true}
	param := regexp.MustCompile(`:[A-Za-z]+`)
	for r := range routes {
		if without[r] {
			continue
		}
		if describeVendorPath(param.ReplaceAllString(r, "1")) == "" {
			t.Errorf("vendor route %s has no page in pages_registry_vendor.go", r)
		}
	}
	for _, p := range vendorPages {
		path, err := buildPathIn(vendorPages, p.name, map[string]int64{"project_id": 1, "job_id": 1, "dashboard_id": 1, "pinned_dashboard_id": 1, "user_id": 1}, "")
		if err != nil {
			t.Errorf("vendor page %s: %v", p.name, err)
			continue
		}
		pattern := param.ReplaceAllString(path, "1")
		matched := false
		for r := range routes {
			if param.ReplaceAllString(r, "1") == pattern {
				matched = true
			}
		}
		if !matched {
			t.Errorf("vendor page %s opens %s, which VendorOrgRoutes.tsx has no route for", p.name, path)
		}
	}
}

// navigate_to in a vendor org offers only the vendor app's pages and refuses
// a page of an ordinary org's app.
func TestVendorNavigate(t *testing.T) {
	schema := string(vendorNavigateToolDef().InputSchema)
	if !strings.Contains(schema, `"tasks"`) || strings.Contains(schema, `"memories"`) {
		t.Errorf("vendor navigate_to pages: %s", schema)
	}
	var events []Event
	content, isErr := executeVendorNavigate(json.RawMessage(`{"page":"job_editor","project_id":3,"job_id":9}`), func(e Event) { events = append(events, e) })
	if isErr || len(events) != 1 || events[0].Path != "/projects/3/jobs/9/edit" {
		t.Errorf("open a task's editor: %q %v %+v", content, isErr, events)
	}
	if _, isErr := executeVendorNavigate(json.RawMessage(`{"page":"memories"}`), func(Event) {}); !isErr {
		t.Error("a vendor's assistant opened the translation memories page")
	}
}

// A vendor org's assistant is told whose work it reaches and which pages
// exist, has no highlights or tours, and says so when the client allows no
// AI edits.
func TestVendorSystemPrompt(t *testing.T) {
	c := &auth.Claims{TenantID: 30, UserID: 7, Role: auth.RoleLinguist}
	allOn := &auth.VendorAIAccess{MCP: true, Assistant: true, Edits: true}

	p := systemPrompt(c, true, true, "/tasks/ready", nil, allOn)
	if !strings.Contains(p.Stable, "vendor organization") || strings.Contains(p.Stable, "start_tour") {
		t.Errorf("vendor prompt: %s", p.Stable)
	}
	if !strings.Contains(p.Volatile, "their Tasks page") {
		t.Errorf("vendor page line: %q", p.Volatile)
	}
	if strings.Contains(p.Stable, "allows no changes") {
		t.Error("the prompt says no AI edits while the client allows them")
	}

	noEdits := &auth.VendorAIAccess{MCP: true, Assistant: true}
	if p := systemPrompt(c, true, true, "", nil, noEdits); !strings.Contains(p.Stable, "allows no changes") {
		t.Errorf("edits off is not in the prompt: %s", p.Stable)
	}

	customer := systemPrompt(c, true, true, "/tasks", nil, nil)
	if strings.Contains(customer.Stable, "vendor organization") || !strings.Contains(customer.Stable, "start_tour") {
		t.Errorf("an ordinary org's prompt changed: %s", customer.Stable)
	}
}

// A vendor org's assistant offers the issue report playbook only.
func TestVendorPlaybooks(t *testing.T) {
	schema := string(getPlaybookToolDefFor(true, true).InputSchema)
	if !strings.Contains(schema, vendorPlaybook) || strings.Contains(schema, "demo-overview") {
		t.Errorf("vendor playbooks: %s", schema)
	}
	if line := playbooksLineFor(auth.RoleAdmin, true, true); strings.Contains(line, "tour-") {
		t.Errorf("vendor playbook line offers a tour: %s", line)
	}
}
