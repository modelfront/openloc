package promexport

import (
	"context"
	"sync"
	"time"

	"github.com/hibiken/asynq"
	"github.com/prometheus/client_golang/prometheus"

	"openloc/internal/logging"
)

// defaultCollectTimeout bounds one scrape's reads, well inside scrapeTimeout.
const defaultCollectTimeout = 4 * time.Second

// StuckJobCounter counts the jobs whose pipeline stopped moving.
type StuckJobCounter interface {
	CountStuckJobs(ctx context.Context) (int64, error)
}

// QueueInspector reads the asynq queues; *asynq.Inspector implements it.
type QueueInspector interface {
	Queues() ([]string, error)
	GetQueueInfo(queue string) (*asynq.QueueInfo, error)
}

// Probe says whether one dependency answers. Name is the dependency label.
type Probe struct {
	Name  string
	Check func(ctx context.Context) error
}

// StateConfig is what NewStateCollector reads at every scrape.
type StateConfig struct {
	Jobs   StuckJobCounter
	Queues QueueInspector
	Probes []Probe
	// Timeout bounds the scrape's reads; zero means defaultCollectTimeout.
	Timeout time.Duration
}

var (
	jobsStuckDesc = prometheus.NewDesc(Namespace+"_jobs_stuck",
		"Jobs whose pipeline is queued or running with no progress for over 1 hour. The same count on every replica.",
		nil, nil)
	queueSizeDesc = prometheus.NewDesc(Namespace+"_asynq_queue_size",
		"Tasks in an asynq queue by state: pending, active, scheduled, retry.",
		[]string{"queue", "state"}, nil)
	deadTasksDesc = prometheus.NewDesc(Namespace+"_asynq_dead_tasks",
		"Tasks that failed for good (asynq's archived set), per queue.",
		[]string{"queue"}, nil)
	dependencyUpDesc = prometheus.NewDesc(Namespace+"_dependency_up",
		"1 when this replica reaches the dependency, 0 when it does not.",
		[]string{"dependency"}, nil)
	collectorUpDesc = prometheus.NewDesc(Namespace+"_collector_up",
		"1 when the last scrape read this group of numbers, 0 when it could not; then those numbers are missing.",
		[]string{"collector"}, nil)
)

type stateCollector struct{ cfg StateConfig }

// NewStateCollector returns a collector that reads the stuck jobs, the asynq
// queues and each probe at scrape time, all at once and within the timeout.
// A read that fails or runs out of time leaves its numbers out (a missing
// number never reads as a healthy 0) and sets its collector_up to 0; a probe
// that fails reports its dependency as 0.
func NewStateCollector(cfg StateConfig) prometheus.Collector {
	if cfg.Timeout <= 0 {
		cfg.Timeout = defaultCollectTimeout
	}
	return &stateCollector{cfg: cfg}
}

func (c *stateCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{jobsStuckDesc, queueSizeDesc, deadTasksDesc, dependencyUpDesc, collectorUpDesc} {
		ch <- d
	}
}

func (c *stateCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), c.cfg.Timeout)
	defer cancel()

	var wg sync.WaitGroup
	run := func(f func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f()
		}()
	}
	for _, p := range c.cfg.Probes {
		run(func() {
			up := 1.0
			if _, err := bounded(ctx, func() (struct{}, error) { return struct{}{}, p.Check(ctx) }); err != nil {
				up = 0
				// The dependency alerts point here for the cause.
				logging.Warn(ctx, err, "metrics: "+p.Name+" did not answer", "metrics-probe-failed", logging.Label("dependency", p.Name))
			}
			ch <- prometheus.MustNewConstMetric(dependencyUpDesc, prometheus.GaugeValue, up, p.Name)
		})
	}
	run(func() { c.collectStuckJobs(ctx, ch) })
	run(func() { c.collectQueues(ctx, ch) })
	wg.Wait()
}

func (c *stateCollector) collectStuckJobs(ctx context.Context, ch chan<- prometheus.Metric) {
	n, err := bounded(ctx, func() (int64, error) { return c.cfg.Jobs.CountStuckJobs(ctx) })
	if err == nil {
		ch <- prometheus.MustNewConstMetric(jobsStuckDesc, prometheus.GaugeValue, float64(n))
	}
	collectorUp(ctx, ch, "jobs_stuck", err)
}

func (c *stateCollector) collectQueues(ctx context.Context, ch chan<- prometheus.Metric) {
	// The queues read before a failing one are still reported.
	type queue struct {
		name string
		info *asynq.QueueInfo
	}
	type read struct {
		queues []queue
		err    error
	}
	r, err := bounded(ctx, func() (read, error) {
		names, err := c.cfg.Queues.Queues()
		if err != nil {
			return read{}, err
		}
		var r read
		for _, name := range names {
			info, err := c.cfg.Queues.GetQueueInfo(name)
			if err != nil {
				if r.err == nil {
					r.err = err
				}
				continue
			}
			r.queues = append(r.queues, queue{name, info})
		}
		return r, nil
	})
	for _, q := range r.queues {
		for state, n := range map[string]int{
			"pending": q.info.Pending, "active": q.info.Active, "scheduled": q.info.Scheduled, "retry": q.info.Retry,
		} {
			ch <- prometheus.MustNewConstMetric(queueSizeDesc, prometheus.GaugeValue, float64(n), q.name, state)
		}
		ch <- prometheus.MustNewConstMetric(deadTasksDesc, prometheus.GaugeValue, float64(q.info.Archived), q.name)
	}
	if err == nil {
		err = r.err
	}
	collectorUp(ctx, ch, "asynq_queues", err)
}

// collectorUp reports whether a group of numbers was read, and logs why not.
// The log line carries the cause; the alert on collector_up is what makes
// someone read it.
func collectorUp(ctx context.Context, ch chan<- prometheus.Metric, name string, err error) {
	up := 1.0
	if err != nil {
		up = 0
		logging.Warn(ctx, err, "metrics: could not read "+name, "metrics-collect-failed", logging.Label("collector", name))
	}
	ch <- prometheus.MustNewConstMetric(collectorUpDesc, prometheus.GaugeValue, up, name)
}

// bounded runs read and returns its result, or ctx's error once ctx ends
// first. The asynq calls take no context, so this is their only bound; a read
// abandoned here finishes in the background, within the Redis client's own
// timeouts, and its result is dropped.
func bounded[T any](ctx context.Context, read func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := read()
		done <- result{v, err}
	}()
	select {
	case r := <-done:
		return r.v, r.err
	case <-ctx.Done():
		var zero T
		return zero, ctx.Err()
	}
}
