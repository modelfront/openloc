package extension

import (
	"context"
	"errors"
	"fmt"

	"openloc/internal/llmdebug"
	"openloc/pkg/extsdk"
)

// EngineKey is what a call of an engine integration needs of a saved key.
type EngineKey struct {
	Token   string
	BaseURL string
	// KeyHint is the key's last 4 characters as stored; only a pre-installed
	// integration gets it.
	KeyHint string
}

// Engine returns the integration behind an engine's provider: the
// pre-installed one with that id, or for "ext:<id>" the organization's own.
// preinstalled says which.
func (s *Service) Engine(ctx context.Context, tenantID int64, provider string) (inst Installed, preinstalled bool, err error) {
	if _, ok := IDFromProvider(provider); ok {
		inst, err = s.GetByProvider(ctx, tenantID, provider)
		return inst, false, err
	}
	si, err := s.GetServerExtension(ctx, provider)
	if errors.Is(err, ErrNotInstalled) {
		return Installed{}, false, fmt.Errorf("the %s integration is not installed on this server (run `server migrate`): %w", provider, err)
	}
	if err != nil {
		return Installed{}, false, err
	}
	return si.installed(), true, nil
}

// engineCall resolves provider and builds the call of fn on it with key.
func (s *Service) engineCall(ctx context.Context, tenantID int64, provider, capability, fn string, key EngineKey) (Call, extsdk.Context, error) {
	inst, preinstalled, err := s.Engine(ctx, tenantID, provider)
	if err != nil {
		return Call{}, extsdk.Context{}, err
	}
	if !HasCapability(inst.Manifest, capability) {
		return Call{}, extsdk.Context{}, fmt.Errorf("integration %s is no %s", inst.Row.ExtID, capability)
	}
	baseURL := s.baseURL(inst, key.BaseURL)
	cctx := callContext("", "", baseURL)
	if preinstalled {
		cctx.KeyHint = key.KeyHint
	}
	c := s.call(inst, fn, Secrets{Token: key.Token}.trimmed(), baseURL, nil)
	c.TenantID = tenantID
	return c, cctx, nil
}

// Complete runs one complete exchange of provider's AI engine for tenantID.
// in.Context is filled here. log is the caller's part of the LLM log entry.
func (s *Service) Complete(ctx context.Context, tenantID int64, provider string, key EngineKey, in extsdk.CompleteRequest, log llmdebug.Entry) (extsdk.CompleteResponse, error) {
	var out extsdk.CompleteResponse
	c, cctx, err := s.engineCall(ctx, tenantID, provider, extsdk.CapabilityAI, extsdk.FuncComplete, key)
	if err != nil {
		return out, err
	}
	in.Context = cctx
	c.Input, c.Log = in, log
	err = s.rt.Exchange(ctx, c, &out)
	return out, err
}

// Models lists the models provider's AI engine offers with key.
// deployments are the models the admin declared on the key's connection.
func (s *Service) Models(ctx context.Context, tenantID int64, provider string, key EngineKey, deployments []extsdk.Deployment) ([]extsdk.Model, error) {
	c, cctx, err := s.engineCall(ctx, tenantID, provider, extsdk.CapabilityAI, extsdk.FuncModels, key)
	if err != nil {
		return nil, err
	}
	c.Input = extsdk.ModelsRequest{Context: cctx, Deployments: deployments}
	var out extsdk.ModelsResponse
	if err := s.rt.Invoke(ctx, c, &out); err != nil {
		return nil, err
	}
	return out.Models, nil
}

// CheckSettings asks provider's AI engine whether model takes settings
// together; it returns the reason they are refused, "" when they pass or the
// integration checks nothing.
func (s *Service) CheckSettings(ctx context.Context, tenantID int64, provider, model, baseModel string, settings map[string]any) (string, error) {
	c, _, err := s.engineCall(ctx, tenantID, provider, extsdk.CapabilityAI, extsdk.FuncCheckSettings, EngineKey{})
	if err != nil {
		return "", err
	}
	c.Input = extsdk.CheckSettingsRequest{Model: model, BaseModel: baseModel, ModelSettings: settings}
	var out extsdk.CheckSettingsResponse
	if err := s.rt.Invoke(ctx, c, &out); err != nil {
		if errors.Is(err, ErrNoFunction) {
			return "", nil
		}
		return "", err
	}
	return out.Message, nil
}

// CheckEngineKey runs check_key of provider's engine integration with a key
// that is not saved yet. An integration without check_key accepts any key.
func (s *Service) CheckEngineKey(ctx context.Context, tenantID int64, provider string, key EngineKey) error {
	c, cctx, err := s.engineCall(ctx, tenantID, provider, extsdk.CapabilityAI, extsdk.FuncCheckKey, key)
	if err != nil {
		return err
	}
	c.Input = extsdk.CheckKeyRequest{Context: cctx}
	err = s.rt.Invoke(ctx, c, nil)
	if errors.Is(err, ErrNoFunction) {
		return nil
	}
	return err
}

// IsOwnLanguageModel reports whether provider is an organization's own
// integration that tenantID has installed with the ai_engine capability: a
// language model OpenLoc writes the prompts for, like a pre-installed one.
// A provider that is no "ext:" one answers false; a failed lookup answers its
// error, ErrNotInstalled when the organization has no such integration.
func (s *Service) IsOwnLanguageModel(ctx context.Context, tenantID int64, provider string) (bool, error) {
	if _, ok := IDFromProvider(provider); !ok {
		return false, nil
	}
	inst, err := s.GetByProvider(ctx, tenantID, provider)
	if err != nil {
		return false, err
	}
	return HasCapability(inst.Manifest, extsdk.CapabilityAI), nil
}
