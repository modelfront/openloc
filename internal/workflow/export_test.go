package workflow

import (
	"context"
	"errors"
)

// SetLastViewTry makes every try of a view task count as the last one (or
// none), for the tests of what a last try leaves; it returns the restore.
func SetLastViewTry(last bool) func() {
	prev := lastViewTry
	lastViewTry = func(context.Context) bool { return last }
	return func() { lastViewTry = prev }
}

// FailMemberRecounts makes the next n recounts of a joined task fail; it
// returns the restore.
func FailMemberRecounts(n int) func() {
	prev := beforeMemberRecount
	beforeMemberRecount = func(context.Context) error {
		if n > 0 {
			n--
			return errors.New("recount refused for the test")
		}
		return nil
	}
	return func() { beforeMemberRecount = prev }
}

// OnViewJobAdvance runs fn before each joined file of a view moves on; it
// returns the restore.
func OnViewJobAdvance(fn func()) func() {
	prev := beforeViewJobAdvance
	beforeViewJobAdvance = func(context.Context) { fn() }
	return func() { beforeViewJobAdvance = prev }
}

// SetViewCopyBatch makes a cancel put back n translations per transaction;
// it returns the restore.
func SetViewCopyBatch(n int32) func() {
	prev := viewCopyBatch
	viewCopyBatch = n
	return func() { viewCopyBatch = prev }
}

// OnCancelBatch runs fn before each batch of a cancel; it returns the
// restore.
func OnCancelBatch(fn func()) func() {
	prev := beforeCancelBatch
	beforeCancelBatch = func(context.Context) error { fn(); return nil }
	return func() { beforeCancelBatch = prev }
}

// FailCancelBatches makes the next n batches of a cancel fail; it returns
// the restore.
func FailCancelBatches(n int) func() {
	prev := beforeCancelBatch
	beforeCancelBatch = func(context.Context) error {
		if n > 0 {
			n--
			return errors.New("cancel batch refused for the test")
		}
		return nil
	}
	return func() { beforeCancelBatch = prev }
}
