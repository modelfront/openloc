package reporoot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDir_IsTheRepositoryRoot(t *testing.T) {
	// The migrations folder is what most callers look for.
	if _, err := os.Stat(Join("internal", "database", "migrations")); err != nil {
		t.Fatalf("Join(internal/database/migrations) does not exist: %v", err)
	}
}

func writeGoMod(t *testing.T, dir, module string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+module+"\n\ngo 1.26\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFind_SkipsNestedModules(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	writeGoMod(t, root, modulePath)
	nested := filepath.Join(root, "nested")
	writeGoMod(t, nested, "openloc/nested")
	pkg := filepath.Join(nested, "internal", "x")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(pkg)

	got, err := find()
	if err != nil {
		t.Fatal(err)
	}
	if got != root {
		t.Fatalf("find() = %q, want %q", got, root)
	}
}

func TestFind_FailsOutsideTheModule(t *testing.T) {
	dir := t.TempDir()
	writeGoMod(t, dir, "example.com/other")
	t.Chdir(dir)

	if got, err := find(); err == nil {
		t.Fatalf("find() = %q, want an error", got)
	}
}
