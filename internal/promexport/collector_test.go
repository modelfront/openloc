package promexport_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/prometheus/client_golang/prometheus"

	"openloc/internal/logging"
	"openloc/internal/promexport"
	"openloc/internal/testutil"
)

type fakeJobs struct {
	n   int64
	err error
}

func (f fakeJobs) CountStuckJobs(context.Context) (int64, error) { return f.n, f.err }

type fakeQueues struct {
	infos     map[string]*asynq.QueueInfo
	listErr   error
	infoErrOn string
}

func (f fakeQueues) Queues() ([]string, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	names := make([]string, 0, len(f.infos))
	for name := range f.infos {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

func (f fakeQueues) GetQueueInfo(queue string) (*asynq.QueueInfo, error) {
	if queue == f.infoErrOn {
		return nil, errors.New("redis: i/o timeout")
	}
	return f.infos[queue], nil
}

func ok(context.Context) error { return nil }

// collect gathers c through a pedantic registry, which also checks that what
// Collect sends matches what Describe promised, and returns every sample as
// `name{label="value",...}` → value.
func collect(t *testing.T, c prometheus.Collector) map[string]float64 {
	t.Helper()
	reg := prometheus.NewPedanticRegistry()
	if err := reg.Register(c); err != nil {
		t.Fatalf("register: %v", err)
	}
	families, err := reg.Gather()
	if err != nil {
		t.Fatalf("gather: %v", err)
	}
	out := map[string]float64{}
	for _, fam := range families {
		for _, m := range fam.GetMetric() {
			var labels []string
			for _, l := range m.GetLabel() {
				labels = append(labels, fmt.Sprintf("%s=%q", l.GetName(), l.GetValue()))
			}
			key := fam.GetName()
			if len(labels) > 0 {
				key += "{" + strings.Join(labels, ",") + "}"
			}
			out[key] = m.GetGauge().GetValue()
		}
	}
	return out
}

func expect(t *testing.T, got map[string]float64, want map[string]float64) {
	t.Helper()
	for key, v := range want {
		g, ok := got[key]
		if !ok {
			t.Errorf("missing sample %s (got %v)", key, got)
			continue
		}
		if g != v {
			t.Errorf("%s = %v, want %v", key, g, v)
		}
	}
}

func absent(t *testing.T, got map[string]float64, prefix string) {
	t.Helper()
	for key := range got {
		if strings.HasPrefix(key, prefix) {
			t.Errorf("sample %s present, want none named %s", key, prefix)
		}
	}
}

func TestStateCollectorReportsEveryNumber(t *testing.T) {
	c := promexport.NewStateCollector(promexport.StateConfig{
		Jobs: fakeJobs{n: 2},
		Queues: fakeQueues{infos: map[string]*asynq.QueueInfo{
			"openloc":      {Pending: 4, Active: 1, Scheduled: 2, Retry: 3, Archived: 5},
			"openloc-long": {Pending: 0, Archived: 0},
		}},
		Probes: []promexport.Probe{
			{Name: "postgres", Check: ok},
			{Name: "redis", Check: func(context.Context) error { return errors.New("connection refused") }},
		},
	})
	got := collect(t, c)
	expect(t, got, map[string]float64{
		"openloc_jobs_stuck": 2,
		`openloc_asynq_queue_size{queue="openloc",state="pending"}`:      4,
		`openloc_asynq_queue_size{queue="openloc",state="active"}`:       1,
		`openloc_asynq_queue_size{queue="openloc",state="scheduled"}`:    2,
		`openloc_asynq_queue_size{queue="openloc",state="retry"}`:        3,
		`openloc_asynq_queue_size{queue="openloc-long",state="pending"}`: 0,
		`openloc_asynq_dead_tasks{queue="openloc"}`:                      5,
		`openloc_asynq_dead_tasks{queue="openloc-long"}`:                 0,
		`openloc_dependency_up{dependency="postgres"}`:                   1,
		`openloc_dependency_up{dependency="redis"}`:                      0,
		`openloc_collector_up{collector="jobs_stuck"}`:                   1,
		`openloc_collector_up{collector="asynq_queues"}`:                 1,
	})
}

// A number that cannot be read is left out rather than reported as 0, which
// would read as "nothing stuck", and its collector_up turns 0 so an alert can
// say the monitoring itself is blind.
func TestStateCollectorMarksAnUnreadableNumber(t *testing.T) {
	c := promexport.NewStateCollector(promexport.StateConfig{
		Jobs:   fakeJobs{err: errors.New("canceling statement due to statement timeout")},
		Queues: fakeQueues{listErr: errors.New("redis: connection refused")},
	})
	got := collect(t, c)
	absent(t, got, "openloc_jobs_stuck")
	absent(t, got, "openloc_asynq_queue_size")
	absent(t, got, "openloc_asynq_dead_tasks")
	expect(t, got, map[string]float64{
		`openloc_collector_up{collector="jobs_stuck"}`:   0,
		`openloc_collector_up{collector="asynq_queues"}`: 0,
	})
}

// One queue that fails to read still lets the others through; the read as a
// whole counts as failed.
func TestStateCollectorReportsTheQueuesItCouldRead(t *testing.T) {
	c := promexport.NewStateCollector(promexport.StateConfig{
		Jobs: fakeJobs{},
		Queues: fakeQueues{
			infos:     map[string]*asynq.QueueInfo{"a": {Pending: 1}, "b": {Pending: 9}},
			infoErrOn: "b",
		},
	})
	got := collect(t, c)
	expect(t, got, map[string]float64{
		`openloc_asynq_queue_size{queue="a",state="pending"}`: 1,
		`openloc_collector_up{collector="asynq_queues"}`:      0,
	})
	absent(t, got, `openloc_asynq_queue_size{queue="b"`)
}

type hangingJobs struct{ release <-chan struct{} }

func (h hangingJobs) CountStuckJobs(context.Context) (int64, error) { <-h.release; return 0, nil }

type hangingQueues struct{ release <-chan struct{} }

func (h hangingQueues) Queues() ([]string, error) { <-h.release; return nil, nil }

func (h hangingQueues) GetQueueInfo(string) (*asynq.QueueInfo, error) { <-h.release; return nil, nil }

// Every read that hangs counts as failed once the scrape's time is up, and
// the scrape still answers in time: a probe reads as down, the stuck count
// and the queues as unread. The asynq calls take no context, so their bound
// comes from the collector, not from the call.
func TestStateCollectorBoundsEveryHangingRead(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	hang := func(context.Context) error { <-release; return nil }
	fine := promexport.StateConfig{Jobs: fakeJobs{}, Queues: fakeQueues{infos: map[string]*asynq.QueueInfo{}}}

	for name, tc := range map[string]struct {
		cfg  func(promexport.StateConfig) promexport.StateConfig
		want map[string]float64
		gone string
	}{
		"probe": {
			cfg: func(c promexport.StateConfig) promexport.StateConfig {
				c.Probes = []promexport.Probe{{Name: "object_storage", Check: hang}}
				return c
			},
			want: map[string]float64{`openloc_dependency_up{dependency="object_storage"}`: 0},
		},
		"stuck jobs": {
			cfg:  func(c promexport.StateConfig) promexport.StateConfig { c.Jobs = hangingJobs{release}; return c },
			want: map[string]float64{`openloc_collector_up{collector="jobs_stuck"}`: 0},
			gone: "openloc_jobs_stuck",
		},
		"queues": {
			cfg:  func(c promexport.StateConfig) promexport.StateConfig { c.Queues = hangingQueues{release}; return c },
			want: map[string]float64{`openloc_collector_up{collector="asynq_queues"}`: 0},
			gone: "openloc_asynq_",
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := tc.cfg(fine)
			cfg.Timeout = 50 * time.Millisecond
			c := promexport.NewStateCollector(cfg)

			// A lost bound must fail here, not hang the run until go test's
			// own timeout.
			done := make(chan map[string]float64, 1)
			go func() { done <- collect(t, c) }()
			var got map[string]float64
			select {
			case got = <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("collect did not answer within 2s with a 50ms timeout")
			}
			expect(t, got, tc.want)
			if tc.gone != "" {
				absent(t, got, tc.gone)
			}
		})
	}
}

// A failing probe says why in a warning: the dependency alerts point at it.
func TestStateCollectorLogsWhyAProbeFailed(t *testing.T) {
	buf := testutil.CaptureLogs(t)
	c := promexport.NewStateCollector(promexport.StateConfig{
		Jobs:   fakeJobs{},
		Queues: fakeQueues{infos: map[string]*asynq.QueueInfo{}},
		Probes: []promexport.Probe{{Name: "redis", Check: func(context.Context) error {
			return errors.New("dial tcp 10.0.0.7:6379: connection refused")
		}}},
	})
	collect(t, c)

	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			continue
		}
		if rec[logging.KeyEventAction] == "metrics-probe-failed" {
			if rec[logging.KeyLogLevel] != "warn" || rec[logging.LabelPrefix+"dependency"] != "redis" ||
				!strings.Contains(fmt.Sprint(rec[logging.KeyErrorMessage]), "connection refused") {
				t.Errorf("probe failure line = %v, want a warning naming redis and the cause", rec)
			}
			return
		}
	}
	t.Errorf("no metrics-probe-failed line in %s", buf.String())
}
