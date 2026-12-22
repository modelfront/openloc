package filterprofile

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/parser"
)

// MaxExtensions is the most extra file endings one profile may have.
const MaxExtensions = 20

// extensionPattern is the shape of a stored ending (the column's check).
var extensionPattern = regexp.MustCompile(`^\.[a-z0-9][a-z0-9_-]{0,19}$`)

// normalizeExtensions returns the extra file endings of a profile of format
// as stored: lower case, with a leading dot, each once, in the order given.
// A new ending OpenLoc already has a rule for is refused, so a project's pick
// per format keeps deciding how those files are read; an ending in kept (the
// profile's own, stored before OpenLoc learned it) stays. MadCap Flare files
// are told apart by their content and package, so Flare profiles take none.
func normalizeExtensions(format string, in, kept []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, raw := range in {
		ext := strings.ToLower(strings.TrimSpace(raw))
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		if !extensionPattern.MatchString(ext) {
			return nil, endingError(httputil.NewClientError(fmt.Sprintf("%q is not a file ending. Use a dot and up to 20 letters or digits, such as .arb.", strings.TrimSpace(raw))))
		}
		if parser.KnownExtension(ext) && !slices.Contains(kept, ext) {
			return nil, endingError(httputil.NewClientError(fmt.Sprintf("OpenLoc already reads %s files. Add only endings it does not read.", ext)))
		}
		if !slices.Contains(out, ext) {
			out = append(out, ext)
		}
	}
	if len(out) > 0 && format == FormatFlare {
		return nil, endingError(httputil.NewClientError("MadCap Flare file configurations cannot have extra file endings."))
	}
	if len(out) > MaxExtensions {
		return nil, endingError(httputil.NewClientError(fmt.Sprintf("A file configuration can have at most %d extra file endings.", MaxExtensions)))
	}
	return out, nil
}

// requireEnding refuses a regex text profile without an extra ending: it
// is the only way a file reaches such a profile.
func requireEnding(format string, exts []string) error {
	if format == FormatRegex && len(exts) == 0 {
		return endingError(httputil.NewClientError("Add at least one file ending: a regex text file configuration reads only files with its endings."))
	}
	return nil
}

// setExtensions replaces the extra endings of the tenant's profile id. An
// ending another live profile of the tenant has is a conflict that names it.
func setExtensions(ctx context.Context, q db.Querier, tenantID, id int64, exts []string) error {
	for _, ext := range exts {
		other, err := q.GetFilterProfileByExtension(ctx, db.GetFilterProfileByExtensionParams{TenantID: tenantID, Extension: ext})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return fmt.Errorf("read profile of %s: %w", ext, err)
		case other.ID != id:
			return extensionTaken(ext, other.Name)
		}
	}
	if err := q.DeleteFilterProfileExtensions(ctx, db.DeleteFilterProfileExtensionsParams{TenantID: tenantID, FilterProfileID: id}); err != nil {
		return fmt.Errorf("clear file endings: %w", err)
	}
	for _, ext := range exts {
		err := q.AddFilterProfileExtension(ctx, db.AddFilterProfileExtensionParams{TenantID: tenantID, Extension: ext, FilterProfileID: id})
		if httputil.IsUniqueViolationOn(err, "filter_profile_extensions_pkey") {
			// Another save took it after the check above.
			return extensionTaken(ext, "")
		}
		if err != nil {
			return fmt.Errorf("add file ending %s: %w", ext, err)
		}
	}
	return nil
}

func extensionTaken(ext, owner string) error {
	if owner == "" {
		return endingError(httputil.NewConflictError(fmt.Sprintf("Another file configuration already reads %s files.", ext)))
	}
	return endingError(httputil.NewConflictError(fmt.Sprintf("The file configuration %q already reads %s files. Remove the ending there first.", owner, ext)))
}

// endingError ties err to the `extensions` field, so the form shows it under
// Extra file endings.
func endingError(err error) error { return httputil.WithField("extensions", err) }

// attachExtensions sets Extensions on every profile: the tenant's endings
// on its own profiles, none on a built-in.
func attachExtensions(ctx context.Context, q db.Querier, tenantID int64, profiles []Profile) error {
	rows, err := q.ListFilterProfileExtensions(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("list file endings: %w", err)
	}
	byProfile := make(map[int64][]string, len(rows))
	for _, r := range rows {
		byProfile[r.FilterProfileID] = append(byProfile[r.FilterProfileID], r.Extension)
	}
	for i := range profiles {
		profiles[i].Extensions = byProfile[profiles[i].ID]
		if profiles[i].Extensions == nil {
			profiles[i].Extensions = []string{}
		}
	}
	return nil
}

// DetectFormat resolves an upload's format by the tenant's profile that
// names the file's ending, else as parser.DetectFormat does. With a profile,
// profileID is that profile, which reads the file unless the uploader picks
// another of its format. The profile comes first so that an ending OpenLoc
// learns to read after an organization stored it keeps that organization's
// reading. "" when neither knows the file.
func DetectFormat(ctx context.Context, q db.Querier, tenantID int64, name string, content []byte) (format string, profileID *int64, err error) {
	if ext := strings.ToLower(path.Ext(name)); extensionPattern.MatchString(ext) {
		p, err := q.GetFilterProfileByExtension(ctx, db.GetFilterProfileByExtensionParams{TenantID: tenantID, Extension: ext})
		switch {
		case err == nil:
			return p.Format, &p.ID, nil
		case !errors.Is(err, pgx.ErrNoRows):
			return "", nil, fmt.Errorf("read profile of %s: %w", ext, err)
		}
	}
	return parser.DetectFormat(name, content), nil, nil
}
