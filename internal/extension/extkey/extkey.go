// Package extkey names where an organization's uploaded integration zips live
// in object storage. It imports nothing, so both the install
// (internal/extension) and the organization delete (internal/tenantdelete,
// which internal/extension imports through internal/auth) can share it.
package extkey

import "fmt"

// TenantPrefix is the key prefix of every zip tenantID uploaded. The trailing
// slash keeps tenant 12's prefix off tenant 123's keys.
func TenantPrefix(tenantID int64) string {
	return fmt.Sprintf("extensions/%d/", tenantID)
}

// TenantZip is the key of one uploaded zip.
func TenantZip(tenantID int64, extID, sha256 string) string {
	return TenantPrefix(tenantID) + extID + "/" + sha256 + ".zip"
}
