package testutil

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// ElasticsearchImage is the image every stack runs, such as docker-compose.yml
// and deploy/docker-compose.yml.
const ElasticsearchImage = "docker.elastic.co/elasticsearch/elasticsearch:9.5.5@sha256:13b4a40bb095774f5fda635e45fd5677cc6a26565e42b24997b0c72b88e75984"

// esPassword is the test container's `elastic` password.
const esPassword = "openloc-test"

var (
	esOnce sync.Once
	esURL  string
	esErr  error
	esSeq  atomic.Int64
)

// ES is a test's Elasticsearch: the shared container and an alias of the
// test's own, so tests never see each other's documents.
type ES struct {
	URL      string
	Password string
	Alias    string
}

func startES() {
	ctx := context.Background()
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        ElasticsearchImage,
			ExposedPorts: []string{"9200/tcp"},
			Env: map[string]string{
				"discovery.type":                                    "single-node",
				"xpack.security.enabled":                            "true",
				"xpack.security.http.ssl.enabled":                   "false",
				"xpack.ml.enabled":                                  "false",
				"cluster.routing.allocation.disk.threshold_enabled": "false",
				"ELASTIC_PASSWORD":                                  esPassword,
				"ES_JAVA_OPTS":                                      "-Xms512m -Xmx512m",
			},
			WaitingFor: wait.ForHTTP("/_cluster/health?wait_for_status=yellow&timeout=1s").
				WithPort("9200/tcp").
				WithBasicAuth("elastic", esPassword).
				WithStartupTimeout(3 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		esErr = fmt.Errorf("start elasticsearch container: %w", err)
		return
	}
	endpoint, err := c.PortEndpoint(ctx, "9200/tcp", "http")
	if err != nil {
		esErr = fmt.Errorf("elasticsearch endpoint: %w", err)
		return
	}
	esURL = endpoint
}

// SetupTestES gives the test an alias of its own on a shared Elasticsearch;
// the cleanup deletes the alias's indices. With TEST_ELASTICSEARCH_URL set
// (and TEST_ELASTICSEARCH_PASSWORD), every test process shares that one
// instance, as scripts/test-all.sh and CI do: a container per package would
// put a 512 MB heap per test process on Docker. Otherwise the process starts
// its own container on first use. Skipped under -short, like SetupTestDB.
func SetupTestES(t testing.TB) ES {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping integration test (use -short to skip)")
	}
	url, password := os.Getenv("TEST_ELASTICSEARCH_URL"), os.Getenv("TEST_ELASTICSEARCH_PASSWORD")
	if url == "" {
		esOnce.Do(startES)
		if esErr != nil {
			t.Fatalf("elasticsearch testcontainer: %v", esErr)
		}
		url, password = esURL, esPassword
	}
	alias := fmt.Sprintf("test-tm-%d-%d-%d", os.Getpid(), time.Now().UnixNano()%1_000_000, esSeq.Add(1))
	es := ES{URL: url, Password: password, Alias: alias}
	t.Cleanup(func() {
		if err := es.deleteIndices(alias + "-v*"); err != nil {
			t.Errorf("delete test indices of %s: %v", alias, err)
		}
	})
	return es
}

// deleteIndices drops the indices matching pattern. Deletes need exact
// names (action.destructive_requires_name), so it lists them first.
func (e ES) deleteIndices(pattern string) error {
	res, err := e.call(http.MethodGet, "/_cat/indices/"+pattern+"?h=index&format=json&expand_wildcards=all")
	if err != nil {
		return err
	}
	var rows []struct {
		Index string `json:"index"`
	}
	if err := json.Unmarshal(res, &rows); err != nil {
		return err
	}
	if len(rows) == 0 {
		return nil
	}
	names := make([]string, len(rows))
	for i, r := range rows {
		names[i] = r.Index
	}
	_, err = e.call(http.MethodDelete, "/"+strings.Join(names, ","))
	return err
}

// call runs one request as the `elastic` user and returns the body of a 2xx
// answer.
func (e ES) call(method, path string) ([]byte, error) {
	req, err := http.NewRequest(method, e.URL+path, nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth("elastic", e.Password)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 300 {
		return nil, fmt.Errorf("%s %s: status %d: %s", method, path, res.StatusCode, strings.TrimSpace(string(body)))
	}
	return body, nil
}
