package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"openloc/internal/ptr"
	"openloc/internal/trialcredit"
	"openloc/pkg/extsdk"
)

// The checks of CheckEngines, as the command prints them.
const (
	CheckIntegrationMissing = "integration missing"
	CheckOptionsRejected    = "options rejected"
	CheckKeyUnreadable      = "key unreadable"
	CheckKeyFailed          = "check_key failed"
	CheckLanguagesFailed    = "languages failed"
	CheckModelsFailed       = "models failed"
)

// OrgIntegrations is the provider line under which every organization's own
// ("ext:") integrations are counted, so no organization's id shows.
const OrgIntegrations = "ext:* (organization integrations)"

// KeyDeletedVendorUnknown is the provider line of AI engine rows whose key
// was deleted before rows recorded their vendor: nothing names an integration
// for them, and the organization adds a key to run them again, so no check
// fails for them.
const KeyDeletedVendorUnknown = "(key deleted, vendor unknown)"

// EngineCheck is what CheckEngines found: counts, and each failed live call
// by ids, never a name or a key.
type EngineCheck struct {
	// Organizations is how many organizations have an engine.
	Organizations int
	MT            []ProviderCheck
	AI            []ProviderCheck
	Failures      []CallFailure
}

// CallFailure is one failed live call: the first engine on the key, the
// function and the error's kind.
type CallFailure struct {
	TenantID int64
	// Engine is "MT engine <id>" or "AI engine <id>".
	Engine   string
	Function string
	// Kind is a fixed word: one of extsdk's error kinds, "vendor_status_<n>",
	// "vendor_unreachable", "integration_error", "store_access_stopped",
	// "needs_newer_openloc", "timeout" or "host_error". Never the error's
	// text, which can quote the vendor.
	Kind string
}

// ProviderCheck counts one provider's engines (MT) or engine rows (AI), and
// with a live check its distinct keys. Failed counts per check; the live
// checks count keys, the others engines.
type ProviderCheck struct {
	Provider string
	Engines  int
	Keys     int
	Failed   map[string]int
}

// OK reports whether no check failed.
func (c EngineCheck) OK() bool {
	for _, p := range slices.Concat(c.MT, c.AI) {
		for _, n := range p.Failed {
			if n > 0 {
				return false
			}
		}
	}
	return true
}

// liveCallTimeout bounds one call of a live check.
const liveCallTimeout = 30 * time.Second

// engineRef is one engine as the check sees it.
type engineRef struct {
	tenantID int64
	// engine names the engine in a failure line.
	engine   string
	provider string
	settings []byte
	// keyID tells keys apart for the live check: a key row, or the engine's
	// own column key.
	keyID     string
	plainKey  *string
	encKey    *string
	encLicKey *string
	baseURL   string
}

// CheckEngines checks, for every organization, that each MT engine and AI
// engine row has its integration installed, that an MT engine's saved
// options pass the integration's manifest, and that its key can be read. A
// built-in provider id needs the pre-installed integration with that id; an
// "ext:" provider the organization's own. live also runs check_key and
// languages (MT) or models (AI) once per key. Read-only.
func (s *Service) CheckEngines(ctx context.Context, live bool) (EngineCheck, error) {
	mtRows, err := s.q.ListMTEnginesForCheck(ctx)
	if err != nil {
		return EngineCheck{}, fmt.Errorf("list MT engines: %w", err)
	}
	aiRows, err := s.q.ListAIEngineRowsForCheck(ctx)
	if err != nil {
		return EngineCheck{}, fmt.Errorf("list AI engine rows: %w", err)
	}
	c := checker{s: s, live: live, resolved: map[string]*Installed{}, keysSeen: map[string]bool{}}
	orgs := map[int64]bool{}
	mt := map[string]*ProviderCheck{}
	for _, r := range mtRows {
		orgs[r.TenantID] = true
		ref := engineRef{tenantID: r.TenantID, engine: fmt.Sprintf("MT engine %d", r.EngineID), provider: r.EngineType, settings: r.Settings}
		if r.TokenID != nil {
			ref.keyID = fmt.Sprintf("token %d", *r.TokenID)
			ref.encKey, ref.encLicKey, ref.baseURL = r.TokenKeyEncrypted, r.TokenLicenseKeyEncrypted, ptr.Deref(r.TokenBaseUrl)
		} else if r.ApiKey != nil || r.ApiUrl != nil {
			ref.keyID = fmt.Sprintf("column %d %s %s %s", r.TenantID, r.EngineType, ptr.Deref(r.ApiKey), ptr.Deref(r.ApiUrl))
			ref.plainKey, ref.baseURL = r.ApiKey, ptr.Deref(r.ApiUrl)
		}
		if err := c.check(ctx, counter(mt, ref.provider), ref, extsdk.CapabilityMT); err != nil {
			return EngineCheck{}, err
		}
	}
	ai := map[string]*ProviderCheck{}
	for _, r := range aiRows {
		orgs[r.TenantID] = true
		// The trial AI credit runs no integration.
		if r.Provider == trialcredit.Provider {
			continue
		}
		if r.Provider == "" {
			counter(ai, KeyDeletedVendorUnknown).Engines++
			continue
		}
		ref := engineRef{tenantID: r.TenantID, engine: fmt.Sprintf("AI engine %d", r.EngineID), provider: r.Provider}
		if r.TokenID != nil {
			ref.keyID = fmt.Sprintf("token %d", *r.TokenID)
			ref.encKey, ref.encLicKey, ref.baseURL = r.TokenKeyEncrypted, r.TokenLicenseKeyEncrypted, ptr.Deref(r.TokenBaseUrl)
		}
		if err := c.check(ctx, counter(ai, ref.provider), ref, extsdk.CapabilityAI); err != nil {
			return EngineCheck{}, err
		}
	}
	return EngineCheck{Organizations: len(orgs), MT: sorted(mt), AI: sorted(ai), Failures: c.failures}, nil
}

func counter(m map[string]*ProviderCheck, provider string) *ProviderCheck {
	label := provider
	if _, ok := IDFromProvider(provider); ok {
		label = OrgIntegrations
	}
	if m[label] == nil {
		m[label] = &ProviderCheck{Provider: label, Failed: map[string]int{}}
	}
	return m[label]
}

func sorted(m map[string]*ProviderCheck) []ProviderCheck {
	out := make([]ProviderCheck, 0, len(m))
	for _, p := range m {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b ProviderCheck) int { return strings.Compare(a.Provider, b.Provider) })
	return out
}

type checker struct {
	s        *Service
	live     bool
	resolved map[string]*Installed
	keysSeen map[string]bool
	failures []CallFailure
}

// resolve finds the integration behind a provider; nil when none is
// installed.
func (c *checker) resolve(ctx context.Context, tenantID int64, provider string) (*Installed, error) {
	cacheKey := provider
	if _, ok := IDFromProvider(provider); ok {
		cacheKey = fmt.Sprintf("%d %s", tenantID, provider)
	}
	if inst, ok := c.resolved[cacheKey]; ok {
		return inst, nil
	}
	var inst *Installed
	if _, ok := IDFromProvider(provider); ok {
		got, err := c.s.GetByProvider(ctx, tenantID, provider)
		if err != nil && !errors.Is(err, ErrNotInstalled) {
			return nil, err
		}
		if err == nil {
			inst = &got
		}
	} else {
		got, err := c.s.GetServerExtension(ctx, provider)
		if err != nil && !errors.Is(err, ErrNotInstalled) {
			return nil, err
		}
		if err == nil {
			i := got.installed()
			inst = &i
		}
	}
	c.resolved[cacheKey] = inst
	return inst, nil
}

func (c *checker) check(ctx context.Context, pc *ProviderCheck, ref engineRef, kind string) error {
	pc.Engines++
	inst, err := c.resolve(ctx, ref.tenantID, ref.provider)
	if err != nil {
		return err
	}
	if inst == nil {
		pc.Failed[CheckIntegrationMissing]++
	} else if kind == extsdk.CapabilityMT && !optionsPass(inst.Manifest, ref.settings) {
		pc.Failed[CheckOptionsRejected]++
	}
	sec, readable, err := c.secrets(ref)
	if err != nil {
		return err
	}
	if !readable {
		pc.Failed[CheckKeyUnreadable]++
		return nil
	}
	if !c.live || inst == nil || ref.keyID == "" || c.keysSeen[ref.keyID] {
		return nil
	}
	c.keysSeen[ref.keyID] = true
	pc.Keys++
	baseURL := c.s.baseURL(*inst, ref.baseURL)
	if !c.invoke(ctx, ref, *inst, extsdk.FuncCheckKey, sec, baseURL, extsdk.CheckKeyRequest{Context: keyContext(*inst, sec, baseURL)}, nil) {
		pc.Failed[CheckKeyFailed]++
	}
	if kind == extsdk.CapabilityMT {
		var out extsdk.LanguagesResponse
		if !c.invoke(ctx, ref, *inst, extsdk.FuncLanguages, sec, baseURL, extsdk.LanguagesRequest{Context: keyContext(*inst, sec, baseURL)}, &out) {
			pc.Failed[CheckLanguagesFailed]++
		}
	} else {
		var out extsdk.ModelsResponse
		if !c.invoke(ctx, ref, *inst, extsdk.FuncModels, sec, baseURL, extsdk.ModelsRequest{Context: keyContext(*inst, sec, baseURL)}, &out) {
			pc.Failed[CheckModelsFailed]++
		}
	}
	return nil
}

// optionsPass checks an MT engine's saved options against the manifest.
func optionsPass(m extsdk.Manifest, settings []byte) bool {
	var values map[string]any
	if len(settings) > 0 {
		if err := json.Unmarshal(settings, &values); err != nil {
			return false
		}
	}
	var defs []extsdk.ParamDef
	if m.MT != nil {
		defs = m.MT.Options
	}
	return CheckParams(defs, values) == nil
}

// secrets reads the engine's key; readable is false when a saved key cannot
// be decrypted. An engine without a key reads as readable and empty.
func (c *checker) secrets(ref engineRef) (Secrets, bool, error) {
	if ref.plainKey != nil {
		return Secrets{Token: *ref.plainKey}.trimmed(), true, nil
	}
	if ref.encKey == nil {
		return Secrets{}, true, nil
	}
	if c.s.enc == nil {
		return Secrets{}, false, ErrNotConfigured
	}
	var sec Secrets
	var err error
	if sec.Token, err = c.s.enc.Decrypt(*ref.encKey); err != nil {
		return Secrets{}, false, nil
	}
	if ref.encLicKey != nil {
		if sec.LicenseKey, err = c.s.enc.Decrypt(*ref.encLicKey); err != nil {
			return Secrets{}, false, nil
		}
	}
	return sec.trimmed(), true, nil
}

// invoke runs one live call and notes a failure; a function the
// integration does not export passes.
func (c *checker) invoke(ctx context.Context, ref engineRef, inst Installed, fn string, sec Secrets, baseURL string, input, out any) bool {
	ctx, cancel := context.WithTimeout(ctx, liveCallTimeout)
	defer cancel()
	call := c.s.call(inst, fn, sec, baseURL, input)
	call.TenantID = ref.tenantID
	err := c.s.rt.Invoke(ctx, call, out)
	if err == nil || errors.Is(err, ErrNoFunction) {
		return true
	}
	c.failures = append(c.failures, CallFailure{TenantID: ref.tenantID, Engine: ref.engine, Function: fn, Kind: failureKind(err)})
	return false
}

// failureKind is the fixed word for a failed call's error.
func failureKind(err error) string {
	var callErr *CallError
	var stopped *StoreAccessError
	var level *LevelError
	switch {
	case errors.As(err, &stopped):
		return "store_access_stopped"
	case errors.As(err, &level):
		return "needs_newer_openloc"
	case errors.As(err, &callErr):
		switch {
		case callErr.Kind != "":
			return callErr.Kind
		case callErr.VendorUnreachable:
			return "vendor_unreachable"
		case callErr.VendorStatus != 0:
			return fmt.Sprintf("vendor_status_%d", callErr.VendorStatus)
		}
		return "integration_error"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	}
	return "host_error"
}
