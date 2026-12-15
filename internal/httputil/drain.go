package httputil

import (
	"context"
	"net/http"
)

// CancelOnDrain cancels the context of each request held reports true for
// when draining closes. It is for requests a handler keeps open until their
// context ends: http.Server.Shutdown never cancels request contexts and waits
// for every open request, so without this the shutdown waits out its
// deadline. Other requests run as usual, so they still get their answer
// while the server drains. A nil draining never cancels.
func CancelOnDrain(draining <-chan struct{}, held func(*http.Request) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !held(r) {
				next.ServeHTTP(w, r)
				return
			}
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			go func() {
				select {
				case <-draining:
					cancel()
				case <-ctx.Done():
				}
			}()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
