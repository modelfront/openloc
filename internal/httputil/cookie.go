package httputil

import (
	"net/http"
	"strings"
)

// SecureCookie reports whether a cookie set on r must carry Secure: the
// request came over TLS, or the deployment is served over HTTPS (baseURL), as
// behind a proxy that ends TLS. Plain-HTTP local dev gets false, so the browser
// still sends the cookie there.
func SecureCookie(r *http.Request, baseURL string) bool {
	return r.TLS != nil || strings.HasPrefix(strings.ToLower(baseURL), "https://")
}
