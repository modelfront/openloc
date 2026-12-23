package extension

import (
	"context"
	"errors"
	"fmt"

	"openloc/pkg/extsdk"
)

// ErrNotConnector means the extension does not have the cms_connector
// capability.
var ErrNotConnector = errors.New("integration is not a content connector")

// Connector is one cms_connector extension bound to one connection: its
// secrets, endpoint and config values.
type Connector struct {
	svc        *Service
	inst       Installed
	secrets    Secrets
	baseURL    string
	sourceLang string
	config     map[string]string
	tokens     TokenSource
}

// ConnectorParams are a connection's values for a call. Secrets are the
// decrypted access token and license key; they reach the host's
// http_request only, never the module.
type ConnectorParams struct {
	ExtID      string
	Secrets    Secrets
	BaseURL    string // "" = the manifest default
	SourceLang string
	Config     map[string]string
	// Tokens is set on a connection made by signing in: it gives the access
	// token, and Secrets.Token stays empty.
	Tokens TokenSource
}

// Connector resolves a tenant's installed connector for one connection.
func (s *Service) Connector(ctx context.Context, tenantID int64, p ConnectorParams) (*Connector, error) {
	inst, err := s.Get(ctx, tenantID, p.ExtID)
	if err != nil {
		return nil, err
	}
	if !IsConnector(inst.Manifest) {
		return nil, fmt.Errorf("integration %s: %w", p.ExtID, ErrNotConnector)
	}
	return &Connector{
		svc: s, inst: inst, secrets: p.Secrets.trimmed(), baseURL: s.baseURL(inst, p.BaseURL),
		sourceLang: p.SourceLang, config: p.Config, tokens: p.Tokens,
	}, nil
}

// Name is the connector's display name.
func (c *Connector) Name() string { return c.inst.Name() }

func (c *Connector) context(targetLang string) extsdk.Context {
	cc := callContext(c.sourceLang, targetLang, c.baseURL)
	cc.Config = c.config
	return cc
}

func (c *Connector) invoke(ctx context.Context, fn string, in, out any) error {
	call := c.svc.call(c.inst, fn, c.secrets, c.baseURL, in)
	if c.tokens != nil {
		call.Tokens = c.tokens
	} else if a := c.inst.Manifest.Auth; a != nil {
		call.ClientID = c.config[a.ClientIDField]
	}
	return c.svc.rt.Invoke(ctx, call, out)
}

// CheckKey runs check_key with the connection's config, so a connector can
// check both the token and its access to the configured place. A connector
// without check_key accepts any token.
func (c *Connector) CheckKey(ctx context.Context) error {
	err := c.invoke(ctx, extsdk.FuncCheckKey, extsdk.CheckKeyRequest{Context: c.context("")}, nil)
	if errors.Is(err, ErrNoFunction) {
		return nil
	}
	return err
}

// ListItems returns one page of items; pass back NextCursor for the next.
func (c *Connector) ListItems(ctx context.Context, cursor string) (extsdk.ListItemsResponse, error) {
	var out extsdk.ListItemsResponse
	err := c.invoke(ctx, extsdk.FuncListItems, extsdk.ListItemsRequest{Context: c.context(""), Cursor: cursor}, &out)
	return out, err
}

// FetchItem returns one item's content at a version.
func (c *Connector) FetchItem(ctx context.Context, id, version string) (extsdk.FetchItemResponse, error) {
	var out extsdk.FetchItemResponse
	err := c.invoke(ctx, extsdk.FuncFetchItem, extsdk.FetchItemRequest{Context: c.context(""), ID: id, Version: version}, &out)
	return out, err
}

// PushTranslations sends one language's translated files.
func (c *Connector) PushTranslations(ctx context.Context, targetLang string, meta extsdk.PushMeta, files []extsdk.TargetFile) (extsdk.PushTranslationsResponse, error) {
	var out extsdk.PushTranslationsResponse
	err := c.invoke(ctx, extsdk.FuncPushTranslations, extsdk.PushTranslationsRequest{
		Context: c.context(targetLang), Meta: meta, Files: files,
	}, &out)
	return out, err
}
