package ai

import (
	"net/http"
	"strings"

	"openloc/internal/extension"
	"openloc/pkg/extsdk"
)

// errNoLicenseSetting is the license_key field's error for a vendor whose
// extension does not ask for one.
const errNoLicenseSetting = "This provider does not ask for a license key"

// errLicenseUnreadable is the license_key field's error when the saved key
// cannot be decrypted, usually because the server's secrets key changed.
const errLicenseUnreadable = "The saved license key cannot be read. Enter it again."

// licenseKey resolves the license key a token write saves. in is the
// request's field: nil keeps cur (nil on create), "" clears it, anything else
// replaces it and needs an extension whose manifest declares license_key.
// It returns the plain key for the key check, the ciphertext to store (nil:
// none), whether the key changed, and a client-safe refusal ("" = none).
func (h *Handler) licenseKey(r *http.Request, provider string, in, cur *string) (plain string, enc *string, changed bool, refusal string, err error) {
	if in == nil {
		if cur == nil {
			return "", nil, false, "", nil
		}
		if plain, err = h.enc.Decrypt(*cur); err != nil {
			return "", nil, false, errLicenseUnreadable, nil
		}
		return plain, cur, false, "", nil
	}
	plain = strings.TrimSpace(*in)
	if plain == "" {
		return "", nil, cur != nil, "", nil
	}
	inst, ok, err := h.installedExtension(r, provider)
	if err != nil {
		return "", nil, false, "", err
	}
	if !ok || !extension.HasSetting(inst.Manifest, extsdk.SettingLicenseKey) {
		return "", nil, false, errNoLicenseSetting, nil
	}
	ciphertext, err := h.enc.Encrypt(plain)
	if err != nil {
		return "", nil, false, "", err
	}
	return plain, &ciphertext, true, "", nil
}
