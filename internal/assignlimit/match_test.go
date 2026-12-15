package assignlimit

import "testing"

func person(role string, pairs []Pair, own Lists) Subject {
	return NewPerson("Someone", role, pairs, own)
}

func TestPairMatch_Grades(t *testing.T) {
	task := Task{Source: "en", Target: "es-AR"}
	cases := []struct {
		name  string
		pairs []Pair
		want  PairMatch
	}{
		{"the same codes", []Pair{{"en", "es-ar"}}, PairExact},
		{"the same codes written another way", []Pair{{"EN", "es_AR"}}, PairExact},
		{"a bare language for a regional job", []Pair{{"en", "es"}}, PairSublanguage},
		{"another region on both sides", []Pair{{"en-us", "es-mx"}}, PairSublanguage},
		{"exact wins over a regional pair listed first", []Pair{{"en", "es"}, {"en", "es-ar"}}, PairExact},
		{"no pair recorded", nil, PairUnknown},
		{"pairs, none in these languages", []Pair{{"en", "de"}, {"es", "en"}}, PairNone},
	}
	for _, c := range cases {
		if got := person("linguist", c.pairs, Lists{}).PairMatch(task); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// The pair rule and the grade are one rule: a grade that covers passes, any
// other refuses a linguist.
func TestPairMatch_AgreesWithThePairRule(t *testing.T) {
	task := Task{Source: "en-US", Target: "es"}
	for _, c := range []struct {
		pairs  []Pair
		passes bool
	}{
		{[]Pair{{"en-us", "es"}}, true},
		{[]Pair{{"en", "es-mx"}}, true},
		{nil, false},
		{[]Pair{{"en", "de"}}, false},
	} {
		s := person("linguist", c.pairs, Lists{})
		if s.CoversPair(task) != c.passes || s.PairMatch(task).Covers() != c.passes {
			t.Errorf("%v: covers %v, grade %q, want passes=%v", c.pairs, s.CoversPair(task), s.PairMatch(task), c.passes)
		}
		if refused := len(s.Reasons(task)) > 0; refused == c.passes {
			t.Errorf("%v: refused %v, want %v", c.pairs, refused, !c.passes)
		}
	}
}

func TestPairMatchAll_IsTheWeakestGrade(t *testing.T) {
	s := person("project_manager", []Pair{{"en", "de"}, {"en", "fr-ca"}}, Lists{})
	exact, regional, missing := Task{Source: "en", Target: "de"}, Task{Source: "en", Target: "fr"}, Task{Source: "en", Target: "ja"}
	for _, c := range []struct {
		tasks []Task
		want  PairMatch
	}{
		{[]Task{exact}, PairExact},
		{[]Task{exact, regional}, PairSublanguage},
		{[]Task{regional, exact, missing}, PairNone},
	} {
		if got := s.PairMatchAll(c.tasks); got != c.want {
			t.Errorf("%v: got %q, want %q", c.tasks, got, c.want)
		}
	}
}

func TestDomainMatch_ReadsThePersonsOwnList(t *testing.T) {
	var legalOnly, vendorList Lists
	legalOnly.add("domain", Value{ID: 7, Name: "Legal"})
	vendorList.add("domain", Value{ID: 7, Name: "Legal"})
	legal, tech, none := Task{DomainID: 7}, Task{DomainID: 8}, Task{}

	own := person("linguist", nil, legalOnly)
	for _, c := range []struct {
		task Task
		want DomainMatch
	}{{legal, DomainMatched}, {tech, DomainNone}, {none, DomainNone}} {
		if got := own.DomainMatch(c.task); got != c.want {
			t.Errorf("own list, domain %d: got %q, want %q", c.task.DomainID, got, c.want)
		}
	}
	if got := person("linguist", nil, Lists{}).DomainMatch(legal); got != DomainUnknown {
		t.Errorf("any domain: got %q, want unknown", got)
	}
	// The vendor org's list is the client's limit on everyone there: it says
	// nothing about this person.
	if got := NewPerson("Someone", "linguist", nil, Lists{}, vendorList).DomainMatch(legal); got != DomainUnknown {
		t.Errorf("the vendor org's list alone: got %q, want unknown", got)
	}
	if got := own.DomainMatchAll([]Task{legal, tech}); got != DomainNone {
		t.Errorf("weakest across tasks: got %q, want none", got)
	}
}

// A customer takes no task, with the pair or without, and the role is the
// only reason given. The role arrives as the API names it or as stored.
func TestReasons_RefuseACustomer(t *testing.T) {
	task := Task{Source: "en", Target: "de", StepName: "Review"}
	for _, role := range []string{"customer", "requester"} {
		for _, pairs := range [][]Pair{nil, {{"en", "de"}}} {
			got := person(role, pairs, Lists{}).Reasons(task)
			if len(got) != 1 || got[0].Code != CodeRole {
				t.Errorf("%s with pairs %v: reasons %+v, want the role alone", role, pairs, got)
			}
		}
		if _, ok := person(role, nil, Lists{}).StepReason(nil, "Review"); ok {
			t.Errorf("%s passes as a step's default", role)
		}
	}
	if got := person("linguist", []Pair{{"en", "de"}}, Lists{}).Reasons(task); len(got) != 0 {
		t.Errorf("a linguist with the pair: %+v", got)
	}
}
