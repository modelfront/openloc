package notification

import (
	"context"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

// newBusyGmailSender is a Gmail sender against a fake server that answers the
// first busy messages with 421, with no wait between attempts.
func newBusyGmailSender(t *testing.T, busy int) (*fakeSMTP, *GmailSender) {
	t.Helper()
	f := startFakeSMTP(t, fakeOptions{implicitTLS: true, mechs: []string{"XOAUTH2"}, token: "tok123", busyData: busy})
	srv := f.server(f.pool, TLSModeTLS)
	srv.retryWait = time.Millisecond
	return f, &GmailSender{
		ts:     oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "tok123"}),
		from:   testFrom,
		server: srv,
	}
}

func TestGmailSender_RetriesTemporaryFailure(t *testing.T) {
	f, g := newBusyGmailSender(t, 1)
	if err := send(t, g); err != nil {
		t.Fatalf("SendEmail after one 421: %v", err)
	}
	_, mails := f.recorded()
	assertDelivered(t, mails)
}

func TestGmailSender_GivesUpAfterLastAttempt(t *testing.T) {
	f, g := newBusyGmailSender(t, sendAttempts)
	err := send(t, g)
	if err == nil || !strings.Contains(err.Error(), "421") {
		t.Fatalf("err = %v, want the server's 421", err)
	}
	if busy := busyCount(f); busy != sendAttempts {
		t.Errorf("server saw %d messages, want %d attempts", busy, sendAttempts)
	}
}

func TestSMTPSender_PermanentFailureIsNotRetried(t *testing.T) {
	f := startFakeSMTP(t, fakeOptions{mechs: []string{"PLAIN"}, username: testUser, password: testPassword, refuseRcpt: true})
	s := newTestSMTPSender(t, f, SMTPConfig{Username: testUser, Password: testPassword})
	s.server.retryWait = time.Millisecond
	if err := send(t, s); err == nil {
		t.Fatal("SendEmail to a refused recipient succeeded")
	}
	logins, _ := f.recorded()
	if len(logins) != 1 {
		t.Errorf("logins = %d, want 1: a 550 must not be retried", len(logins))
	}
}

func TestSMTPSender_RetriesWithLoginOnly(t *testing.T) {
	f := startFakeSMTP(t, fakeOptions{mechs: []string{"LOGIN"}, username: testUser, password: testPassword, busyData: 1})
	s := newTestSMTPSender(t, f, SMTPConfig{Username: testUser, Password: testPassword})
	s.server.retryWait = time.Millisecond
	if err := send(t, s); err != nil {
		t.Fatalf("SendEmail after one 421 on a LOGIN-only server: %v", err)
	}
	_, mails := f.recorded()
	assertDelivered(t, mails)
}

// A retry whose wait would end after the send limit or the context's deadline
// is not made: the caller gets the 421 at once.
func TestGmailSender_NoRetryPastTheLimit(t *testing.T) {
	for _, tc := range []struct {
		name     string
		limit    time.Duration
		deadline time.Duration
	}{
		{name: "send limit", limit: 300 * time.Millisecond},
		{name: "context deadline", deadline: 300 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, g := newBusyGmailSender(t, 1)
			g.server.retryWait = 2 * time.Second
			g.server.timeout = tc.limit
			ctx := context.Background()
			if tc.deadline > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, tc.deadline)
				defer cancel()
			}
			start := time.Now()
			err := g.SendEmail(ctx, testTo, testSubject, testBody)
			if err == nil || !strings.Contains(err.Error(), "421") {
				t.Fatalf("err = %v, want the server's 421", err)
			}
			if elapsed := time.Since(start); elapsed > time.Second {
				t.Errorf("SendEmail took %v, want it to give up without waiting", elapsed)
			}
			if busy := busyCount(f); busy != 1 {
				t.Errorf("server saw %d messages, want 1", busy)
			}
		})
	}
}

// Once a send has used every attempt on 4xx answers, the next sends try once:
// a server that refuses everything is not asked three times per email.
func TestGmailSender_TriesOnceWhileServerKeepsRefusing(t *testing.T) {
	f, g := newBusyGmailSender(t, sendAttempts+1)
	g.server.backoff = &serverBackoff{}
	if err := send(t, g); err == nil {
		t.Fatal("first SendEmail succeeded, want the 421")
	}
	if err := send(t, g); err == nil {
		t.Fatal("second SendEmail succeeded after a retry, want one attempt and the 421")
	}
	if busy := busyCount(f); busy != sendAttempts+1 {
		t.Errorf("server saw %d messages, want %d", busy, sendAttempts+1)
	}
	if _, mails := f.recorded(); len(mails) != 0 {
		t.Errorf("mails = %d, want none", len(mails))
	}
}

func busyCount(f *fakeSMTP) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.busy
}

// A 4xx for one mailbox says nothing about the server: the next email still
// gets every attempt.
func TestGmailSender_MailboxRefusalKeepsRetries(t *testing.T) {
	f := startFakeSMTP(t, fakeOptions{implicitTLS: true, mechs: []string{"XOAUTH2"}, token: "tok123", greyRcpt: sendAttempts, busyData: 1})
	srv := f.server(f.pool, TLSModeTLS)
	srv.retryWait = time.Millisecond
	srv.backoff = &serverBackoff{}
	g := &GmailSender{ts: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "tok123"}), from: testFrom, server: srv}
	if err := send(t, g); err == nil || !strings.Contains(err.Error(), "450") {
		t.Fatalf("first SendEmail: err = %v, want the mailbox's 450", err)
	}
	if err := send(t, g); err != nil {
		t.Fatalf("second SendEmail after one 421: %v", err)
	}
	_, mails := f.recorded()
	assertDelivered(t, mails)
}

// A delivered email ends the backoff: the next 4xx gets every attempt again.
func TestGmailSender_DeliveryEndsBackoff(t *testing.T) {
	f, g := newBusyGmailSender(t, 0)
	g.server.backoff = &serverBackoff{}
	g.server.backoff.start()
	if err := send(t, g); err != nil {
		t.Fatalf("SendEmail during the backoff: %v", err)
	}
	f.refuse(1)
	if err := send(t, g); err != nil {
		t.Fatalf("SendEmail after one 421, once an email went through: %v", err)
	}
	if _, mails := f.recorded(); len(mails) != 2 {
		t.Errorf("mails = %d, want 2", len(mails))
	}
}

func TestSMTPSender_TriesOnceWhileServerKeepsRefusing(t *testing.T) {
	f := startFakeSMTP(t, fakeOptions{mechs: []string{"PLAIN"}, username: testUser, password: testPassword, busyData: sendAttempts + 1})
	s := newTestSMTPSender(t, f, SMTPConfig{Username: testUser, Password: testPassword})
	s.server.retryWait = time.Millisecond
	for i := range 2 {
		if err := send(t, s); err == nil {
			t.Fatalf("SendEmail %d succeeded, want the 421", i+1)
		}
	}
	if busy := busyCount(f); busy != sendAttempts+1 {
		t.Errorf("server saw %d messages, want %d", busy, sendAttempts+1)
	}
}

// A 421 at RCPT TO refuses the whole server, not one mailbox: it starts the
// backoff like a 421 anywhere else.
func TestGmailSender_ServerRefusalAtRecipientStartsBackoff(t *testing.T) {
	f := startFakeSMTP(t, fakeOptions{implicitTLS: true, mechs: []string{"XOAUTH2"}, token: "tok123", greyRcpt: sendAttempts + 1, greyClosing: true})
	srv := f.server(f.pool, TLSModeTLS)
	srv.retryWait = time.Millisecond
	srv.backoff = &serverBackoff{}
	g := &GmailSender{ts: oauth2.StaticTokenSource(&oauth2.Token{AccessToken: "tok123"}), from: testFrom, server: srv}
	for i := range 2 {
		if err := send(t, g); err == nil || !strings.Contains(err.Error(), "421") {
			t.Fatalf("SendEmail %d: err = %v, want the server's 421", i+1, err)
		}
	}
	f.mu.Lock()
	grey := f.grey
	f.mu.Unlock()
	if grey != sendAttempts+1 {
		t.Errorf("server refused %d recipients, want %d", grey, sendAttempts+1)
	}
}
