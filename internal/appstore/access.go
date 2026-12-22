// License notice: OpenLoc is under the Business Source License. Use for other
// companies needs a commercial license. Removing or bypassing the key check
// does not give a license. Write to licensing@modelfront.com.

package appstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/pkg/storeapi"
)

// LicenseNotice is the one license notice: the key check's messages, the
// start-up log line, the status file and the Store page carry
// it word for word.
const LicenseNotice = "OpenLoc is under the Business Source License. Use for other companies needs a commercial license. Removing or bypassing the key check does not give a license. Write to licensing@modelfront.com."

// StateKeyRanOut is a connection whose key ran out because the server did not
// report for storeapi.KeyLifetime. It is never stored: it is a saved key past
// its end while the store's newest state is not expired or revoked.
const StateKeyRanOut = "key_ran_out"

// StateUnknownInstance is a server the store no longer knows: it refused the
// report with storeapi.ErrUnknown. It is kept in the history like a state
// from the store, so connecting again ends it.
const StateUnknownInstance = "unknown_instance"

// maxReasonBytes caps the store's reason kept in the history.
const maxReasonBytes = 500

// statusFile is where Announce writes the state at start.
const statusFile = "openloc-store-status.txt"

// access is the connection as this server knows it.
type access struct {
	// conn is the saved connection; nil when there is none, or when the store
	// gave no state for this server's instance.
	conn *db.AppStoreConnection
	// latest is the newest state the store gave; nil when it gave none yet.
	latest *storeapi.Access
	// state is the effective state; "" when the server is not connected.
	state string
	// hosted: the credentials come from the deployment, so the server cannot
	// connect again from its own page.
	hosted bool
}

// access reads the connection and the newest state of its instance: the
// deployment's instance for a hosted server, else the saved one's.
func (s *Service) access(ctx context.Context, now time.Time) (access, error) {
	a := access{hosted: s.cfg.Hosted != nil}
	conn, err := s.q.GetAppStoreConnection(ctx)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
	case err != nil:
		return a, fmt.Errorf("get Store connection: %w", err)
	default:
		a.conn = &conn
	}
	instanceID := s.instanceID(a.conn)
	if instanceID == "" {
		return a, nil
	}
	row, err := s.q.GetLatestAppStoreAccess(ctx, instanceID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		a.conn = nil
	case err != nil:
		return a, fmt.Errorf("get Store access: %w", err)
	default:
		a.latest = &storeapi.Access{State: row.State, Reason: row.Reason, Since: timePtr(row.Since.Time, row.Since.Valid),
			LicenseEndsAt: timePtr(row.LicenseEndsAt.Time, row.LicenseEndsAt.Valid),
			AccessEndsAt:  timePtr(row.AccessEndsAt.Time, row.AccessEndsAt.Valid)}
	}
	switch {
	case a.latest != nil && (a.latest.State == storeapi.StateExpired || a.latest.State == storeapi.StateRevoked ||
		a.latest.State == StateUnknownInstance):
		a.state = a.latest.State
	case a.conn != nil && !now.Before(a.conn.KeyExpiresAt.Time):
		a.state = StateKeyRanOut
	case a.latest != nil:
		a.state = a.latest.State
	}
	// Else the store gave no state for this instance, as for a hosted server
	// before its first report: not connected.
	return a, nil
}

// line is the one sentence that says the state.
func (a access) line(now time.Time) string {
	st := a.latest
	if st == nil {
		st = &storeapi.Access{}
	}
	switch a.state {
	case "":
		return "This server is not connected to the Store."
	case storeapi.StateTrial:
		if st.AccessEndsAt == nil {
			return "Trial. Talk to us for a license."
		}
		return "Trial, " + daysLeft(*st.AccessEndsAt, now) + " left. Talk to us for a license."
	case storeapi.StateActive:
		return "This server's Store access is active."
	case storeapi.StateExpired:
		return "The trial or the license of this server ended. A license is needed."
	case storeapi.StateRevoked:
		return "This server's use of OpenLoc is not licensed. Its Store access was revoked."
	case StateUnknownInstance:
		if a.hosted {
			return "The Store does not know this server any more. Check the Store credentials in this server's deployment."
		}
		return "The Store does not know this server any more. Connect it again."
	case StateKeyRanOut:
		return fmt.Sprintf("This server has not reported to the Store for %d days, so its key ran out. Its next report connects it again.", int(storeapi.KeyLifetime.Hours()/24))
	default:
		return "OpenLoc Integration Store access: " + a.state + "."
	}
}

// warn: the state needs the platform admin's eye.
func (a access) warn() bool {
	switch a.state {
	case "", storeapi.StateActive:
		return false
	}
	return true
}

// usableKey: a saved key the state lets the server use for store calls.
func (a access) usableKey() bool {
	switch a.state {
	case storeapi.StateExpired, storeapi.StateRevoked, StateKeyRanOut, StateUnknownInstance:
		return false
	}
	return a.conn != nil && a.conn.InstanceKey != ""
}

// refused is the error of a call the state does not allow.
func (a access) refused(now time.Time) *NotConnectedError {
	return &NotConnectedError{State: StateRefused, Msg: a.line(now) + " " + LicenseNotice}
}

// daysLeft is auth.DaysLeft as text: "less than a day", "1 day" or "N days".
func daysLeft(end, now time.Time) string {
	switch n := auth.DaysLeft(end, now); n {
	case 0:
		return "less than a day"
	case 1:
		return "1 day"
	default:
		return fmt.Sprintf("%d days", n)
	}
}

// recordAccess keeps the state the store gave instanceID, once per change.
func (s *Service) recordAccess(ctx context.Context, instanceID string, st *storeapi.Access) error {
	defer s.gate.forget()
	err := s.q.RecordAppStoreAccess(ctx, db.RecordAppStoreAccessParams{
		InstanceID: instanceID, State: st.State, Reason: cutText(st.Reason, maxReasonBytes),
		Since: tsOf(st.Since), LicenseEndsAt: tsOf(st.LicenseEndsAt), AccessEndsAt: tsOf(st.AccessEndsAt),
	})
	if err != nil {
		return fmt.Errorf("record Store access: %w", err)
	}
	return nil
}

// recordRefusal records the state a catalog or download refusal carries. A
// failure is logged: the refusal stands either way.
func (s *Service) recordRefusal(ctx context.Context, st *storeapi.Access) {
	a, err := s.access(ctx, time.Now())
	if id := s.instanceID(a.conn); err == nil && id != "" {
		err = s.recordAccess(ctx, id, st)
	}
	if err != nil {
		logging.Warn(ctx, err, "Store refusal not recorded", "app-store-access-record-failed")
	}
}

// instanceID is the deployment's instance for a hosted server, else the saved
// connection's; "" when there is neither.
func (s *Service) instanceID(conn *db.AppStoreConnection) string {
	if h := s.cfg.Hosted; h != nil {
		return h.InstanceID
	}
	if conn != nil {
		return conn.InstanceID
	}
	return ""
}

// Announce logs the state with the license notice once at start, and writes
// the same, with the store's reason and the time, to a file in the system's
// temporary folder. A failure is logged, never fatal.
func (s *Service) Announce(ctx context.Context) {
	now := time.Now()
	a, err := s.access(ctx, now)
	if err != nil {
		logging.Warn(ctx, err, "Store state not read at start", "app-store-status-failed")
		return
	}
	text := a.line(now) + " " + LicenseNotice
	state := a.state
	if state == "" {
		state = StateNotConnected
	}
	logging.Info(ctx, text, "app-store-status", logging.Label("state", state))
	body := text + "\n"
	if a.latest != nil && a.latest.Reason != "" {
		body += "Reason: " + a.latest.Reason + "\n"
	}
	body += "Checked: " + now.UTC().Format(time.RFC3339) + "\n"
	if err := writeStatusFile(os.TempDir(), body); err != nil {
		logging.Warn(ctx, err, "Store status file not written", "app-store-status-file-failed")
	}
}

// writeStatusFile writes body to a new file in dir and renames it over the
// status file. The temporary folder is shared: a rename replaces a symlink
// planted at that name, where a write would follow it to its target.
func writeStatusFile(dir, body string) error {
	f, err := os.CreateTemp(dir, statusFile+".*")
	if err != nil {
		return err
	}
	_, err = f.WriteString(body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(f.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(f.Name(), filepath.Join(dir, statusFile))
	}
	if err != nil {
		if rerr := os.Remove(f.Name()); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
			return errors.Join(err, rerr)
		}
	}
	return err
}

// cutText makes text valid UTF-8 and cuts it to at most n bytes on a rune
// boundary.
func cutText(text string, n int) string {
	text = strings.ToValidUTF8(text, "")
	if len(text) <= n {
		return text
	}
	text = text[:n]
	for !utf8.ValidString(text) {
		text = text[:len(text)-1]
	}
	return text
}

func tsOf(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return ts(*t)
}
