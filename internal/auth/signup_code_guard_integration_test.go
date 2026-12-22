package auth_test

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"sync"
	"testing"

	"openloc/internal/auth"
)

// A second request for the same address, from somewhere else and with its
// own password, cannot finish the first browser's sign-up, and the first
// browser cannot finish it with the second request's password either: the
// code works only with the signup token of the request that sent it.
func TestIntegrationSignupCode_BoundToTheBrowserThatAsked(t *testing.T) {
	e, cleanup := newSignupCodeEnv(t, true, &fakeSender{})
	defer cleanup()
	const email = "owner@bound.test"

	owner := e.start(t, email, "Owner-passw0rd")
	e.ageRequest(t, email)
	e.start(t, email, "Attacker-passw0rd")
	e.setCode(t, email, "333333")
	status, body := e.verify(t, email, "333333", owner)
	if status != http.StatusBadRequest || errCode(body) != "invalid_code" {
		t.Fatalf("the newest code with the first browser's token: %d %v", status, body)
	}
	// The same answer as for an address with no sign-up waiting, so nobody
	// learns that someone else started one.
	noneStatus, none := e.verify(t, "nobody@bound.test", "333333", owner)
	if noneStatus != status || !reflect.DeepEqual(none, body) {
		t.Errorf("another request's token answers %d %v, no sign-up answers %d %v: want the same", status, body, noneStatus, none)
	}
	if _, err := e.q.GetUserByEmail(context.Background(), email); err == nil {
		t.Fatal("an account was created with another request's password")
	}
	var failed int
	if err := e.pool.QueryRow(context.Background(), `SELECT failed_attempts FROM signup_codes WHERE email = $1`, email).Scan(&failed); err != nil {
		t.Fatal(err)
	}
	if failed != 0 {
		t.Errorf("a token from another request counted %d wrong codes, want 0", failed)
	}
}

// Five wrong codes lock the sign-up until it expires: the right code no
// longer works, and no new code is sent (no mailbox flood) until then.
func TestIntegrationSignupCode_TooManyWrongCodesLockUntilExpiry(t *testing.T) {
	e, cleanup := newSignupCodeEnv(t, true, &fakeSender{})
	defer cleanup()
	const email = "guesser@acme.test"

	token := e.start(t, email, "A-long-passw0rd")
	e.setCode(t, email, "444444")
	for i := range 5 {
		if status, _ := e.verify(t, email, "000000", token); status != http.StatusBadRequest {
			t.Fatalf("wrong code %d: %d", i+1, status)
		}
	}
	if status, _ := e.verify(t, email, "444444", token); status != http.StatusBadRequest {
		t.Fatalf("the right code after 5 wrong ones: %d", status)
	}
	if _, err := e.q.GetUserByEmail(context.Background(), email); err == nil {
		t.Fatal("an account was created")
	}
	e.ageRequest(t, email)
	if status, body := e.request(t, email, "A-long-passw0rd"); status != http.StatusTooManyRequests || errCode(body) != "too_soon" {
		t.Fatalf("a new request while locked: %d %v", status, body)
	}
	if got := len(e.mail.toList()); got != 1 {
		t.Fatalf("emails while locked = %d, want 1", got)
	}
	e.exec(t, `UPDATE signup_codes SET expires_at = now() - interval '1 second' WHERE email = $1`, email)
	e.start(t, email, "A-long-passw0rd")
}

// All addresses at one domain share a daily budget of wrong codes; once it
// is spent even the right code is refused, while other domains go on.
func TestIntegrationSignupCode_DomainDailyCap(t *testing.T) {
	e, cleanup := newSignupCodeEnv(t, true, &fakeSender{})
	defer cleanup()

	token := e.start(t, "victim@capped.test", "A-long-passw0rd")
	e.setCode(t, "victim@capped.test", "555555")
	e.exec(t, `INSERT INTO signup_code_failures (domain) SELECT 'capped.test' FROM generate_series(1, 49)`)
	// One more wrong code, at another address of the domain, spends the budget.
	other := e.start(t, "other@capped.test", "A-long-passw0rd")
	if status, _ := e.verify(t, "other@capped.test", wrongCode(e.lastCode(t, "other@capped.test")), other); status != http.StatusBadRequest {
		t.Fatalf("the 50th wrong code: %d", status)
	}
	if status, body := e.verify(t, "victim@capped.test", "555555", token); status != http.StatusTooManyRequests || errCode(body) != "too_many_codes" {
		t.Fatalf("the right code past the domain's cap: %d %v", status, body)
	}
	free := e.start(t, "fine@uncapped.test", "A-long-passw0rd")
	if status, body := e.verify(t, "fine@uncapped.test", e.lastCode(t, "fine@uncapped.test"), free); status != http.StatusOK {
		t.Errorf("another domain while this one is capped: %d %v", status, body)
	}
	// Wrong codes older than a day no longer count.
	e.exec(t, `UPDATE signup_code_failures SET created_at = now() - interval '25 hours' WHERE domain = 'capped.test'`)
	if status, body := e.verify(t, "victim@capped.test", "555555", token); status != http.StatusOK {
		t.Fatalf("the right code a day later: %d %v", status, body)
	}

}

// Wrong codes sent at the same moment for many addresses at one domain
// still stop at the domain's daily budget.
func TestIntegrationSignupCode_DomainCapHoldsUnderParallelCodes(t *testing.T) {
	e, cleanup := newSignupCodeEnv(t, true, &fakeSender{})
	defer cleanup()

	const parallel = 20
	tokens := make([]string, parallel)
	for i := range parallel {
		tokens[i] = e.start(t, fmt.Sprintf("p%d@parallel.test", i), "A-long-passw0rd")
		e.setCode(t, fmt.Sprintf("p%d@parallel.test", i), "666666")
	}
	e.exec(t, `INSERT INTO signup_code_failures (domain) SELECT 'parallel.test' FROM generate_series(1, 45)`)

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		statuses = map[int]int{}
	)
	for i := range parallel {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, _ := e.verify(t, fmt.Sprintf("p%d@parallel.test", i), "000000", tokens[i])
			mu.Lock()
			statuses[status]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	// 45 counted already: 5 more wrong codes count, then the cap refuses.
	if statuses[http.StatusBadRequest] != 5 || statuses[http.StatusTooManyRequests] != 15 {
		t.Errorf("answers = %v, want 5 x 400 and 15 x 429", statuses)
	}
	var counted int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM signup_code_failures WHERE domain = 'parallel.test'`).Scan(&counted); err != nil {
		t.Fatal(err)
	}
	if counted != 50 {
		t.Errorf("wrong codes counted for the domain = %d, want 50", counted)
	}
}

// The sweep deletes expired sign-ups and wrong codes older than a day, and
// keeps the rest.
func TestIntegrationSignupSweep_DeletesExpired(t *testing.T) {
	e, cleanup := newSignupCodeEnv(t, true, &fakeSender{})
	defer cleanup()

	e.start(t, "fresh@sweep.test", "A-long-passw0rd")
	e.start(t, "stale@sweep.test", "A-long-passw0rd")
	e.exec(t, `UPDATE signup_codes SET expires_at = now() - interval '1 second' WHERE email = 'stale@sweep.test'`)
	e.exec(t, `INSERT INTO signup_code_failures (domain, created_at) VALUES ('sweep.test', now()), ('sweep.test', now() - interval '25 hours')`)

	if err := auth.NewSignupSweeper(e.q).HandleSweep(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if got := e.waiting(t, "stale@sweep.test"); got != 0 {
		t.Errorf("expired sign-ups left = %d, want 0", got)
	}
	if got := e.waiting(t, "fresh@sweep.test"); got != 1 {
		t.Errorf("waiting sign-ups kept = %d, want 1", got)
	}
	var failures int
	if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM signup_code_failures WHERE domain = 'sweep.test'`).Scan(&failures); err != nil {
		t.Fatal(err)
	}
	if failures != 1 {
		t.Errorf("wrong codes left = %d, want 1 (the one from today)", failures)
	}
}
