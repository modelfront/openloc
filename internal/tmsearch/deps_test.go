package tmsearch_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The server reaches Elasticsearch through esapi and the bare transport. The
// root package github.com/elastic/go-elasticsearch/v9 links the typed API,
// whose types package alone takes 2.8 GB to compile: the image build machine
// runs out of memory on it.
func TestServer_DoesNotLinkTheTypedAPI(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "openloc/cmd/server").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	pkgs := strings.Fields(string(out))
	if !slices.Contains(pkgs, "github.com/elastic/go-elasticsearch/v9/esapi") {
		t.Fatal("the server does not link esapi: the dependency list is not the server's")
	}
	for _, p := range pkgs {
		if p == "github.com/elastic/go-elasticsearch/v9" || strings.HasPrefix(p, "github.com/elastic/go-elasticsearch/v9/typedapi") {
			t.Fatalf("the server links %s; build the client from esapi and elastictransport instead", p)
		}
	}
}
