package tracker

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/signedtoken"
)

// The results of the assistant's check of a report it wrote: whether it could
// confirm the problem from the user's words, the data and the screenshot.
const (
	VerificationVerified      = "verified"
	VerificationNotReproduced = "not_reproduced"
	VerificationUnverified    = "unverified"
)

var verificationResults = map[string]bool{
	VerificationVerified: true, VerificationNotReproduced: true, VerificationUnverified: true,
}

// maxVerificationNote is the length of the one line of evidence.
const maxVerificationNote = 300

// verificationTTL is how long the report form may hold the assistant's check
// before sending it: the user may take a while to edit the text and add files.
const verificationTTL = time.Hour

// Verification is the assistant's check of a report: a result and one line of
// what it saw. The zero value is no check.
type Verification struct {
	Result string
	Note   string
}

// clean validates a check: a known result with a one-line note of 1 to 300
// characters.
func (v Verification) clean() (Verification, error) {
	if v.Result == "" && strings.TrimSpace(v.Note) == "" {
		return Verification{}, nil
	}
	if !verificationResults[v.Result] {
		return Verification{}, httputil.NewClientError("The verification is verified, not_reproduced or unverified.")
	}
	// One line: a form post turns a line break into CRLF, and the signed note
	// must read the same on both sides.
	note := strings.Join(strings.Fields(v.Note), " ")
	if n := utf8.RuneCountInString(note); n == 0 || n > maxVerificationNote {
		return Verification{}, httputil.NewClientError(fmt.Sprintf("The verification note has 1 to %d characters.", maxVerificationNote))
	}
	return Verification{Result: v.Result, Note: note}, nil
}

// DeriveVerificationKey turns an application secret into the key that signs
// the assistant's checks, domain-separated from every other key made from the
// same secret. Every replica derives the same key.
func DeriveVerificationKey(secret []byte) []byte {
	return signedtoken.DeriveKey(secret, "openloc issue verification v1")
}

// Member is who files or reads an issue: the session's org, user and role.
type Member struct {
	TenantID, UserID int64
	Role             string
}

// verificationPayload is what a check's token is signed for: the member, the
// token's own id, the result and the note.
func verificationPayload(m Member, id string, v Verification) string {
	return fmt.Sprintf("%d|%d|%s|%s|%x", m.TenantID, m.UserID, id, v.Result, sha256.Sum256([]byte(v.Note)))
}

// SignVerification checks v and returns a token that binds it to the member:
// "<id>.<signed token>". The report form sends the token with the report, so
// the browser cannot claim a result the assistant did not give; the tracker
// takes each id once. Empty for no check.
func (s *Service) SignVerification(m Member, v Verification) (string, error) {
	v, err := v.clean()
	if err != nil || v.Result == "" {
		return "", err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("verification token id: %w", err)
	}
	id := base64.RawURLEncoding.EncodeToString(raw)
	return id + "." + signedtoken.Sign(s.verifyKey, s.now().Add(verificationTTL), verificationPayload(m, id, v)), nil
}

// acceptedCheck is the check a report keeps and the id of the token that
// proved it.
type acceptedCheck struct {
	Verification
	tokenID string
}

// acceptedVerification is the check a report keeps: v when the token proves
// the assistant gave it to this member and has not expired, else none. A
// wrong token drops the check, never the report.
func (s *Service) acceptedVerification(ctx context.Context, m Member, v Verification, token string) acceptedCheck {
	v, err := v.clean()
	if err != nil || v.Result == "" {
		return acceptedCheck{}
	}
	id, signed, ok := strings.Cut(token, ".")
	if !ok || id == "" || !signedtoken.Verify(s.verifyKey, s.now(), signed, verificationPayload(m, id, v)) {
		logging.Warn(ctx, nil, "dropped an issue verification without a valid token", "issue-verification-dropped",
			logging.Label("issue.verification", v.Result))
		return acceptedCheck{}
	}
	return acceptedCheck{Verification: v, tokenID: id}
}
