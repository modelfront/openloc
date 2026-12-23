// Package portalhost knows the server's two addresses: the app's (BASE_URL)
// and, when PORTAL_HOST is set, the translation Portal's own. One server
// answers on both; the host a request came to decides what it may do and which
// address its links and redirects carry. Every origin handed out here is one
// of the two configured ones, never the request's Host header.
package portalhost

import (
	"context"
	"net/http"
	"strings"

	"openloc/internal/httputil"
)

// Hosts is the server's addresses. The zero Portal is a server with one host.
type Hosts struct {
	// App is BASE_URL, the app's origin.
	App string
	// Portal is the Portal's origin: BASE_URL's scheme and port on PORTAL_HOST.
	// Empty while the server has one host.
	Portal string

	name string // PORTAL_HOST, lower-cased
}

// New is the addresses of a server on baseURL whose Portal has the host name
// portalHost ("" for one host). BASE_URL may end in a slash; an origin never
// does, so a path can be added to it.
func New(baseURL, portalHost string) Hosts {
	h := Hosts{App: strings.TrimRight(baseURL, "/"), name: strings.ToLower(portalHost)}
	h.Portal = httputil.HostOrigin(baseURL, h.name)
	return h
}

// Two reports whether the Portal has a host of its own.
func (h Hosts) Two() bool { return h.Portal != "" }

// ForCustomer is the origin for a link to someone who is not making the
// request: a customer's opens the Portal's host, everyone else's the app's.
func (h Hosts) ForCustomer(customer bool) string {
	if customer && h.Two() {
		return h.Portal
	}
	return h.App
}

// Of is the origin of the host the request came to.
func (h Hosts) Of(ctx context.Context) string { return h.ForCustomer(OnPortal(ctx)) }

type kind int

const (
	oneHost kind = iota
	app
	portal
)

type kindKey struct{}

// Mark records on each request's context which host it came to. A host that is
// not the Portal's counts as the app's.
func (h Hosts) Mark(next http.Handler) http.Handler {
	if !h.Two() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := app
		if httputil.RequestHost(r) == h.name {
			k = portal
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), kindKey{}, k)))
	})
}

func kindOf(ctx context.Context) kind {
	k, _ := ctx.Value(kindKey{}).(kind)
	return k
}

// OnPortal reports a request that came to the Portal's own host.
func OnPortal(ctx context.Context) bool { return kindOf(ctx) == portal }

// OnTeamApp reports a request that came to the app's host of a server whose
// Portal has its own: the app there is for the team alone. False on a server
// with one host.
func OnTeamApp(ctx context.Context) bool { return kindOf(ctx) == app }
