// Package assignlimit owns the rule for who may take a task: a task is one
// workflow step of one job (a language pair) of one project (a Domain value),
// and an assignee takes it only when each of their limits allows it.
//
//   - Role: a customer takes no task.
//   - Language pair: a person has the job's pair, matched on base languages
//     (en→de covers en→de-AT). Owners, admins and project managers are exempt;
//     a vendor org is never checked (its people are, when it hands the task on).
//   - Steps: the list is empty (any step) or holds the step's live definition.
//     Nobody is exempt.
//   - Domains: the list is empty (any domain) or holds the project's live
//     Domain value. Nobody is exempt.
//
// A vendor's member passes the vendor org's lists and their own. The package
// imports no other app package but the database, httputil and langcode, so
// auth, workflow and vendorwork can all use it.
package assignlimit

import (
	"strings"
)

// Target is who a task goes to: a person (UserID) of the task's org, a vendor
// org's queue (VendorID), or a vendor's member (both: the vendor hands the
// task on).
type Target struct {
	UserID   int64
	VendorID int64
}

// Code names one limit a task fails.
type Code string

const (
	CodeRole   Code = "role"
	CodePair   Code = "pair"
	CodeStep   Code = "step"
	CodeDomain Code = "domain"
	// CodeNobodyForPair marks a vendor org none of whose people has a task's
	// pair. It is a note, not a refusal: the vendor's pairs are not a limit.
	CodeNobodyForPair Code = "nobody_for_pair"
)

// Reason is why a target may not take a task, or a note about it. Text is a
// fragment that follows "<name> may not take <step> on <project>: ".
type Reason struct {
	Code Code   `json:"code"`
	Text string `json:"text"`
}

// Refuses reports whether the reason refuses the task (a note does not).
func (r Reason) Refuses() bool { return r.Code != CodeNobodyForPair }

// Task is what the limits look at for one task.
type Task struct {
	ID          int64
	Source      string
	Target      string
	StepName    string
	ProjectName string
	// StepDefinitionID is the step's live definition; nil for a step with
	// none or one deleted since.
	StepDefinitionID *int64
	// DomainID is the project's live Domain value; 0 for none.
	DomainID   int64
	DomainName string
}

// Pair is a person's language pair.
type Pair struct{ Source, Target string }

// list is one owner's allowed values; nil allows anything.
type list map[int64]bool

func (l list) allows(id int64) bool { return l == nil || l[id] }

// Subject is one target's limits, ready to judge tasks.
type Subject struct {
	Name string
	// person is set for a person; a vendor org has no pair rule.
	person   bool
	exempt   bool
	customer bool
	pairs    []Pair
	// steps and domains hold every list that must allow the task: a vendor
	// member's own and their vendor org's.
	steps, domains []list
	// ownDomains is the person's own domain list, the one a domain match
	// reads; nil for any domain.
	ownDomains list
}

// exemptRoles may take a task in any pair.
var exemptRoles = map[string]bool{"owner": true, "admin": true, "project_manager": true}

// customerRoles is the customer role as the API names it and as a
// membership stores it.
var customerRoles = map[string]bool{"customer": true, "requester": true}

var customerReason = Reason{CodeRole, "customers take no tasks"}

// CoversPair reports whether the subject has the task's pair (base
// languages), whatever their role.
func (s Subject) CoversPair(t Task) bool { return s.PairMatch(t).Covers() }

// PairText is a task's pair as the reasons show it: en→de.
func PairText(t Task) string { return t.Source + "→" + t.Target }

// Reasons is why the subject may not take the task; empty when it may.
func (s Subject) Reasons(t Task) []Reason {
	if s.customer {
		return []Reason{customerReason}
	}
	var out []Reason
	if s.person && !s.exempt && !s.CoversPair(t) {
		out = append(out, Reason{CodePair, "no " + PairText(t) + " language pair"})
	}
	if r, ok := s.StepReason(t.StepDefinitionID, t.StepName); !ok {
		out = append(out, r)
	}
	for _, l := range s.domains {
		if l == nil {
			continue
		}
		if t.DomainID == 0 {
			out = append(out, Reason{CodeDomain, "the project has no domain"})
			break
		}
		if !l.allows(t.DomainID) {
			out = append(out, Reason{CodeDomain, t.DomainName + " is not among the allowed domains"})
			break
		}
	}
	return out
}

// StepReason is why the subject may not take the step definition stepDefID
// (nil: a step with no live definition) named stepName, and false; true when
// the step lists allow it.
func (s Subject) StepReason(stepDefID *int64, stepName string) (Reason, bool) {
	if s.customer {
		return customerReason, false
	}
	for _, l := range s.steps {
		if l == nil {
			continue
		}
		if stepDefID == nil {
			return Reason{CodeStep, "the step is not in the step library"}, false
		}
		if !l[*stepDefID] {
			return Reason{CodeStep, stepName + " is not among the allowed steps"}, false
		}
	}
	return Reason{}, true
}

// Refusal is one task a target may not take, and why.
type Refusal struct {
	Task    Task
	Reasons []Reason
}

// Message is the refusal as one sentence for the caller:
// "Anna may not take Review on Website: no en→de language pair."
func (r Refusal) Message(name string) string {
	texts := make([]string, 0, len(r.Reasons))
	for _, x := range r.Reasons {
		texts = append(texts, x.Text)
	}
	return name + " may not take " + r.Task.StepName + " on " + r.Task.ProjectName + ": " + strings.Join(texts, "; ") + "."
}
