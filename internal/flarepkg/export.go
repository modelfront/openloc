package flarepkg

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"openloc/internal/attachbatch"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/langcode"
	"openloc/internal/limiter"
	"openloc/internal/parser"
	"openloc/internal/pipeline"
	"openloc/internal/projectevents"
)

var errTooLarge = pipeline.NewArchiveError(http.StatusRequestEntityTooLarge, "This MadCap Flare project is too large for one download.")

var errDownloadBusy = pipeline.NewArchiveError(http.StatusServiceUnavailable, "Too many MadCap Flare projects are being downloaded right now. Try again in a moment.")

// downloadSpools holds one slot per download's Flare package zip on the pod's
// temporary disk, apart from the import runs' (attachbatch), so a long import
// never holds a download back. Each takes up to the package's size (500 MB at
// most); two at once use at most 1 GB, next to the archive each builds in its
// download slot. One tenant holds one.
var downloadSpools = limiter.New(2, 1, 5*time.Second, errDownloadBusy)

// Download is the translated project of one language, ready to send.
type Download struct {
	// Name is the uploaded zip's name with the language before it.
	Name  string
	Write func(ctx context.Context, out io.Writer) error
	// Event records the download in the project history once it is built.
	Event projectevents.Event
}

// PrepareDownload checks the package and the language, and returns how to
// write the project translated into lang: every entry of the uploaded zip in
// its order and at its path, each package file replaced by its translation,
// and the language set where a Flare file names one. Images and other entries
// are copied as stored.
func (s *Service) PrepareDownload(ctx context.Context, project db.Project, packageID int64, lang string) (Download, error) {
	pkg, err := s.get(ctx, project, packageID)
	if err != nil {
		return Download{}, err
	}
	lang = langcode.Normalize(lang)
	if lang == "" || !slices.Contains(langcode.NormalizeAll(project.TargetLanguages), lang) {
		return Download{}, httputil.NewClientError(fmt.Sprintf("%q is not a target language of this project.", lang))
	}
	files, err := s.q.ListFlarePackageFiles(ctx, db.ListFlarePackageFilesParams{PackageID: pkg.ID, TenantID: pkg.TenantID})
	if err != nil {
		return Download{}, fmt.Errorf("list flare package files: %w", err)
	}
	translated := map[string]int64{}
	for _, f := range files {
		if f.FileID != nil {
			translated[f.Path] = *f.FileID
		}
	}
	actorID, actorName := projectevents.ActorFromContext(ctx)
	return Download{
		Name: lang + "_" + pkg.Name,
		Write: func(ctx context.Context, out io.Writer) error {
			return s.writeTranslated(ctx, out, pkg, translated, lang)
		},
		Event: projectevents.Event{
			ProjectID: project.ID, TenantID: project.TenantID, Type: projectevents.TypeFlareDownloaded,
			ActorID: actorID, ActorName: actorName,
			Details: map[string]any{"package_name": pkg.Name, "target_language": lang, "files": len(translated)},
		},
	}, nil
}

// writeTranslated writes the package's zip with the files in translated
// (entry name → file id) replaced by their export in lang.
func (s *Service) writeTranslated(ctx context.Context, out io.Writer, pkg db.FlarePackage, translated map[string]int64, lang string) error {
	zr, err := attachbatch.OpenPackageZip(ctx, s.storage, downloadSpools, pkg)
	if errors.Is(err, errDownloadBusy) {
		return err
	}
	if err != nil {
		return fmt.Errorf("open flare package: %w", err)
	}
	defer zr.Close()
	zw := zip.NewWriter(out)
	var total int64
	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		data, replace, err := s.entryContent(ctx, pkg, f, translated, lang)
		if err != nil {
			return err
		}
		if !replace {
			if total += int64(f.CompressedSize64); total > pipeline.MaxArchiveBytes() {
				return errTooLarge
			}
			if err := zw.Copy(f); err != nil {
				return fmt.Errorf("copy %s: %w", f.Name, err)
			}
			continue
		}
		if total += int64(len(data)); total > pipeline.MaxArchiveBytes() {
			return errTooLarge
		}
		hdr := f.FileHeader
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(&hdr)
		if err != nil {
			return fmt.Errorf("create %s: %w", f.Name, err)
		}
		if _, err := w.Write(data); err != nil {
			return fmt.Errorf("write %s: %w", f.Name, err)
		}
	}
	return zw.Close()
}

// entryContent is the new content of an entry: its translation, or the entry
// with the language set to lang for the project file and a target. replace is
// false for an entry copied as stored.
func (s *Service) entryContent(ctx context.Context, pkg db.FlarePackage, f *zip.File, translated map[string]int64, lang string) ([]byte, bool, error) {
	if fileID, ok := translated[f.Name]; ok {
		data, _, err := s.exporter.ExportFile(ctx, pkg.TenantID, fileID, lang)
		if err != nil {
			return nil, false, fmt.Errorf("export %s: %w", f.Name, err)
		}
		return data, true, nil
	}
	p, _ := entryPath(f.Name)
	ext := strings.ToLower(path.Ext(p))
	if f.Name != pkg.ProjectFile && ext != ".fltar" {
		return nil, false, nil
	}
	content, err := readEntry(f)
	if err != nil {
		return nil, false, err
	}
	data, err := parser.Flare{}.ReconstructForLang(ctx, content, nil, parser.ExportLangs{Target: lang})
	if err != nil {
		// A file the parser cannot read stays as Flare wrote it.
		return nil, false, nil
	}
	return data, true, nil
}
