package auth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image/png"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// Two-step sign-in: a password, then a 6-digit code from an authenticator
// app (TOTP, RFC 6238: SHA-1, 30-second steps) or one of ten backup codes.

const (
	totpIssuer       = "OpenLoc"
	totpPeriod       = 30 // seconds
	totpSkew         = 1  // steps accepted either side of now, for clock drift
	backupCodeCount  = 10
	backupCodeLength = 10 // base32 characters, 50 bits
	// twoStepChallengeExpiry bounds how long the code page may wait after
	// the password was accepted.
	twoStepChallengeExpiry = 5 * time.Minute
)

var (
	errTwoStepCode   = errors.New("auth: wrong two-step code")
	errTwoStepOff    = errors.New("auth: two-step sign-in is off")
	errNoTwoStepBox  = errors.New("auth: two-step sign-in needs AI_SECRETS_KEY")
	errTwoStepLocked = errors.New("auth: too many wrong two-step codes")
	backupCodeBase32 = base32.StdEncoding.WithPadding(base32.NoPadding)
)

// SecretBox encrypts the authenticator secrets at rest (secrets.Encryptor).
type SecretBox interface {
	Encrypt(plaintext string) (string, error)
	Decrypt(ciphertext string) (string, error)
}

// SetSecretBox turns two-step sign-in on. Without one, setting it up is
// refused (503) and nobody can have it on.
func (h *Handler) SetSecretBox(box SecretBox) {
	h.secretBox = box
}

func twoStepEnabled(u db.User) bool {
	return u.TotpEnabledAt.Valid && u.TotpSecretEncrypted != nil
}

// newTOTPKey makes a fresh authenticator secret for an account.
func newTOTPKey(email string) (*otp.Key, error) {
	return totp.Generate(totp.GenerateOpts{Issuer: totpIssuer, AccountName: email, Period: totpPeriod})
}

// totpQRCode is the key as a PNG data URL, for the setup page.
func totpQRCode(key *otp.Key) (string, error) {
	img, err := key.Image(240, 240)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

// looksLikeTOTP reports a code of the authenticator's shape: 6 digits.
func looksLikeTOTP(code string) bool {
	c := strings.TrimSpace(code)
	if len(c) != 6 {
		return false
	}
	for _, r := range c {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// matchTOTPStep returns the 30-second step a code is valid for, within the
// allowed clock drift; ok false when it is valid for none.
func matchTOTPStep(secret, code string, now time.Time) (int64, bool) {
	code = strings.TrimSpace(code)
	if len(code) != 6 {
		return 0, false
	}
	for skew := -totpSkew; skew <= totpSkew; skew++ {
		t := now.Add(time.Duration(skew*totpPeriod) * time.Second)
		want, err := totp.GenerateCodeCustom(secret, t, totp.ValidateOpts{Period: totpPeriod, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return t.Unix() / totpPeriod, true
		}
	}
	return 0, false
}

// newBackupCodes makes a set of backup codes, as shown (xxxxx-xxxxx) and as
// stored (hashBackupCode).
func newBackupCodes() (shown, hashes []string, err error) {
	for range backupCodeCount {
		raw := make([]byte, 7)
		if _, err := rand.Read(raw); err != nil {
			return nil, nil, err
		}
		c := strings.ToLower(backupCodeBase32.EncodeToString(raw))[:backupCodeLength]
		shown = append(shown, c[:5]+"-"+c[5:])
		hashes = append(hashes, hashBackupCode(c))
	}
	return shown, hashes, nil
}

// hashBackupCode hashes a backup code as typed: case, spaces and dashes do not
// matter. The codes are random (50 bits), so a plain SHA-256 is enough.
func hashBackupCode(code string) string {
	c := strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
	sum := sha256.Sum256([]byte(c))
	return hex.EncodeToString(sum[:])
}

// checkTwoStepCode accepts an authenticator code or an unused backup code of
// a person with two-step sign-in on, and spends it: the same code is refused
// next time. errTwoStepCode when it matches nothing (or was used already),
// errTwoStepLocked after too many wrong codes (ClaimTOTPAttempt).
func (h *Handler) checkTwoStepCode(ctx context.Context, u db.User, code string) error {
	if !twoStepEnabled(u) {
		return errTwoStepOff
	}
	return h.countCodeTry(ctx, u, func() (bool, error) { return h.matchTwoStepCode(ctx, u, code) })
}

// countCodeTry runs one code check under the per-person count of wrong
// codes, which every server shares: the attempt is taken first
// (ClaimTOTPAttempt, refused while locked) and a right code resets the count.
func (h *Handler) countCodeTry(ctx context.Context, u db.User, match func() (bool, error)) error {
	claim, err := h.queries.ClaimTOTPAttempt(ctx, u.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return errTwoStepLocked
	}
	if err != nil {
		return err
	}
	ok, err := match()
	// Giving the attempt back or resetting the count must not depend on the
	// request staying open: a dropped connection is no wrong code.
	settle, cancel := context.WithTimeout(context.WithoutCancel(ctx), codeSettleTimeout)
	defer cancel()
	if err != nil {
		if rerr := h.queries.ReleaseTOTPAttempt(settle, db.ReleaseTOTPAttemptParams{
			ID: u.ID, Claimed: claim.Claimed, PrevLockedUntil: claim.PrevLockedUntil,
		}); rerr != nil {
			logging.Error(ctx, rerr, "two-step attempt release failed", "two-step-release-failed")
		}
		return err
	}
	if !ok {
		return errTwoStepCode
	}
	// The code is spent already: a failed reset must not turn it into an
	// error. The count and any lock this attempt set then stay until the lock
	// ends; it only happens when the database fails.
	if err := h.queries.ResetTOTPFailures(settle, u.ID); err != nil {
		logging.Error(ctx, err, "two-step failure count reset failed", "two-step-reset-failed")
	}
	return nil
}

// codeSettleTimeout bounds the write that settles a code attempt after the
// request's own context may have ended.
const codeSettleTimeout = 5 * time.Second

// matchTwoStepCode reports whether code is an unused backup code or a fresh
// authenticator code, and spends it. A backup code needs no secret, so it
// still works when the server cannot read the authenticator secret.
func (h *Handler) matchTwoStepCode(ctx context.Context, u db.User, code string) (bool, error) {
	if strings.TrimSpace(code) == "" {
		return false, nil
	}
	_, err := h.queries.UseRecoveryCode(ctx, db.UseRecoveryCodeParams{UserID: u.ID, CodeHash: hashBackupCode(code)})
	if err == nil {
		return true, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return false, err
	}
	// Only an authenticator code (6 digits, never a backup code) needs the
	// secret; anything else that matched no backup code is a wrong code, and
	// is counted, even on a server that cannot read the secret.
	if !looksLikeTOTP(code) {
		return false, nil
	}
	if h.secretBox == nil {
		return false, errNoTwoStepBox
	}
	secret, err := h.secretBox.Decrypt(*u.TotpSecretEncrypted)
	if err != nil {
		return false, fmt.Errorf("decrypt two-step secret: %w", err)
	}
	step, ok := matchTOTPStep(secret, code, time.Now())
	if !ok {
		return false, nil
	}
	_, err = h.queries.ClaimTOTPStep(ctx, db.ClaimTOTPStepParams{ID: u.ID, Step: step})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// twoStepChallenge is the proof that a password was accepted, which the code
// page sends back with the code. It is signed with a key of its own, so no
// session check accepts it.
type twoStepChallenge struct {
	jwt.RegisteredClaims
	UserID int64 `json:"uid"`
}

func (h *Handler) challengeKey() []byte { return []byte(h.jwtSecret + ":two-step-challenge") }

func (h *Handler) newTwoStepChallenge(userID int64) (string, error) {
	now := time.Now()
	c := twoStepChallenge{
		RegisteredClaims: jwt.RegisteredClaims{IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(twoStepChallengeExpiry))},
		UserID:           userID,
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(h.challengeKey())
}

// readTwoStepChallenge returns the user id of a valid, unexpired challenge.
func (h *Handler) readTwoStepChallenge(s string) (int64, error) {
	var c twoStepChallenge
	tok, err := jwt.ParseWithClaims(s, &c, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return h.challengeKey(), nil
	})
	if err != nil || !tok.Valid || c.UserID == 0 {
		return 0, errors.New("auth: invalid two-step challenge")
	}
	return c.UserID, nil
}
