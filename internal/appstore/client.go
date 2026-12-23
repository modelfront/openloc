// Package appstore connects this server to the Store: the connect
// hand-off, the stored credentials and the daily report that renews the
// instance key. Nothing here stops an installed extension: the store, not
// this server, decides what a key allows.
package appstore

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"openloc/pkg/storeapi"
)

// StoreError is the store's refusal, with a message safe to show. Access is
// set when the refusal is about the state of the connection.
type StoreError struct {
	Status  int
	Code    string
	Message string
	Access  *storeapi.Access
}

func (e *StoreError) Error() string { return fmt.Sprintf("the Store: %s (%d)", e.Message, e.Status) }

// LogMessage keeps the store's message, which never carries customer data.
func (e *StoreError) LogMessage() string { return e.Error() }

// Client calls the store's instance API.
type Client struct {
	baseURL string
	http    *http.Client
	// heartbeat sends the report, up to MaxReportBytes, which needs longer
	// than the other calls on a slow line.
	heartbeat *http.Client
}

// NewClient returns a client for the store at baseURL.
func NewClient(baseURL string) *Client {
	return &Client{baseURL: baseURL, http: &http.Client{Timeout: 20 * time.Second},
		heartbeat: &http.Client{Timeout: 2 * time.Minute}}
}

// Exchange swaps a connect code for the instance credentials.
func (c *Client) Exchange(ctx context.Context, req storeapi.ExchangeRequest) (storeapi.Credentials, error) {
	var out storeapi.Credentials
	return out, c.post(ctx, c.http, storeapi.PathExchange, req, &out)
}

// Heartbeat sends the daily report and returns the renewed key.
func (c *Client) Heartbeat(ctx context.Context, req storeapi.HeartbeatRequest) (storeapi.HeartbeatResponse, error) {
	var out storeapi.HeartbeatResponse
	return out, c.post(ctx, c.heartbeat, storeapi.PathHeartbeat, req, &out)
}

// Disconnect tells the store that this server disconnects: its
// credentials stop working there, and its server host is free.
func (c *Client) Disconnect(ctx context.Context, req storeapi.DisconnectRequest) error {
	return c.post(ctx, c.http, storeapi.PathDisconnect, req, nil)
}

// OrganizationsDeleted tells the store which organizations it has a record
// of are deleted on this server.
func (c *Client) OrganizationsDeleted(ctx context.Context, req storeapi.OrganizationsDeletedRequest) error {
	return c.post(ctx, c.http, storeapi.PathOrganizationsDeleted, req, nil)
}

// Signup asks for the trial of an organization that signs up on a server we
// host and share.
func (c *Client) Signup(ctx context.Context, req storeapi.SignupRequest) (storeapi.OrganizationAccess, error) {
	var out storeapi.OrganizationAccess
	return out, c.post(ctx, c.http, storeapi.PathSignup, req, &out)
}

// FindOrganization asks which other servers we share have an organization of
// an email domain.
func (c *Client) FindOrganization(ctx context.Context, req storeapi.FindOrganizationRequest) (storeapi.FindOrganizationResponse, error) {
	var out storeapi.FindOrganizationResponse
	return out, c.post(ctx, c.http, storeapi.PathFindOrganization, req, &out)
}

// Catalog lists the published integrations; key is the instance key.
func (c *Client) Catalog(ctx context.Context, key string) (storeapi.Catalog, error) {
	var out storeapi.Catalog
	data, err := c.get(ctx, storeapi.PathCatalog, key, maxResponse)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("the Store %s: %w", storeapi.PathCatalog, err)
	}
	return out, nil
}

// Download returns the signed zip of one approved version, at most limit
// bytes; a longer body is an error.
func (c *Client) Download(ctx context.Context, key, appID, version string, limit int64) ([]byte, error) {
	return c.zip(ctx, storeapi.DownloadPath(appID, version), key, limit)
}

// DownloadPreinstalled is Download for a version with the pre-installed
// mark, which needs no key.
func (c *Client) DownloadPreinstalled(ctx context.Context, id, version string, limit int64) ([]byte, error) {
	return c.zip(ctx, storeapi.PreinstalledDownloadPath(id, version), "", limit)
}

func (c *Client) zip(ctx context.Context, path, key string, limit int64) ([]byte, error) {
	data, err := c.get(ctx, path, key, limit+1)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("the Store %s: the zip is larger than %d bytes", path, limit)
	}
	return data, nil
}

// maxResponse caps what the store may send back as JSON.
const maxResponse = 1 << 20

// post sends in as JSON and decodes the answer into out; a nil out reads no
// answer.
func (c *Client) post(ctx context.Context, hc *http.Client, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	data, err := c.do(hc, req, path, maxResponse)
	if err != nil || out == nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("the Store %s: %w", path, err)
	}
	return nil
}

func (c *Client) get(ctx context.Context, path, key string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return c.do(c.http, req, path, limit)
}

// do sends req and returns at most limit bytes of a 2xx body. A non-2xx
// answer is a *StoreError.
func (c *Client) do(hc *http.Client, req *http.Request, path string, limit int64) ([]byte, error) {
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the Store %s: %w", path, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		limit = maxResponse
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, fmt.Errorf("the Store %s: read: %w", path, err)
	}
	if resp.StatusCode/100 != 2 {
		var body storeapi.Error
		if err := json.Unmarshal(data, &body); err != nil {
			body = storeapi.Error{}
		}
		if body.Message == "" {
			body = storeapi.Error{Code: "unexpected", Message: fmt.Sprintf("The Store answered %d.", resp.StatusCode), Access: body.Access}
		}
		return nil, &StoreError{Status: resp.StatusCode, Code: body.Code, Message: body.Message, Access: body.Access}
	}
	return data, nil
}

// HealthPath is the store's health check; it answers 2xx once the store runs.
const HealthPath = "/healthz"

// healthTimeout bounds the check that runs while an admin waits on Connect.
const healthTimeout = 5 * time.Second

// Health returns nil when the store answers its health check, else why not.
func (c *Client) Health(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+HealthPath, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("the Store %s: %w", HealthPath, err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("the Store %s: status %d", HealthPath, resp.StatusCode)
	}
	return nil
}
