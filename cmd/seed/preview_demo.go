package main

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"

	"openloc/internal/auth"
	"openloc/internal/config"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	pt "openloc/internal/parser/pptxtest"
	"openloc/internal/settings"
)

// The document preview demo: an en→fr project whose files are stored as real
// uploads (an HTML page, a Markdown guide, an Excel sheet, a PowerPoint deck
// and an XML file), so the editor's document preview has a file of each kind
// it renders, and one it does not. A few segments carry
// draft translations, so the preview shows translated and untranslated text
// side by side.
//
// It lives in the second org, like the other demos: the main org's seed steps
// pick its newest project and template.
const previewDemoProjectName = "Document preview demo"

const previewDemoHTML = `<!DOCTYPE html>
<html><head><title>Garden chairs</title>
<style>body{font-family:Georgia,serif;margin:32px;max-width:640px}h1{color:#1f4e79}
.price{font-size:20px;font-weight:bold}button{padding:6px 14px}td,th{border:1px solid #ccc;padding:4px 8px}</style>
</head><body>
<h1>Folding garden chair</h1>
<p>Light enough to carry with one hand. Folds flat in two seconds.</p>
<p class="price">Only 49 euros</p>
<button>Add to cart</button>
<h2>Details</h2>
<ul><li>Weatherproof oak frame</li><li>Holds up to 120 kg</li></ul>
<table><tr><th>Colour</th><th>In stock</th></tr><tr><td>Natural</td><td>Yes</td></tr><tr><td>Dark grey</td><td>Ships in a week</td></tr></table>
</body></html>`

const previewDemoMarkdown = `# Getting started

Install the app from your store. Open it and sign in with your work email.

## Your first project

1. Click New project.
2. Pick the languages.
3. Upload your files.

> Tip: you can drop several files at once.
`

// Drafts by source text, written into the fr translations after the upload.
var previewDemoDrafts = map[string]string{
	"Folding garden chair":                 "Chaise de jardin pliante",
	"Light enough to carry with one hand.": "Assez légère pour la porter d'une main.",
	"# Getting started":                    "# Premiers pas",
	"Welcome":                              "Bienvenue",
	"Quarterly business review":            "Revue trimestrielle",
	"Hello again":                          "Rebonjour",
}

const previewDemoXML = `<?xml version="1.0" encoding="UTF-8"?>
<messages><message id="greeting">Hello again</message><message id="farewell">See you soon</message></messages>`

// previewDemoDeck is a two-slide deck: a title slide with a coloured banner,
// then a list beside a table, with speaker notes.
func previewDemoDeck() []byte {
	const inch = 914400
	p := func(text string) string { return pt.P(pt.R(`lang="en-US" sz="2000"`, text)) }
	title := pt.At(pt.TextBox(2, pt.P(pt.R(`lang="en-US" sz="4000" b="1"`, "Quarterly business review"))),
		inch, 2*inch, 11*inch, 1.5*inch, pt.SolidFill("DDEBF7"))
	sub := pt.At(pt.TextBox(3, p("Prepared for the leadership team")), inch, 4*inch, 11*inch, inch)
	list := pt.At(pt.TextBox(2, p("Revenue grew by twelve percent."), p("Two new offices opened."), p("Customers are happier than ever.")),
		inch/2, inch, 6*inch, 3*inch)
	table := pt.Table(3, []string{p("Region"), p("Growth")}, []string{p("Europe"), p("8%")}, []string{p("Asia"), p("21%")})
	return pt.Build(pt.Deck{Slides: []pt.Slide{
		{Shapes: title + sub, Notes: p("Welcome everyone.")},
		{Shapes: list + strings.Replace(table, `<a:off x="0" y="0"/>`, `<a:off x="5486400" y="914400"/>`, 1)},
	}})
}

func previewDemoWorkbook() ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	rows := [][]string{
		{"en", "fr", "Notes"},
		{"Welcome", "", "Home screen title"},
		{"Your order has shipped.", "", "Push notification"},
		{"Track your parcel", "", "Button, keep short"},
	}
	for r, row := range rows {
		for c, v := range row {
			cell, err := excelize.CoordinatesToCellName(c+1, r+1)
			if err != nil {
				return nil, err
			}
			if err := f.SetCellValue("Sheet1", cell, v); err != nil {
				return nil, err
			}
		}
	}
	header, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"DDEBF7"}}})
	if err != nil {
		return nil, err
	}
	if err := f.SetCellStyle("Sheet1", "A1", "C1", header); err != nil {
		return nil, err
	}
	if err := f.SetColWidth("Sheet1", "A", "B", 32); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// healPreviewDemo creates the project in the "acme" org unless one by its
// name is already there. Without file storage it says so and skips.
func healPreviewDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, cfg config.Config, userID int64) {
	tenant, err := q.GetTenantBySlug(ctx, "acme")
	if err != nil {
		log.Printf("⚠ Document preview demo skipped, no second org: %v", err)
		return
	}
	projects, err := q.ListProjects(ctx, tenant.ID)
	if err != nil {
		log.Printf("⚠ Document preview demo: list projects: %v", err)
		return
	}
	for _, p := range projects {
		if p.Name == previewDemoProjectName {
			return
		}
	}
	storage, err := seedStorage(ctx, cfg)
	if err != nil {
		log.Printf("⚠ Document preview demo skipped, no file storage: %v", err)
		return
	}
	if err := createPreviewDemo(ctx, q, pool, storage, tenant.ID, userID); err != nil {
		log.Printf("⚠ Document preview demo not created: %v", err)
		return
	}
	log.Printf("✓ Document preview demo created in %s", tenant.Name)
}

func createPreviewDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, storage file.BlobStore, tenantID, userID int64) error {
	source, target := "en", "fr"
	profile, err := settings.CreateProfileFor(ctx, q, db.CreateSettingsProfileParams{TenantID: tenantID, FuzzyThreshold: 0.75}, source)
	if err != nil {
		return fmt.Errorf("create settings profile: %w", err)
	}
	if err := settings.CreateDefaultWorkflowSteps(ctx, q, tenantID, profile.ID); err != nil {
		return fmt.Errorf("create workflow steps: %w", err)
	}
	project, err := q.CreateProject(ctx, db.CreateProjectParams{
		Name: previewDemoProjectName, SourceLanguage: source, TargetLanguages: []string{target},
		TenantID: tenantID, SettingsProfileID: profile.ID,
		Status: db.ProjectStatusInProgress, CreatedBy: auth.UserIDPtr(userID),
	})
	if err != nil {
		return fmt.Errorf("create project: %w", err)
	}
	workbook, err := previewDemoWorkbook()
	if err != nil {
		return fmt.Errorf("build workbook: %w", err)
	}
	// The seed uploads as the org's owner would; no task enqueuer, so the
	// upload runs no pre-translation.
	ctx = auth.WithClaims(ctx, &auth.Claims{TenantID: tenantID, UserID: userID, Role: "owner"})
	h := file.NewHandler(q, pool, storage, nil)
	for _, f := range []struct {
		name    string
		content []byte
	}{
		{"garden-chair.html", []byte(previewDemoHTML)},
		{"getting-started.md", []byte(previewDemoMarkdown)},
		{"app-strings.xlsx", workbook},
		{"quarterly-review.pptx", previewDemoDeck()},
		{"messages.xml", []byte(previewDemoXML)},
	} {
		res, err := h.Ingest(ctx, project, f.name, f.content, file.IngestOptions{})
		if err != nil {
			return fmt.Errorf("upload %s: %w", f.name, err)
		}
		for src, tr := range previewDemoDrafts {
			if _, err := pool.Exec(ctx, `
				UPDATE translations t SET active_text = $1, status = 'needs_review'
				FROM segments s
				WHERE s.id = t.segment_id AND s.file_id = $2 AND s.source_text = $3 AND t.target_language = $4`,
				tr, res.File.ID, src, target); err != nil {
				return fmt.Errorf("draft in %s: %w", f.name, err)
			}
		}
	}
	return nil
}
