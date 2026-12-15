package assignlimit

import "openloc/internal/langcode"

// PairMatch grades how a person's language pairs fit a task's pair.
type PairMatch string

const (
	// PairExact: they have the task's pair, code for code.
	PairExact PairMatch = "exact"
	// PairSublanguage: they have the pair's languages in another region or
	// script (en→es for an en→es-ar job).
	PairSublanguage PairMatch = "sublanguage"
	// PairUnknown: no language pair is recorded for them.
	PairUnknown PairMatch = "unknown"
	// PairNone: they have pairs, none in the task's languages.
	PairNone PairMatch = "none"
)

// Rank orders the grades, best first.
func (m PairMatch) Rank() int {
	switch m {
	case PairExact:
		return 0
	case PairSublanguage:
		return 1
	case PairUnknown:
		return 2
	}
	return 3
}

// Covers reports whether the grade passes the language pair rule.
func (m PairMatch) Covers() bool { return m == PairExact || m == PairSublanguage }

// PairMatch grades the subject's pairs against the task's pair.
func (s Subject) PairMatch(t Task) PairMatch {
	if len(s.pairs) == 0 {
		return PairUnknown
	}
	src, tgt := langcode.Normalize(t.Source), langcode.Normalize(t.Target)
	best := PairNone
	for _, p := range s.pairs {
		ps, pt := langcode.Normalize(p.Source), langcode.Normalize(p.Target)
		if ps == src && pt == tgt {
			return PairExact
		}
		if langcode.SameBase(ps, src) && langcode.SameBase(pt, tgt) {
			best = PairSublanguage
		}
	}
	return best
}

// PairMatchAll is the weakest pair grade across tasks, which is not empty.
func (s Subject) PairMatchAll(tasks []Task) PairMatch {
	worst := PairExact
	for _, t := range tasks {
		if m := s.PairMatch(t); m.Rank() > worst.Rank() {
			worst = m
		}
	}
	return worst
}

// DomainMatch grades how a person's own domain list fits a task's project.
type DomainMatch string

const (
	// DomainMatched: their list holds the project's Domain.
	DomainMatched DomainMatch = "match"
	// DomainUnknown: their list is any domain, so it says nothing.
	DomainUnknown DomainMatch = "unknown"
	// DomainNone: their list leaves the project's Domain out, or the project
	// has none.
	DomainNone DomainMatch = "none"
)

// Rank orders the grades, best first.
func (m DomainMatch) Rank() int {
	switch m {
	case DomainMatched:
		return 0
	case DomainUnknown:
		return 1
	}
	return 2
}

// DomainMatch grades the person's own domain list against the task's
// project. A vendor org's list is the client's limit on everyone there, so
// it is not read.
func (s Subject) DomainMatch(t Task) DomainMatch {
	switch {
	case s.ownDomains == nil:
		return DomainUnknown
	case s.ownDomains[t.DomainID]:
		return DomainMatched
	}
	return DomainNone
}

// DomainMatchAll is the weakest domain grade across tasks, which is not empty.
func (s Subject) DomainMatchAll(tasks []Task) DomainMatch {
	worst := DomainMatched
	for _, t := range tasks {
		if m := s.DomainMatch(t); m.Rank() > worst.Rank() {
			worst = m
		}
	}
	return worst
}
