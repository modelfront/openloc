package assignrank_test

import (
	"reflect"
	"testing"

	"openloc/internal/assignlimit"
	"openloc/internal/assignrank"
)

func names(es []assignrank.Entry) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Name
	}
	return out
}

func entry(name string, qualified bool, pair assignlimit.PairMatch, domain assignlimit.DomainMatch, linguist bool, jobs int) assignrank.Entry {
	return assignrank.Entry{Name: name, Qualified: qualified,
		Signals: assignrank.Signals{Pair: pair, Domain: domain, Linguist: linguist, ActiveJobs: jobs}}
}

// Every rule of the order decides one pair of neighbours, with a later
// signal pulling the other way where it can (Zoe's 5 jobs, Xia's 2).
func TestBestMatch_OrdersBySignalsInTurn(t *testing.T) {
	const (
		exact, regional, unknownPair, noPair = assignlimit.PairExact, assignlimit.PairSublanguage, assignlimit.PairUnknown, assignlimit.PairNone
		match, anyDomain                     = assignlimit.DomainMatched, assignlimit.DomainUnknown
	)
	want := []assignrank.Entry{
		entry("Zoe", true, exact, match, true, 5),
		entry("Yan", true, exact, anyDomain, true, 0),
		entry("Xia", true, exact, anyDomain, true, 2),
		entry("Wim", true, exact, anyDomain, false, 0),
		entry("Vera", true, regional, match, true, 0),
		entry("Uma", true, unknownPair, match, false, 0),
		entry("Tom", true, noPair, match, false, 0),
		entry("anna", true, noPair, anyDomain, false, 1),
		entry("Bea", true, noPair, anyDomain, false, 1),
		// Refused: by name alone, whatever the signals say.
		entry("Ada", false, exact, match, true, 0),
		entry("Cy", false, exact, match, true, 0),
	}
	got := make([]assignrank.Entry, len(want))
	for i, e := range want {
		got[len(want)-1-i] = e
	}
	assignrank.Sort(assignrank.BestMatch, got, func(e assignrank.Entry) assignrank.Entry { return e })
	if !reflect.DeepEqual(names(got), names(want)) {
		t.Fatalf("order\n got %v\nwant %v", names(got), names(want))
	}
}

func TestRank_ReadsTheWeakestGradeAndSaysIt(t *testing.T) {
	de := assignlimit.Task{Source: "en", Target: "de", DomainName: "Legal"}
	deAT := assignlimit.Task{Source: "en", Target: "de-AT", DomainName: "Legal"}
	fr := assignlimit.Task{Source: "en", Target: "fr"}
	pairs := []assignlimit.Pair{{Source: "en", Target: "de"}}
	for _, c := range []struct {
		name  string
		role  string
		pairs []assignlimit.Pair
		tasks []assignlimit.Task
		jobs  int
		pair  assignlimit.PairMatch
		match []string
	}{
		{"one exact pair", "linguist", pairs, []assignlimit.Task{de}, 3, assignlimit.PairExact, []string{"en→de match", "3 active jobs"}},
		{"another locale", "linguist", pairs, []assignlimit.Task{deAT}, 1, assignlimit.PairSublanguage, []string{"en→de-AT, other locale", "1 active job"}},
		{"two pairs, the weaker one counts", "linguist", pairs, []assignlimit.Task{de, deAT}, 0, assignlimit.PairSublanguage, []string{"language pairs match, other locale", "no active jobs"}},
		{"a manager with no pairs", "owner", nil, []assignlimit.Task{de}, 0, assignlimit.PairUnknown, []string{"no language pairs set", "no active jobs"}},
		{"a manager with other pairs", "admin", pairs, []assignlimit.Task{fr}, 0, assignlimit.PairNone, []string{"no en→fr language pair", "no active jobs"}},
		{"a manager lacking one of two pairs", "admin", pairs, []assignlimit.Task{de, fr}, 0, assignlimit.PairNone, []string{"not every language pair", "no active jobs"}},
	} {
		got := assignrank.Rank(assignlimit.NewPerson("Someone", c.role, c.pairs, assignlimit.Lists{}), c.role, c.tasks, c.jobs)
		if got.Signals.Pair != c.pair || got.Signals.Domain != assignlimit.DomainUnknown || got.Signals.ActiveJobs != c.jobs {
			t.Errorf("%s: signals %+v", c.name, *got.Signals)
		}
		if got.Signals.Linguist != (c.role == "linguist") {
			t.Errorf("%s: linguist %v for role %s", c.name, got.Signals.Linguist, c.role)
		}
		if !reflect.DeepEqual(got.Match, c.match) {
			t.Errorf("%s: match %q, want %q", c.name, got.Match, c.match)
		}
	}
}
