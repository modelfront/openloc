package auth

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// routeRule allows one path pattern, for some methods or (empty) any method.
// The barriers in checkTenantActive (vendor org, customer) are lists of
// these: a route added later stays closed until it joins a list.
type routeRule struct {
	methods []string
	path    *regexp.Regexp
}

func rule(methods string, pattern string) routeRule {
	return routeRule{methods: strings.Fields(methods), path: regexp.MustCompile(pattern)}
}

// routeAllowed reports whether a rule in rules matches the request. It reads
// the path chi routes on (the raw path when the request has one), so an
// encoded twin of an allowed path is refused rather than judged by its
// decoded form.
func routeAllowed(rules []routeRule, r *http.Request) bool {
	path := r.URL.RawPath
	if path == "" {
		path = r.URL.Path
	}
	for _, rr := range rules {
		if rr.path.MatchString(path) && (len(rr.methods) == 0 || slices.Contains(rr.methods, r.Method)) {
			return true
		}
	}
	return false
}
