package portal

import (
	"context"
	"fmt"
	"net/http"
	"path"
	"strings"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
)

// Limits on one Download all. The zip is built in memory before the response
// starts, so a failure never leaves a cut-off zip behind a 200; each
// translation is compressed into it as soon as it is exported, so only the
// archive and one file are held at a time.
const (
	// MaxArchiveRequests caps the requests one Download all packs.
	MaxArchiveRequests = 20
	// maxArchiveBytes caps the translations one Download all holds.
	maxArchiveBytes = 200 << 20
)

var (
	errNothingReady    = &codedError{status: http.StatusConflict, code: "not_ready", msg: "Nothing is ready to download yet."}
	errArchiveTooLarge = &codedError{status: http.StatusRequestEntityTooLarge, code: "archive_too_large",
		msg: "These translations are too large for one download. Download them one by one."}
)

// Archive packs every finished language of the user's requests into one
// zip, and returns it with the name it downloads under. Languages still
// running or failed are left out. pgx.ErrNoRows when a request is not
// theirs.
func (s *Service) Archive(ctx context.Context, exp Exporter, tenantID, userID int64, ids []int64) ([]byte, string, error) {
	zw := pipeline.NewZipWriter()
	size, added := 0, 0
	name := "translations.zip"
	for _, id := range ids {
		p, err := s.q.GetMyPortalProject(ctx, db.GetMyPortalProjectParams{ID: id, TenantID: tenantID, UserID: &userID})
		if err != nil {
			return nil, "", err
		}
		jobs, err := s.q.ListPortalProjectJobs(ctx, id)
		if err != nil {
			return nil, "", fmt.Errorf("list request jobs: %w", err)
		}
		rows := toJobRows(jobs)
		if len(ids) == 1 && oneFile(rows) {
			name = strings.TrimSuffix(p.Name, path.Ext(p.Name)) + ".zip"
		}
		for _, j := range rows {
			if !downloadable(jobState(j)) {
				continue
			}
			data, fileName, err := exp.ExportFile(ctx, tenantID, j.FileID, j.TargetLanguage)
			if err != nil {
				return nil, "", err
			}
			if size += len(data); size > maxArchiveBytes {
				return nil, "", errArchiveTooLarge
			}
			if err := zw.Add(downloadName(fileName, j.TargetLanguage), data); err != nil {
				return nil, "", err
			}
			added++
		}
	}
	if added == 0 {
		return nil, "", errNothingReady
	}
	data, err := zw.Bytes()
	if err != nil {
		return nil, "", err
	}
	return data, name, nil
}

// oneFile reports jobs that all belong to one file.
func oneFile(jobs []jobRow) bool {
	for _, j := range jobs {
		if j.FileID != jobs[0].FileID {
			return false
		}
	}
	return true
}

// downloadName is what one file in one language downloads as on the portal:
// the language, a space, then the file's own name ("de report.docx"). The
// Portal page names its Download buttons the same way (translatedFileName).
func downloadName(name, lang string) string {
	return lang + " " + name
}
