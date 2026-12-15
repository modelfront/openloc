// Package tmsearch is the fuzzy TM search index: an Elasticsearch copy of
// translation_memory that finds the candidates of a fuzzy lookup (Stage 1);
// Postgres keeps the rows and the rescoring stays in translationmemory.
//
// The index lives behind one alias (Client.Alias); a rebuild fills a new
// physical index beside it and swaps the alias. Triggers queue every TM change
// in tm_index_outbox and Drainer moves the queue into the index.
package tmsearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/elastic/elastic-transport-go/v8/elastictransport"
	"github.com/elastic/go-elasticsearch/v9/esapi"
)

// Timeouts per call. A search is on a user's or a job's path; a bulk carries
// up to bulkBatch documents.
const (
	searchTimeout = 5 * time.Second
	bulkTimeout   = 30 * time.Second
	healthTimeout = 2 * time.Second
	adminTimeout  = 30 * time.Second
)

// Config is how the server reaches Elasticsearch.
type Config struct {
	URL      string
	Password string // the built-in `elastic` user's; empty sends no credentials
	Alias    string // the alias searches and writes use
}

// Client talks to the index. Safe for concurrent use.
//
// It sends the esapi requests through the bare transport. The package
// github.com/elastic/go-elasticsearch/v9 itself links the typed API, about
// 950 packages, one of which takes 2.8 GB to compile: more than the image
// build machine has (TestServer_DoesNotLinkTheTypedAPI).
type Client struct {
	es       *elastictransport.Client
	alias    string
	shared   *sharedRefresh
	overload *overload
}

// retryStatuses are retried a moment later: an overload or a gateway status.
var retryStatuses = []int{http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout}

// New builds a client. It does not connect: the server starts without
// Elasticsearch, and every call reports an unreachable one on its own.
func New(cfg Config) (*Client, error) {
	if cfg.URL == "" || cfg.Alias == "" {
		return nil, errors.New("tmsearch: URL and alias are required")
	}
	u, err := url.Parse(strings.TrimRight(cfg.URL, "/"))
	if err != nil {
		return nil, fmt.Errorf("tmsearch: URL: %w", err)
	}
	opts := []elastictransport.Option{
		elastictransport.WithURLs(u),
		// Two retries on an overload (429) or a gateway status, none on
		// another client error.
		elastictransport.WithRetryOnStatus(retryStatuses...),
		elastictransport.WithMaxRetries(2),
		elastictransport.WithRetryBackoff(func(attempt int) time.Duration { return time.Duration(attempt) * 100 * time.Millisecond }),
	}
	if cfg.Password != "" {
		opts = append(opts, elastictransport.WithBasicAuth("elastic", cfg.Password))
	}
	es, err := elastictransport.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("tmsearch: client: %w", err)
	}
	return &Client{es: es, alias: cfg.Alias, shared: &sharedRefresh{}, overload: &overload{}}, nil
}

// Alias is the name searches and writes use.
func (c *Client) Alias() string { return c.alias }

// buildingAlias names the physical index a backfill is filling. The drain
// writes to it too, so no change made during a rebuild is lost.
func (c *Client) buildingAlias() string { return c.alias + "-building" }

// ResponseError is an error status from Elasticsearch. It keeps the status and
// the error type only: a reason can echo the query or a document's text.
type ResponseError struct {
	Status int
	Type   string
}

func (e *ResponseError) Error() string {
	if e.Type == "" {
		return fmt.Sprintf("elasticsearch: status %d", e.Status)
	}
	return fmt.Sprintf("elasticsearch: status %d (%s)", e.Status, e.Type)
}

// LogMessage implements logging.LogSafe; Error carries nothing unsafe either.
func (e *ResponseError) LogMessage() string { return e.Error() }

// IsNotFound reports a 404 from Elasticsearch: a missing index or alias.
func IsNotFound(err error) bool {
	var re *ResponseError
	return errors.As(err, &re) && re.Status == http.StatusNotFound
}

// responseError reads an error response's type and discards the rest.
func responseError(res *esapi.Response) error {
	var body struct {
		Error json.RawMessage `json:"error"`
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return &ResponseError{Status: res.StatusCode}
	}
	re := &ResponseError{Status: res.StatusCode}
	if json.Unmarshal(raw, &body) == nil && len(body.Error) > 0 {
		var typed struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(body.Error, &typed) == nil {
			re.Type = typed.Type
		}
	}
	return re
}

// do runs req with its own deadline and decodes a 2xx body into out (nil:
// discard). A non-2xx answer is a *ResponseError.
func (c *Client) do(ctx context.Context, timeout time.Duration, req esapi.Request, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	res, err := req.Do(ctx, c.es)
	if err != nil {
		return fmt.Errorf("elasticsearch: %w", err)
	}
	defer res.Body.Close()
	if res.IsError() {
		return responseError(res)
	}
	if out == nil {
		_, err := io.Copy(io.Discard, res.Body)
		return err
	}
	if err := json.NewDecoder(res.Body).Decode(out); err != nil {
		return fmt.Errorf("elasticsearch: decode response: %w", err)
	}
	return nil
}

// ndjson joins lines into a newline-delimited JSON body (_bulk, _msearch).
func ndjson(lines []any) (*bytes.Buffer, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf) // Encode ends every value with "\n"
	for _, l := range lines {
		if err := enc.Encode(l); err != nil {
			return nil, err
		}
	}
	return &buf, nil
}

// Ping reports the cluster's status ("green", "yellow", "red"), or an error
// when it does not answer within the health timeout.
func (c *Client) Ping(ctx context.Context) (string, error) {
	var out struct {
		Status string `json:"status"`
	}
	if err := c.do(ctx, healthTimeout, esapi.ClusterHealthRequest{}, &out); err != nil {
		return "", err
	}
	return out.Status, nil
}

// Refresh makes every write so far searchable now, instead of within the
// index's refresh interval. Tests and the backfill use it.
func (c *Client) Refresh(ctx context.Context) error {
	return c.do(ctx, adminTimeout, esapi.IndicesRefreshRequest{Index: []string{c.physicalPrefix() + "*"}}, nil)
}
