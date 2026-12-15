package file_test

// An MDX page uploads as an MDX file with the MDX Default configuration: its
// HTML and JSX tags, { } expressions and entities inside text become
// protected tags, and the export writes the translations into the page and
// leaves its code as it was.

import (
	"strings"
	"testing"

	"openloc/internal/filterprofile"
	"openloc/internal/testutil"
)

const mdxPage = `---
title: Acme pricing
date: 2025-01-01
---

import { Card } from '../components/Card.tsx'

# Pricing

Talk to <a href="/sales">our&nbsp;team</a> about {props.plan} plans.

<Card title="Start today" href="/start" style={{ margin: 0 }} />
`

func TestIntegrationMDXUpload(t *testing.T) {
	f := newSnapshotFixture(t, "MDXUpload")
	project := testutil.SeedProject(t, f.q, f.tenant.ID, "Site", "en", []string{"fr"})
	fileID := f.uploadAs(t, project.ID, "pricing.mdx", "text/markdown", mdxPage)

	var format string
	if err := f.pool.QueryRow(testutil.Ctx(), `SELECT format FROM files WHERE id = $1`, fileID).Scan(&format); err != nil {
		t.Fatal(err)
	}
	if format != "mdx" {
		t.Fatalf("format = %q, want mdx", format)
	}
	s := snapshotOf(t, f, fileID)
	if !s.Builtin || s.Format != filterprofile.FormatMDX || len(s.Options.TagPatterns) != 3 {
		t.Fatalf("snapshot = %+v, want the MDX Default with three tag patterns", s)
	}
	if got := segmentTexts(t, f.pool, fileID); got != "Acme pricing|Pricing|Talk to ourteam about  plans.|Start today" {
		t.Errorf("source texts = %q, want the tags, expression and entity left out", got)
	}

	want := strings.NewReplacer(
		"title: Acme pricing", "title: FR:Acme pricing",
		"# Pricing", "# FR:Pricing",
		"Talk to <a", "FR:Talk to <a",
		`title="Start today"`, `title="FR:Start today"`,
	).Replace(mdxPage)
	if got := f.exportRich(t, fileID); got != want {
		t.Errorf("export =\n%s\nwant\n%s", got, want)
	}
}
