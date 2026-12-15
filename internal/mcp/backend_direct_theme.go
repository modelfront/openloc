package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"openloc/internal/appearance"
	db "openloc/internal/database/sqlcgen"
)

// Theme tools.
//
// USER-scoped, unlike every other tool in this package. user_appearance is
// keyed by user_id by design so a palette follows the person across
// orgs. The id comes from the token's claims via scope(), never from the
// payload, so a caller can only read and write their own theme — there is no
// parameter to tamper with and nothing to cross-tenant leak.
//
// Validation is appearance.ValidateCustomPalettes, the same function the REST
// handler calls. Duplicating those rules here would let the two paths drift on
// exactly the thing (hex format, anchor completeness) that makes a palette
// renderable.

// storedAppearance is the caller's appearance row. The tools change light,
// dark and customs; the event theme settings (event, eventAuto, eventAutoOff)
// are carried through every save unchanged.
type storedAppearance struct {
	light, dark, event string
	eventAuto          bool
	eventAutoOff       string
	customs            []appearance.Palette
}

// loadAppearance reads the caller's row, falling back to built-in defaults when
// they have none yet — a brand-new user has no row, which is not an error.
func (b *directBackend) loadAppearance(ctx context.Context, userID int64) (storedAppearance, error) {
	a, err := b.q.GetUserAppearance(ctx, userID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		// A write tool saves the whole row back: defaults from a failed read
		// would overwrite the palettes and event theme settings.
		return storedAppearance{}, fmt.Errorf("load appearance: %w", err)
	}
	if err != nil {
		return storedAppearance{
			light: appearance.DefaultLightPalette, dark: appearance.DefaultDarkPalette,
			eventAuto: true, customs: []appearance.Palette{},
		}, nil
	}
	customs := []appearance.Palette{}
	if len(a.CustomPalettes) > 0 {
		if err := json.Unmarshal(a.CustomPalettes, &customs); err != nil {
			return storedAppearance{}, fmt.Errorf("decode custom palettes: %w", err)
		}
	}
	return storedAppearance{
		light: a.LightPalette, dark: a.DarkPalette, event: a.EventPalette,
		eventAuto: a.EventAuto, eventAutoOff: a.EventAutoOff, customs: customs,
	}, nil
}

// saveAppearance validates and persists the whole appearance row.
func (b *directBackend) saveAppearance(ctx context.Context, userID int64, st storedAppearance) (AppearanceResult, error) {
	light, dark, customs := st.light, st.dark, st.customs
	if err := appearance.ValidateCustomPalettes(customs); err != nil {
		return AppearanceResult{}, invalidf("%s", err.Error())
	}
	// An active id that resolves to nothing would leave the UI silently falling
	// back to the mode default. Better to fail model-visibly than to "succeed"
	// into a theme the user never sees.
	if err := assertResolvable(light, "light", customs); err != nil {
		return AppearanceResult{}, err
	}
	if err := assertResolvable(dark, "dark", customs); err != nil {
		return AppearanceResult{}, err
	}

	raw, err := json.Marshal(customs)
	if err != nil {
		return AppearanceResult{}, fmt.Errorf("encode custom palettes: %w", err)
	}
	saved, err := b.q.UpsertUserAppearance(ctx, db.UpsertUserAppearanceParams{
		UserID:         userID,
		LightPalette:   light,
		DarkPalette:    dark,
		EventPalette:   st.event,
		EventAuto:      &st.eventAuto,
		EventAutoOff:   st.eventAutoOff,
		CustomPalettes: raw,
	})
	if err != nil {
		return AppearanceResult{}, fmt.Errorf("save appearance: %w", err)
	}
	return buildAppearanceResult(storedAppearance{
		light: saved.LightPalette, dark: saved.DarkPalette, event: saved.EventPalette,
		eventAuto: saved.EventAuto, eventAutoOff: saved.EventAutoOff, customs: customs,
	}), nil
}

// assertResolvable checks an active palette id exists for that mode, as either
// a built-in or one of the caller's customs, and is not an event theme.
func assertResolvable(id, mode string, customs []appearance.Palette) error {
	if err := appearance.ValidateModePalette(id, mode, customs); err != nil {
		return invalidf("%s", err.Error())
	}
	return nil
}

func toView(p appearance.Palette, builtin bool) PaletteView {
	return PaletteView{
		ID: p.ID, Name: p.Name, Mode: p.Mode, Builtin: builtin, Event: p.Event, Anchors: p.Anchors,
	}
}

func buildAppearanceResult(st storedAppearance) AppearanceResult {
	customs := st.customs
	res := AppearanceResult{
		LightPalette:    st.light,
		DarkPalette:     st.dark,
		EventPalette:    st.event,
		CustomPalettes:  make([]PaletteView, 0, len(customs)),
		BuiltinPalettes: make([]PaletteView, 0, len(appearance.BuiltinPalettes)),
	}
	for _, c := range customs {
		res.CustomPalettes = append(res.CustomPalettes, toView(c, false))
	}
	for _, p := range appearance.BuiltinPalettes {
		res.BuiltinPalettes = append(res.BuiltinPalettes, toView(p, true))
	}
	return res
}

// toAnchors converts the tool's named-field input to the persisted map. The
// named fields exist so the schema tells a model what each colour paints;
// storage stays a map because that is the JSONB shape and what the validator
// checks for completeness.
func (a ThemeAnchors) toAnchors() map[string]string {
	return map[string]string{
		"bg": a.Bg, "surface": a.Surface, "elevated": a.Elevated, "border": a.Border,
		"text": a.Text, "muted": a.Muted, "accent": a.Accent,
	}
}

func (b *directBackend) GetAppearance(ctx context.Context, _ GetAppearanceIn) (AppearanceResult, error) {
	_, userID := scope(ctx)
	st, err := b.loadAppearance(ctx, userID)
	if err != nil {
		return AppearanceResult{}, err
	}
	return buildAppearanceResult(st), nil
}

func (b *directBackend) UpsertCustomPalette(ctx context.Context, in UpsertCustomPaletteIn) (AppearanceResult, error) {
	_, userID := scope(ctx)
	st, err := b.loadAppearance(ctx, userID)
	if err != nil {
		return AppearanceResult{}, err
	}

	next := appearance.Palette{
		ID: in.ID, Name: in.Name, Mode: in.Mode, Anchors: in.Anchors.toAnchors(),
	}
	// Validate the single palette before touching the set, so the error names
	// the palette the caller sent rather than something already stored.
	if err := appearance.ValidatePalette(&next); err != nil {
		return AppearanceResult{}, invalidf("%s", err.Error())
	}

	replaced := false
	for i := range st.customs {
		if st.customs[i].ID == next.ID {
			// Wholesale replace, not merge: a partial update would leave the
			// caller unsure which roles it had actually changed.
			st.customs[i] = next
			replaced = true
			break
		}
	}
	if !replaced {
		st.customs = append(st.customs, next)
	}

	if in.Activate {
		if next.Mode == "dark" {
			st.dark = next.ID
		} else {
			st.light = next.ID
		}
	}
	return b.saveAppearance(ctx, userID, st)
}

func (b *directBackend) SetActivePalette(ctx context.Context, in SetActivePaletteIn) (AppearanceResult, error) {
	_, userID := scope(ctx)
	st, err := b.loadAppearance(ctx, userID)
	if err != nil {
		return AppearanceResult{}, err
	}
	if in.LightPalette == "" && in.DarkPalette == "" {
		return AppearanceResult{}, invalidf("give light_palette, dark_palette, or both")
	}
	if in.LightPalette != "" {
		st.light = in.LightPalette
	}
	if in.DarkPalette != "" {
		st.dark = in.DarkPalette
	}
	return b.saveAppearance(ctx, userID, st)
}

// paletteDeletion loads the caller's appearance and splits off the palette
// to delete. Shared by the preview and the delete so they refuse the same ids.
func (b *directBackend) paletteDeletion(ctx context.Context, id string) (
	st storedAppearance, doomed appearance.Palette, err error,
) {
	_, userID := scope(ctx)
	st, err = b.loadAppearance(ctx, userID)
	if err != nil {
		return storedAppearance{}, appearance.Palette{}, err
	}
	if _, isBuiltin := appearance.BuiltinByID(id); isBuiltin {
		return storedAppearance{}, appearance.Palette{}, invalidf("%q is a built-in palette and cannot be deleted", id)
	}
	kept := make([]appearance.Palette, 0, len(st.customs))
	found := false
	for _, c := range st.customs {
		if c.ID == id {
			doomed, found = c, true
			continue
		}
		kept = append(kept, c)
	}
	if !found {
		// Not errNotFound: this is the caller's own data, so naming the missing
		// id leaks nothing and is far more useful than a bare "not found".
		return storedAppearance{}, appearance.Palette{}, invalidf("no custom palette %q", id)
	}
	st.customs = kept
	return st, doomed, nil
}

func (b *directBackend) PreviewDeleteCustomPalette(ctx context.Context, in DeleteCustomPaletteIn) (Preview, error) {
	st, doomed, err := b.paletteDeletion(ctx, in.ID)
	if err != nil {
		return Preview{}, err
	}
	p := Preview{Summary: fmt.Sprintf("Delete your custom palette %q. The colours cannot be recovered.", doomed.Name)}
	if st.light == in.ID || st.dark == in.ID {
		p.Effects = append(p.Effects, "It is your active palette; the default palette takes its place.")
	}
	return p, nil
}

func (b *directBackend) DeleteCustomPalette(ctx context.Context, in DeleteCustomPaletteIn) (AppearanceResult, error) {
	_, userID := scope(ctx)
	st, _, err := b.paletteDeletion(ctx, in.ID)
	if err != nil {
		return AppearanceResult{}, err
	}

	// Deleting the palette that is currently live would leave the row pointing
	// at an id that no longer exists. Fall back to the mode's default so the
	// user always has a valid theme.
	if st.light == in.ID {
		st.light = appearance.DefaultLightPalette
	}
	if st.dark == in.ID {
		st.dark = appearance.DefaultDarkPalette
	}
	return b.saveAppearance(ctx, userID, st)
}
