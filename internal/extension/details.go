package extension

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/logging"
	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

// Details are the name, description and logo people see for an
// integration, everywhere it shows. They come, first to last, from the Store
// catalog, the Store's signed listing in the zip, the saved row (what an
// owner or admin gave it, or an earlier version's), and the manifest.
type Details struct {
	Name        string
	Description string
	// Icon is a square PNG, checked by CheckIcon.
	Icon []byte
	// descriptionSet: a person sent a description, maybe empty, so it wins
	// over the listing's and the saved one (readDetailsForm).
	descriptionSet bool
}

// errNameNeeded is the answer to a zip that names nothing: no manifest
// name, no Store listing, no saved name.
const errNameNeeded = "This zip does not name its integration. Give it a name."

// checkDetails trims details given apart from the zip, by a person or the
// Store catalog, and checks them. Empty fields are not given.
func checkDetails(d Details) (Details, error) {
	d.Name, d.Description = strings.TrimSpace(d.Name), strings.TrimSpace(d.Description)
	if utf8.RuneCountInString(d.Name) > maxNameLen {
		return d, &InvalidPackageError{Field: "name", Msg: fmt.Sprintf("The name must be at most %d characters.", maxNameLen)}
	}
	if utf8.RuneCountInString(d.Description) > maxDescriptionLen {
		return d, &InvalidPackageError{Field: "description", Msg: fmt.Sprintf("The description must be at most %d characters.", maxDescriptionLen)}
	}
	if len(d.Icon) > 0 {
		icon, err := CheckIcon("The logo", d.Icon)
		if err != nil {
			return d, &InvalidPackageError{Field: "icon", Msg: err.Error()}
		}
		d.Icon = icon
	}
	return d, nil
}

// listingOf is the Store's signed listing of integration id in trust, nil
// when the zip has none or no trusted Store signed it. Its name and summary
// are cut to the limits, like the catalog's. A logo CheckIcon refuses is
// left out, so the saved logo or the zip's shows: the zip still installs,
// and the error tracker tells the Store's team to fix the listing.
func listingOf(ctx context.Context, id string, trust extsign.Result) *extsign.Listing {
	if trust.Listing == nil || !trust.Marketplace {
		return nil
	}
	l := *trust.Listing
	l.Name, l.Summary = clip(strings.TrimSpace(l.Name), maxNameLen), clip(strings.TrimSpace(l.Summary), maxDescriptionLen)
	if len(l.Icon) > 0 {
		if _, err := CheckIcon("The Store listing's logo", l.Icon); err != nil {
			logging.Error(ctx, err, "Store listing logo refused", "extension-listing-logo-invalid", logging.Label("extension_id", id))
			errtrack.Capture(ctx, err, errtrack.CaptureOptions{
				Class: errtrack.ClassDependencyDegraded, Message: "Store listing logo refused", Subsystem: "extension",
				Event: "extension-listing-logo-invalid", Entity: id,
			})
			l.Icon = nil
		}
	}
	return &l
}

// resolveDetails picks each field from the first source that has it: given
// (a person or the Store catalog), the signed listing, the saved row (nil
// when the id is not installed), the zip. A saved description is kept even
// when empty: an owner or admin may have cleared it. The name may come out
// empty; the caller decides what that means.
func resolveDetails(given Details, listing *extsign.Listing, saved *Details, m extsdk.Manifest, zipIcon []byte) Details {
	if listing == nil {
		listing = &extsign.Listing{}
	}
	if saved == nil {
		saved = &Details{Name: m.Name, Description: m.Description}
	}
	d := Details{
		Name:        firstNonEmpty(given.Name, listing.Name, saved.Name, m.Name),
		Description: firstNonEmpty(given.Description, listing.Summary, saved.Description),
		Icon:        firstNonEmptyBytes(given.Icon, listing.Icon, saved.Icon, zipIcon),
	}
	if given.descriptionSet {
		d.Description = given.Description
	}
	return d
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func firstNonEmptyBytes(b ...[]byte) []byte {
	for _, v := range b {
		if len(v) > 0 {
			return v
		}
	}
	return nil
}

// savedDetails are the details of the tenant's live integration with that
// id, nil when there is none.
func (s *Service) savedDetails(ctx context.Context, tenantID int64, extID string) (*Details, error) {
	row, err := s.q.GetExtension(ctx, db.GetExtensionParams{TenantID: tenantID, ExtID: extID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("look up integration: %w", err)
	}
	return &Details{Name: row.Name, Description: row.Description, Icon: row.Icon}, nil
}

// Preview is what a zip would install as, before it is installed: the
// upload dialog fills its fields with it.
type Preview struct {
	ID      string
	Version string
	Details Details
	// Installed: the organization has this id, so the zip updates it.
	Installed bool
	// Listed: the Store signed the zip for organizations, so the Store's
	// listing names it and details given with an upload are ignored.
	Listed bool
}

// Inspect checks a zip as Install would and says what it would install as,
// without storing anything.
func (s *Service) Inspect(ctx context.Context, tenantID int64, zip []byte) (Preview, error) {
	pkg, trust, err := s.check(ctx, tenantID, zip)
	if err != nil {
		return Preview{}, err
	}
	listing := listingOf(ctx, pkg.Manifest.ID, trust)
	saved, err := s.savedDetails(ctx, tenantID, pkg.Manifest.ID)
	if err != nil {
		return Preview{}, err
	}
	return Preview{
		ID: pkg.Manifest.ID, Version: pkg.Manifest.Version, Installed: saved != nil, Listed: fromStore(trust),
		Details: resolveDetails(Details{}, listing, saved, pkg.Manifest, pkg.Icon),
	}, nil
}

// ErrStoreListed means the integration came from the Store, whose listing
// names it, so its details cannot be changed here.
var ErrStoreListed = errors.New("the Store's listing names this integration")

// SetDetails changes the name, description and logo of an integration the
// tenant uploaded by hand, with no new zip. A nil Icon keeps the saved logo.
func (s *Service) SetDetails(ctx context.Context, tenantID int64, extID string, d Details) (Installed, error) {
	d, err := checkDetails(d)
	if err != nil {
		return Installed{}, err
	}
	if d.Name == "" {
		return Installed{}, &InvalidPackageError{Field: "name", Msg: "Enter a name."}
	}
	row, err := s.q.UpdateExtensionDetails(ctx, db.UpdateExtensionDetailsParams{
		TenantID: tenantID, ExtID: extID, Name: d.Name, Description: d.Description, Icon: d.Icon,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		if _, getErr := s.Get(ctx, tenantID, extID); getErr != nil {
			return Installed{}, getErr
		}
		return Installed{}, ErrStoreListed
	}
	if err != nil {
		return Installed{}, fmt.Errorf("save integration details: %w", err)
	}
	return decode(row)
}

// SaveCatalog writes the names and summaries of the Store catalog onto the
// integrations installed from the Store, in every organization, and onto
// the pre-installed ones, so they show what the Store shows even where the
// catalog is not open.
func SaveCatalog(ctx context.Context, q db.Querier, apps []storeapi.CatalogApp) error {
	if len(apps) == 0 {
		return nil
	}
	ids, names, summaries := make([]string, len(apps)), make([]string, len(apps)), make([]string, len(apps))
	for i, a := range apps {
		d := CatalogDetails(a)
		ids[i], names[i], summaries[i] = a.ID, d.Name, d.Description
	}
	if err := q.SaveCatalogListings(ctx, db.SaveCatalogListingsParams{ExtIds: ids, Names: names, Summaries: summaries}); err != nil {
		return fmt.Errorf("save catalog listings: %w", err)
	}
	if err := q.SaveServerCatalogListings(ctx, db.SaveServerCatalogListingsParams{ExtIds: ids, Names: names, Summaries: summaries}); err != nil {
		return fmt.Errorf("save catalog listings of pre-installed integrations: %w", err)
	}
	return nil
}

// CatalogDetails are the name and description the Store catalog gives app,
// cut to the limits a person's are checked against: the Store's values are
// shown, never refused.
func CatalogDetails(app storeapi.CatalogApp) Details {
	return Details{
		Name:        clip(strings.TrimSpace(app.Name), maxNameLen),
		Description: clip(strings.TrimSpace(app.Summary), maxDescriptionLen),
	}
}

// clip cuts s to at most n characters.
func clip(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}
