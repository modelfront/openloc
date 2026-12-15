// Package planlimit is what a plan's numbers do to the work of an
// organization, or of the whole server: a new file that does not fit in the
// plan's storage is refused, and past the plan's processed words bulk machine
// work runs on an allowance of words a day and waits when the day's is used.
// The Store sends the numbers; appstore.Service counts against them.
package planlimit

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// Code is the machine-readable code of a refusal.
const Code = "plan_limit_reached"

// Checker says whether the plan still has room for an organization.
// A refusal is an *Error; any other error is a failed check.
type Checker interface {
	// NewFile is asked before a file of size bytes is added.
	NewFile(ctx context.Context, tenantID, size int64) error
}

// Error is a refusal: the plan's limit is reached. Its message is written
// for the person who is refused. It answers 403 with Code.
type Error struct{ Message string }

func (e *Error) Error() string { return e.Message }

// StatusCode implements httputil.CodedError.
func (*Error) StatusCode() int { return http.StatusForbidden }

// ErrorCode implements httputil.CodedError.
func (*Error) ErrorCode() string { return Code }

// Message is the text of the refusal in err, when err is one.
func Message(err error) (string, bool) {
	var e *Error
	if errors.As(err, &e) {
		return e.Message, true
	}
	return "", false
}

// NewFile asks c; with no checker nothing is limited.
func NewFile(ctx context.Context, c Checker, tenantID, size int64) error {
	if c == nil {
		return nil
	}
	return c.NewFile(ctx, tenantID, size)
}

// ErrWaits ends a run of bulk machine work when today's allowance of the
// plan is used: what is done is saved, and the rest waits for the next day.
var ErrWaits = errors.New("today's allowance of the plan is used")

// DayWords is the allowance of bulk machine words a plan past its processed
// words has for the day.
type DayWords interface {
	// Take counts words against today's allowance, before they are sent to
	// an engine. False: today's allowance is used.
	Take(ctx context.Context, words int64) (bool, error)
	// HasRoom reports whether today's count is under the allowance. It
	// counts nothing.
	HasRoom(ctx context.Context) (bool, error)
	// GiveBack takes words off today's count: they were counted and then not
	// processed.
	GiveBack(ctx context.Context, words int64)
}

// Allowance says what the bulk machine work of an organization runs on.
type Allowance interface {
	// BulkWords is the day's allowance of tenantID's plan; nil while the plan
	// is within its processed words or has no number for them.
	BulkWords(ctx context.Context, tenantID int64) (DayWords, error)
}

// RoomToday is the day's allowance of tenantID's plan and whether today's
// count is under it. With no allowance (a is nil, or the plan is within its
// words) nothing is limited: nil and true.
func RoomToday(ctx context.Context, a Allowance, tenantID int64) (DayWords, bool, error) {
	if a == nil {
		return nil, true, nil
	}
	day, err := a.BulkWords(ctx, tenantID)
	if err != nil {
		return nil, false, fmt.Errorf("read the plan's allowance: %w", err)
	}
	if day == nil {
		return nil, true, nil
	}
	room, err := day.HasRoom(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("read the plan's allowance: %w", err)
	}
	return day, room, nil
}

// Take asks d for words; with no allowance every word is free.
func Take(ctx context.Context, d DayWords, words int64) (bool, error) {
	if d == nil {
		return true, nil
	}
	return d.Take(ctx, words)
}
