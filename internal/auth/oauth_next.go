package auth

import (
	"net/http"
	"net/url"
	"strings"
)

// oauthNextCookie holds the page to open after a Google or Microsoft sign-in
// (the login page's `next`) across the provider's round trip. It lives on the
// host that started the flow, which is also where a relayed callback ends. The
// value is query-escaped: a cookie cannot hold ";" or a double quote.
const oauthNextCookie = "__oauth_next"

// localPath reports whether next is a path on this site: a leading "/" that
// does not introduce another host ("//host", "/\host"; browsers drop tabs and
// newlines first, so "/\t/host" is one too).
func localPath(next string) bool {
	if !strings.HasPrefix(next, "/") || strings.ContainsAny(next, "\t\r\n\\") || strings.HasPrefix(next, "//") {
		return false
	}
	u, err := url.Parse(next)
	return err == nil && u.Scheme == "" && u.Host == ""
}

// rememberNext stores the sign-in's `next` for the callback, or clears the one
// an abandoned earlier sign-in left behind.
func (h *Handler) rememberNext(w http.ResponseWriter, r *http.Request) {
	if next := r.URL.Query().Get("next"); localPath(next) {
		h.setCookie(w, r, oauthNextCookie, url.QueryEscape(next), 600) // as long as the state cookie
		return
	}
	h.setCookie(w, r, oauthNextCookie, "", -1)
}

// rememberedNext is the page the sign-in in progress should open, or "".
func rememberedNext(r *http.Request) string {
	c, err := r.Cookie(oauthNextCookie)
	if err != nil {
		return ""
	}
	next, err := url.QueryUnescape(c.Value)
	if err != nil || !localPath(next) {
		return ""
	}
	return next
}

// takeNext gives the page to land on after a sign-in, replacing the default
// landing, and clears the cookie. With several orgs the app sends the person
// on to the org picker, which keeps the page.
func (h *Handler) takeNext(w http.ResponseWriter, r *http.Request, landing string) string {
	next := rememberedNext(r)
	h.setCookie(w, r, oauthNextCookie, "", -1)
	if next == "" {
		return landing
	}
	return next
}

// portalSignInPath is the portal's own sign-in page. A Google or Microsoft
// sign-in started there has it as its `next`.
const portalSignInPath = "/portal/sign-in"

func isPortalSignIn(next string) bool {
	path, _, _ := strings.Cut(next, "?")
	return path == portalSignInPath
}

// withError adds a sign-in's error code to a local path's query.
func withError(path, code string) string {
	path, query, _ := strings.Cut(path, "?")
	params, err := url.ParseQuery(query)
	if err != nil {
		params = url.Values{}
	}
	params.Set("error", code)
	return path + "?" + params.Encode()
}

// failSignIn sends a sign-in that failed at the callback back to the page it
// started on: the portal's sign-in page, or the login page with the page to
// open, so a retry lands there. Both get the error code.
func (h *Handler) failSignIn(w http.ResponseWriter, r *http.Request, code string) {
	if h.inOpenSetup(r) {
		h.failSetup(w, r, code)
		return
	}
	target := signInPage(r.Context()) + "?error=" + url.QueryEscape(code)
	if next := rememberedNext(r); isPortalSignIn(next) {
		target = withError(next, code)
	} else if next != "" {
		target += "&next=" + url.QueryEscape(next)
	}
	http.Redirect(w, r, h.here(r.Context(), target), http.StatusTemporaryRedirect)
}
