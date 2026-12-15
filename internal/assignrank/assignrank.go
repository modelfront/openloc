// Package assignrank orders the people a task may go to. Who may take a task
// is assignlimit's rule; this package reads the signals an order is built on
// (how well the language pair and the domain fit, the role, the load) and
// holds the orders themselves. A picker shows the order the server gives it,
// so another way to hand out work is another Strategy here.
package assignrank

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"openloc/internal/assignlimit"
	db "openloc/internal/database/sqlcgen"
)

// Signals is what an order reads about one person for the tasks. Pair and
// Domain are the weakest grade across the tasks; "unknown" is a grade of its
// own, never a zero.
type Signals struct {
	Pair   assignlimit.PairMatch   `json:"pair"`
	Domain assignlimit.DomainMatch `json:"domain"`
	// ActiveJobs counts the jobs they work on now: the job's current step is
	// theirs and in progress.
	ActiveJobs int `json:"active_jobs"`
	// Linguist: their role is linguist. The role itself is on the candidate.
	Linguist bool `json:"-"`
}

// Ranked is a person's fit for the tasks as a picker row shows it: the
// signals, and the same as short notes ("en→de match", "3 active jobs").
// Both are absent when no task was judged.
type Ranked struct {
	Signals *Signals `json:"signals,omitempty"`
	Match   []string `json:"match,omitempty"`
}

// Rank reads a person's signals on tasks, which is not empty.
func Rank(s assignlimit.Subject, role string, tasks []assignlimit.Task, activeJobs int) Ranked {
	sig := Signals{Pair: s.PairMatchAll(tasks), Domain: s.DomainMatchAll(tasks), ActiveJobs: activeJobs, Linguist: role == "linguist"}
	return Ranked{Signals: &sig, Match: sig.notes(tasks)}
}

// Entry is the person as an order sees them.
func (r Ranked) Entry(name string, qualified bool) Entry {
	e := Entry{Name: name, Qualified: qualified}
	if r.Signals != nil {
		e.Signals = *r.Signals
	}
	return e
}

// notes is the signals in words, for one picker row.
func (s Signals) notes(tasks []assignlimit.Task) []string {
	pair, onePair := shared(tasks, assignlimit.PairText)
	var out []string
	switch {
	case s.Pair == assignlimit.PairUnknown:
		out = append(out, "no language pairs set")
	case s.Pair == assignlimit.PairExact && onePair:
		out = append(out, pair+" match")
	case s.Pair == assignlimit.PairExact:
		out = append(out, "language pairs match")
	case s.Pair == assignlimit.PairSublanguage && onePair:
		out = append(out, pair+", other locale")
	case s.Pair == assignlimit.PairSublanguage:
		out = append(out, "language pairs match, other locale")
	case onePair:
		out = append(out, "no "+pair+" language pair")
	default:
		out = append(out, "not every language pair")
	}
	if s.Domain == assignlimit.DomainMatched {
		if name, one := shared(tasks, func(t assignlimit.Task) string { return t.DomainName }); one {
			out = append(out, name+" domain")
		} else {
			out = append(out, "domains match")
		}
	}
	switch s.ActiveJobs {
	case 0:
		out = append(out, "no active jobs")
	case 1:
		out = append(out, "1 active job")
	default:
		out = append(out, strconv.Itoa(s.ActiveJobs)+" active jobs")
	}
	return out
}

// shared is the one text every task gives, and whether they all give it.
func shared(tasks []assignlimit.Task, text func(assignlimit.Task) string) (string, bool) {
	if len(tasks) == 0 {
		return "", false
	}
	first := text(tasks[0])
	for _, t := range tasks[1:] {
		if text(t) != first {
			return "", false
		}
	}
	return first, true
}

// Entry is one candidate as an order sees them.
type Entry struct {
	Name      string
	Qualified bool
	Signals   Signals
}

// Strategy is one way to order candidates: it reports whether a goes before b.
type Strategy func(a, b Entry) bool

// BestMatch puts first whoever may take the tasks, then the better language
// pair fit, then the better domain fit, then linguists, then whoever works on
// fewer jobs, then by name. Whoever may not take the tasks goes last, by
// name.
var BestMatch Strategy = func(a, b Entry) bool {
	if a.Qualified != b.Qualified {
		return a.Qualified
	}
	if a.Qualified {
		x, y := a.Signals, b.Signals
		if x.Pair != y.Pair {
			return x.Pair.Rank() < y.Pair.Rank()
		}
		if x.Domain != y.Domain {
			return x.Domain.Rank() < y.Domain.Rank()
		}
		if x.Linguist != y.Linguist {
			return x.Linguist
		}
		if x.ActiveJobs != y.ActiveJobs {
			return x.ActiveJobs < y.ActiveJobs
		}
	}
	return strings.ToLower(a.Name) < strings.ToLower(b.Name)
}

// Sort orders items by the strategy, reading each one's Entry. Items the
// strategy holds equal keep their order.
func Sort[T any](by Strategy, items []T, entry func(T) Entry) {
	sort.SliceStable(items, func(i, j int) bool { return by(entry(items[i]), entry(items[j])) })
}

// ActiveJobs counts, for each of the people userIDs, the jobs they work on
// now in the projects of tenantID: the client's own tasks without vendorID,
// only the tasks that vendor org holds with it. Someone with none is absent
// from the map.
func ActiveJobs(ctx context.Context, q db.Querier, tenantID int64, vendorID *int64, userIDs []int64) (map[int64]int, error) {
	out := map[int64]int{}
	if len(userIDs) == 0 {
		return out, nil
	}
	rows, err := q.CountActiveJobsByAssignee(ctx, db.CountActiveJobsByAssigneeParams{UserIds: userIDs, TenantID: tenantID, VendorTenantID: vendorID})
	if err != nil {
		return nil, fmt.Errorf("count active jobs: %w", err)
	}
	for _, r := range rows {
		out[r.UserID] = int(r.ActiveJobs)
	}
	return out, nil
}
