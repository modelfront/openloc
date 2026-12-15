package api

import (
	"net/http"
	"strings"

	"github.com/go-chi/cors"
)

// corsRules answers cross-origin calls. The app's routes accept only the
// app's own address, with cookies. The customer API (/api/v1) accepts any
// address, never with cookies: it is called with an API key, also from pages
// that have no address of their own (a Figma plugin's origin is "null").
// Allowing cookies there would let any site use a signed-in browser session.
func corsRules(baseURL string) func(http.Handler) http.Handler {
	app := cors.Handler(cors.Options{
		AllowedOrigins:   []string{baseURL},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		AllowCredentials: true,
		MaxAge:           300,
	})
	customerAPI := cors.Handler(cors.Options{
		AllowedOrigins:   []string{"*"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		ExposedHeaders:   []string{"Content-Disposition", "Retry-After"},
		AllowCredentials: false,
		MaxAge:           300,
	})
	return func(next http.Handler) http.Handler {
		appNext, apiNext := app(next), customerAPI(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/api/v1" || strings.HasPrefix(r.URL.Path, "/api/v1/") {
				apiNext.ServeHTTP(w, r)
				return
			}
			appNext.ServeHTTP(w, r)
		})
	}
}
